package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// Suggestions use the same speech engine as synthesis. The field accepts
// a name manually even if Windows cannot enumerate the optional voices.
func installedDesktopVoices() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, err := jobs.CommandContext(ctx, "powershell.exe", "-NonInteractive", "-NoProfile", "-Command", `
$ErrorActionPreference='Stop'
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Speech
$s=New-Object System.Speech.Synthesis.SpeechSynthesizer
try { $s.GetInstalledVoices() | Where-Object Enabled | ForEach-Object { $_.VoiceInfo.Name } } finally { $s.Dispose() }
`).Output()
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return strings.Split(strings.ReplaceAll(strings.TrimSpace(string(b)), "\r", ""), "\n")
}

// The command is constant. Script text, voice names and paths are UTF-8 JSON
// on stdin, never interpolated into PowerShell or interpreted as SSML.
const synthesizeDesktop = `
$ErrorActionPreference='Stop'
[Console]::InputEncoding=[Text.Encoding]::UTF8
Add-Type -AssemblyName System.Speech
$s=New-Object System.Speech.Synthesis.SpeechSynthesizer
$defaultVoice=$s.Voice.Name
$fmt=New-Object System.Speech.AudioFormat.SpeechAudioFormatInfo(24000,16,1)
try {
 foreach ($item in (ConvertFrom-Json -InputObject ([Console]::In.ReadToEnd()))) {
  if ($item.Voice) {$s.SelectVoice($item.Voice)} else {$s.SelectVoice($defaultVoice)}
  $s.Rate=$item.Rate
  $stream=[IO.File]::Create($item.File)
  try {
   $s.SetOutputToAudioStream($stream,$fmt)
   $s.Speak([string]$item.Text)
   $s.SetOutputToNull()
  } finally {$stream.Dispose()}
 }
} finally {$s.Dispose()}`

type speechRequest struct {
	Text, Voice, File string
	Rate              int
	// Reference is a cloned voice's recording and ReferenceText its words;
	// ReferenceName is its name on a ComfyUI server after upload.
	Reference     string `json:"-"`
	ReferenceText string `json:"-"`
	ReferenceName string `json:"-"`
}

type voiceTuning struct {
	Rate    int `json:"rate"`
	Pitch   int `json:"pitch"`
	LevelDB int `json:"level_db"`
}

func (v voiceTuning) valid() bool {
	return v.Rate >= -10 && v.Rate <= 10 && v.Pitch >= -12 && v.Pitch <= 12 && v.LevelDB >= -36 && v.LevelDB <= 12
}

func (n flowNode) voiceDefaults() voiceTuning {
	return voiceTuning{n.Rate, n.Pitch, n.LevelDB}
}

func (n flowNode) lineTuning(key string) voiceTuning {
	if v, ok := n.Tuning[key]; ok {
		return v
	}
	return n.voiceDefaults()
}

func (n flowNode) lineVoice(key string) string {
	return n.voiceForRole(key, n.Speakers[key])
}

func (n flowNode) voiceForRole(key, role string) string {
	if voice := n.Voices[key]; voice != "" {
		return voice
	}
	if role != "" && n.Roles[role] != "" {
		return n.Roles[role]
	}
	return n.Voice
}

func (s mcpServer) speechArgs(ctx context.Context, n flowNode, paths []string, dir string) ([]string, int64, error) {
	lines := []subtitle.Cue{{Text: n.Text}}
	if n.Kind == "dub" {
		doc, _, err := s.readDocument(ctx, paths[0])
		if err != nil {
			return nil, 0, err
		}
		lines = doc.Cues
		for i := range lines {
			lines[i].Position = i + 1
		}
		if len(paths) == 2 {
			lines = projectedLines(lines, n.Spans)
			if len(lines) == 0 {
				return nil, 0, errors.New("no dialogue on the selected timeline")
			}
		}
	}
	return s.speechTrack(ctx, n, lines, dir)
}

