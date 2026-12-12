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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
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
	lines := []subtitle.Cue{{Text: n.Text}}
	if n.Kind == "dub" {
		doc, _, err := s.readDocument(ctx, paths[0])
		if err != nil {
			return nil, 0, err
		}
		lines = doc.Cues
		if len(paths) == 2 {
			lines = projectedLines(lines, n.Spans)
			if len(lines) == 0 {
				return nil, 0, errors.New("no dialogue on the selected timeline")
			}
		}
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
		number := i + 1
		if len(paths) == 2 {
			number = line.Position
		}
		voice := n.lineVoice(strconv.Itoa(number))
		signature := fmt.Sprintf("%q:%d:%s", voice, n.Rate, line.Text)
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
		pending = append(pending, speechRequest{line.Text, voice, temp, n.Rate})
	}
	if len(pending) > 0 {
		if !n.neuralSpeech() {
			if err := desktopSpeech(ctx, pending); err != nil {
				return nil, 0, err
			}
		}
		comfy := comfySpeech{dataRoot: s.tools.dataRoot}
		defer func() {
			if comfy.stop != nil {
				comfy.stop()
			}
		}()
		for i, item := range pending {
			if n.neuralSpeech() {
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
	track := filepath.Join(dir, "track.pcm")
	f, err := os.Create(track)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var length int64
	for i, line := range lines {
		if err = ctx.Err(); err != nil {
			return nil, 0, err
		}
		pcm, e := os.ReadFile(files[i])
		if e != nil {
			return nil, 0, e
		}
		// Mono 24 kHz signed 16-bit: exactly 48 bytes per millisecond.
		end := line.EndMs * 48
		if n.Kind == "speak" {
			end = int64(len(pcm))
		}
		start := line.StartMs * 48
		if int64(len(pcm)) > end-start {
			factor := float64(len(pcm)) / float64(end-start)
			if factor > 2 {
				return nil, 0, fmt.Errorf("line %d needs %.2fx speed; shorten the script", i+1, factor)
			}
			fitted := filepath.Join(dir, fmt.Sprintf("fit%d.pcm", i))
			if e = s.ff(ctx, "-f", "s16le", "-ar", "24000", "-ac", "1", "-i", files[i], "-af", fmt.Sprintf("atempo=%.6f", factor*1.03), "-f", "s16le", fitted); e != nil {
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
		// Mix simultaneous cues instead of overwriting an earlier speaker.
		if start < length {
			prior := make([]byte, len(pcm))
			if _, e = f.ReadAt(prior, start); e != nil && e != io.EOF {
				return nil, 0, e
			}
			for j := 0; j < len(pcm); j += 2 {
				sum := int(int16(binary.LittleEndian.Uint16(pcm[j:]))) + int(int16(binary.LittleEndian.Uint16(prior[j:])))
				binary.LittleEndian.PutUint16(pcm[j:], uint16(max(-32768, min(32767, sum))))
			}
		}
		if _, e = f.WriteAt(pcm, start); e != nil {
			return nil, 0, e
		}
		length = max(length, end)
	}
	if err = f.Truncate(length); err != nil {
		return nil, 0, err
	}
	return []string{"-f", "s16le", "-ar", "24000", "-ac", "1", "-i", track}, length / 48, nil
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