func (s mcpServer) speechTrack(ctx context.Context, n flowNode, lines []subtitle.Cue, dir string) ([]string, int64, error) {
	if err := n.validateSpeechModel(); err != nil {
		return nil, 0, err
	}
	template, err := s.speechTemplate(n.Model)
	if err != nil {
		return nil, 0, err
	}
	cacheID := fmt.Sprintf("%q:%q:%q:%x", n.Model, n.Language, n.Style, sha256.Sum256(template))
	if n.Model == qwenLarge || n.Model == qwenSmall {
		cacheID = "sampled-v1:" + cacheID
	}
	if id, ok := strings.CutPrefix(n.Model, "audiocpp:"); ok && flowID.MatchString(id) {
		// A changed local description is another model.
		raw, _ := os.ReadFile(filepath.Join(audiocppDir(s.tools.dataRoot), id+".json"))
		cacheID = fmt.Sprintf("%s:%x", cacheID, sha256.Sum256(raw))
	} else if n.Model == dotsModel {
		cacheID += ":" + audiocppPins.Models[0].Files[0].SHA256
	}
	cache := filepath.Join(s.tools.dataRoot, "cache", "speech-v1")
	if err := os.MkdirAll(cache, 0700); err != nil {
		return nil, 0, err
	}
	var pending []speechRequest
	files := make([]string, len(lines))
	unique := map[string]string{}
	for i, line := range lines {
		if strings.TrimSpace(line.Text) == "" || line.StartMs < 0 || n.Kind == "dub" && line.EndMs <= line.StartMs {
			return nil, 0, fmt.Errorf("invalid line %d", i+1)
		}
		number := strconv.Itoa(line.Position)
		voice := n.lineVoice(number)
		rate := n.lineTuning(number).Rate
		request := speechRequest{Text: line.Text, Voice: voice, Rate: rate}
		// Pitch and gain are post-processing; changing either reuses the take.
		signature := fmt.Sprintf("%q:%d:%s", voice, rate, line.Text)
		if id, ok := strings.CutPrefix(voice, clonePrefix); ok {
			v, path, err := s.tools.clonedVoice(id)
			if err != nil {
				return nil, 0, err
			}
			// A new recording under the same voice makes a new take.
			request.Voice, request.Reference, request.ReferenceText = "", path, v.Text
			signature = fmt.Sprintf("%s:%q:%s", v.SHA256, v.Text, signature)
		}
		if n.neuralSpeech() {
			signature = cacheID + ":" + signature
		}
		key := fmt.Sprintf("%x.pcm", sha256.Sum256([]byte(signature)))
		files[i] = filepath.Join(cache, key)
		if _, ok := unique[key]; ok {
			continue
		}
		if stat, err := os.Stat(files[i]); err == nil && stat.Size() > 0 && stat.Size()%2 == 0 {
			continue
		}
		temp := filepath.Join(dir, key)
		unique[key] = temp
		request.File = temp
		pending = append(pending, request)
	}
	if len(pending) > 0 {
		switch {
		case !n.neuralSpeech():
			if err := desktopSpeech(ctx, pending); err != nil {
				return nil, 0, err
			}
		case n.audiocpp():
			if err := s.audiocppSpeech(ctx, n, pending); err != nil {
				return nil, 0, fmt.Errorf("%s: %w", n.Model, err)
			}
		}
		mirliID, mirli := strings.CutPrefix(n.Model, "mirli:")
		if mirli {
			engine := s.tools.audioEngine
			if engine == nil {
				engine = &soundbox.Engine{Resources: s.tools.resources}
				defer engine.Close()
			}
			c := soundbox.Local()
			if _, err := engine.Connect(ctx, s.tools.dataRoot, c); err != nil {
				return nil, 0, err
			}
			var m soundbox.Model
			if err := c.Do(ctx, "GET", "models/"+mirliID, nil, &m); err != nil {
				return nil, 0, err
			}
			if !localMirliVoice(m) {
				return nil, 0, fmt.Errorf("Soundbox: %s requires an installed local speech model", mirliID)
			}
		}
		comfy := comfySpeech{dataRoot: s.tools.dataRoot}
		defer func() {
			if comfy.stop != nil {
				comfy.stop()
			}
		}()
		for i, item := range pending {
			if mirli {
				if err := s.mirliSpeech(ctx, mirliID, n, item); err != nil {
					return nil, 0, fmt.Errorf("%s, utterance %d: %w", n.Model, i+1, err)
				}
			} else if n.neuralSpeech() && !n.audiocpp() {
				if err := s.modelSpeech(ctx, n, item, template, &comfy); err != nil {
					return nil, 0, fmt.Errorf("%s, utterance %d: %w", n.Model, i+1, err)
				}
			}
			data, e := os.ReadFile(item.File)
			if e != nil {
				return nil, 0, e
			}
			if len(data) == 0 || len(data)%2 != 0 {
				return nil, 0, errors.New("empty or truncated voice output")
			}
			// Commit each finished line so a cancelled GPU batch can resume.
			if e = subtitle.Replace(filepath.Join(cache, filepath.Base(item.File)), data); e != nil {
				return nil, 0, e
			}
		}
	}
	// Accumulate overlapping voices in float32 before quantizing. A single
	// track-wide attenuation protects peaks without pumping between cues.
	f, err := os.Create(filepath.Join(dir, "mix.f32"))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var length int64
	for i, line := range lines {
		if err = ctx.Err(); err != nil {
			return nil, 0, err
		}
		tuning := n.lineTuning(strconv.Itoa(line.Position))
		source := files[i]
		if tuning.Pitch != 0 {
			shift := math.Exp2(float64(tuning.Pitch) / 12)
			filter := fmt.Sprintf("asetrate=%d,aresample=24000,atempo=%.8f", int(math.Round(24000*shift)), 1/shift)
			pitched := filepath.Join(dir, fmt.Sprintf("pitch%d.pcm", i))
			if err = s.ff(ctx, "-f", "s16le", "-ar", "24000", "-ac", "1", "-i", source, "-af", filter, "-f", "s16le", pitched); err != nil {
				return nil, 0, err
			}
			source = pitched
		}
		pcm, e := os.ReadFile(source)
		if e != nil {
			return nil, 0, e
		}
		// Mono 24 kHz signed 16-bit: exactly 48 bytes per millisecond.
		end := line.EndMs * 48
		if n.Kind == "speak" && end == 0 {
			end = int64(len(pcm))
		}
		start := line.StartMs * 48
		if int64(len(pcm)) > end-start {
			factor := float64(len(pcm)) / float64(end-start)
			if factor > 2 {
				return nil, 0, fmt.Errorf("line %d needs %.2fx speed; shorten the script", i+1, factor)
			}
			fitted := filepath.Join(dir, fmt.Sprintf("fit%d.pcm", i))
			if e = s.ff(ctx, "-f", "s16le", "-ar", "24000", "-ac", "1", "-i", source, "-af", fmt.Sprintf("atempo=%.6f", factor*1.03), "-f", "s16le", fitted); e != nil {
				return nil, 0, e
			}
			pcm, e = os.ReadFile(fitted)
			if e != nil {
				return nil, 0, e
			}
			if len(pcm) == 0 || int64(len(pcm)) > end-start {
				return nil, 0, fmt.Errorf("line %d does not fit without clipping", i+1)
			}
		}
		if len(pcm) == 0 {
			return nil, 0, fmt.Errorf("empty voice output on line %d", i+1)
		}
		mix := make([]byte, len(pcm)*2)
		if start < length {
			if _, e = f.ReadAt(mix, start*2); e != nil && e != io.EOF {
				return nil, 0, e
			}
		}
		gain := float32(math.Pow(10, float64(tuning.LevelDB)/20))
		for j := 0; j < len(pcm); j += 2 {
			sum := math.Float32frombits(binary.LittleEndian.Uint32(mix[2*j:]))
			sum += gain * float32(int16(binary.LittleEndian.Uint16(pcm[j:])))
			binary.LittleEndian.PutUint32(mix[2*j:], math.Float32bits(sum))
		}
		if _, e = f.WriteAt(mix, start*2); e != nil {
			return nil, 0, e
		}
		length = max(length, end)
	}
	track := filepath.Join(dir, "track.pcm")
	if err = finishVoiceMix(ctx, f, track, length); err != nil {
		return nil, 0, err
	}
	return []string{"-f", "s16le", "-ar", "24000", "-ac", "1", "-i", track}, length / 48, nil
}

func finishVoiceMix(ctx context.Context, mix *os.File, path string, length int64) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer out.Close()
	buf := make([]byte, 128*1024)
	peak := 32767.0
	for pass := 0; pass < 2; pass++ {
		if _, err = mix.Seek(0, io.SeekStart); err != nil {
			return err
		}
		for {
			if err = ctx.Err(); err != nil {
				return err
			}
			n, readErr := io.ReadFull(mix, buf)
			if readErr == io.EOF {
				break
			}
			if readErr != nil && readErr != io.ErrUnexpectedEOF {
				return readErr
			}
			for j := 0; j < n; j += 4 {
				v := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[j:])))
				if pass == 0 {
					peak = max(peak, math.Abs(v))
				} else {
					binary.LittleEndian.PutUint16(buf[j/2:], uint16(int16(math.Round(v*32767/peak))))
				}
			}
			if pass == 1 {
				if _, err = out.Write(buf[:n/2]); err != nil {
					return err
				}
			}
		}
	}
	return out.Truncate(length)
}

func desktopSpeech(ctx context.Context, pending []speechRequest) error {
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := jobs.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-Command", synthesizeDesktop)
	raw, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	cmd.Stdin = bytes.NewReader(raw)
	if b, e := cmd.CombinedOutput(); e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Windows speech: %w: %.1024s", e, b)
	}
	return nil
}
