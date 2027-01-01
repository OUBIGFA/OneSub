package main

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/google/uuid"
)

// The bundled Windows server does not expose a story captions route.
func dialogueCaptions(segments []soundbox.Segment, format string) ([]byte, error) {
	lines := slices.Clone(segments)
	slices.SortStableFunc(lines, func(a, b soundbox.Segment) int { return cmp.Compare(a.Start, b.Start) })
	var out strings.Builder
	if format == "vtt" {
		out.WriteString("WEBVTT\n\n")
	}
	clock := func(seconds float64) string {
		v := srtClock(int64(math.Round(seconds * 1000)))
		if format == "vtt" {
			return strings.Replace(v, ",", ".", 1)
		}
		return v
	}
	i := 0
	for _, line := range lines {
		text := strings.TrimSpace(strings.ReplaceAll(line.Text, "\r", ""))
		if text == "" || line.Kind == "pause" {
			continue
		}
		if line.Duration <= 0 {
			return nil, fmt.Errorf("%s: %s", l.SfxUntimed(), text)
		}
		i++
		if format == "srt" {
			fmt.Fprintf(&out, "%d\n", i)
		} else {
			text = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
		}
		text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' }), "\n")
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", clock(line.Start), clock(line.Start+line.Duration), text)
	}
	if i == 0 {
		return nil, fmt.Errorf("%s", l.SfxUntimed())
	}
	return []byte(out.String()), nil
}

func (a *NativeApp) saveDialogue(segments []soundbox.Segment, format string) {
	data, err := dialogueCaptions(segments, format)
	if err != nil {
		a.sound.failure = err.Error()
		return
	}
	a.runSound(l.MenuExportSubtitles(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: l.MenuExportSubtitles(), DefaultPath: "dialogue." + format})
		if err != nil || path == "" {
			return nil, err
		}
		if err = subtitle.Publish(path, data); err != nil {
			return nil, err
		}
		return func() { a.lastOutput = path; a.sound.message = path }, nil
	})
}

type soundPreset struct {
	ID, Name, Format, Channels, Naming string
	BuiltIn                            bool     `json:"built_in"`
	Case                               string   `json:"name_case"`
	Rate                               int      `json:"sample_rate"`
	Bits                               int      `json:"bit_depth"`
	Peak                               *float64 `json:"peak_db"`
}
type soundExportPanel struct {
	presets                  []soundPreset
	current                  soundPreset
	check                    bool
	peak                     float64
	rate, bits, name, folder string
}

func (e *soundExportPanel) use(p soundPreset) {
	e.current = p
	e.rate, e.bits = strconv.Itoa(p.Rate), strconv.Itoa(p.Bits)
	e.check, e.peak = p.Peak != nil, -1
	if e.check {
		e.peak = *p.Peak
	}
	e.name = p.Name
	if p.BuiltIn {
		e.name = ""
	}
}
func (e *soundExportPanel) settings() soundPreset {
	v := e.current
	v.Rate, _ = strconv.Atoi(e.rate)
	v.Bits, _ = strconv.Atoi(e.bits)
	v.Peak = nil
	if e.check {
		peak := e.peak
		v.Peak = &peak
	}
	return v
}

func soundPresets(root string) ([]soundPreset, error) {
	peak := -1.
	var out []soundPreset
	for _, p := range []soundPreset{
		{ID: "godot", Name: "Godot", Format: "wav", Rate: 44100, Channels: "mono", Case: "snake"},
		{ID: "godot-music", Name: "Godot Music", Format: "ogg", Rate: 44100, Channels: "source", Case: "snake"},
		{ID: "unity", Name: "Unity", Format: "wav", Rate: 48000, Channels: "source", Case: "pascal"},
		{ID: "unreal", Name: "Unreal", Format: "wav", Rate: 48000, Channels: "source", Case: "pascal"},
		{ID: "web", Name: "Web", Format: "mp3", Rate: 44100, Channels: "source", Case: "kebab"},
		{ID: "mobile", Name: "Mobile", Format: "mp3", Rate: 44100, Channels: "source", Case: "snake"},
	} {
		p.Peak, p.Bits, p.Naming, p.BuiltIn = &peak, 16, "{name}", true
		out = append(out, p)
	}
	data, err := os.ReadFile(filepath.Join(root, "sound-presets.json"))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var custom []soundPreset
	if err = json.Unmarshal(data, &custom); err != nil {
		return out, err
	}
	return append(out, custom...), nil
}

func (a *NativeApp) soundExportView() {
	p, e := &a.sound, &a.sound.export
	if len(e.presets) == 0 {
		muted(l.SfxNone())
		return
	}
	if e.current.ID == "" {
		e.use(e.presets[0])
	}
	var opts []option
	for _, v := range e.presets {
		opts = append(opts, option{v.ID, v.Name})
	}
	stepHeading(2, l.SfxFileFormat())
	v := &e.current
	idSelect(&v.ID, opts).Label(l.SfxExportPreset()).OnChange(viewAction(func() {
		for _, preset := range e.presets {
			if preset.ID == v.ID {
				e.use(preset)
				break
			}
		}
	}))

	soundRow(func() {
		idSelect(&v.Format, soundOptions("wav,ogg,opus,mp3", "WAV,OGG Vorbis,Opus,MP3")).Label(l.SfxFileFormat()).OnChange(viewAction(func() {
			if v.Format == "opus" {
				e.rate = "48000"
			}
		}))
		rates := soundOptions("22050,44100,48000", "22.05 kHz,44.1 kHz,48 kHz")
		if v.Format == "opus" {
			rates = rates[2:]
		}
		idSelect(&e.rate, rates).Label(l.SfxSampleRate())
		if v.Format == "wav" {
			idSelect(&e.bits, soundOptions("16,24", "16 bit,24 bit")).Label(l.SfxBitDepth())
		}
		idSelect(&v.Channels, soundOptions("source,mono,stereo", l.SfxChannels())).Label(l.SfxChannelsLabel())
	})
	inlineSwitch(&e.check, l.SfxPeak())
	if e.check {
		soundNumber("dBTP", &e.peak, -24, 0, .5)
	}
	soundText(l.SfxNaming(), &v.Naming, "{index}-{name}-{id}", false)
	idSelect(&v.Case, soundOptions("keep,snake,kebab,pascal", l.SfxCases())).Label(l.SfxCasesLabel())
	soundText(l.SfxPresetName(), &e.name, "", false)
	soundRow(func() {
		save := func(update bool) {
			preset := e.settings()
			preset.Name, preset.BuiltIn = strings.TrimSpace(e.name), false
			if !update {
				preset.ID = uuid.NewString()
			}
			var custom []soundPreset
			for _, v := range e.presets {
				if !v.BuiltIn && v.ID != preset.ID {
					custom = append(custom, v)
				}
			}
			data, err := json.Marshal(append(custom, preset))
			if err == nil {
				err = settings.WritePrivateFile(filepath.Join(a.dataRoot, "sound-presets.json"), data)
			}
			if err != nil {
				p.failure = err.Error()
				return
			}
			e.presets = slices.DeleteFunc(e.presets, func(v soundPreset) bool { return v.ID == preset.ID })
			e.presets = append(e.presets, preset)
			e.use(preset)
			p.failure = ""
		}
		soundButton(l.SfxNewPreset(), p.busy() || strings.TrimSpace(e.name) == "", func() { save(false) })
		if !v.BuiltIn {
			soundButton(l.SfxUpdate(), p.busy() || strings.TrimSpace(e.name) == "", func() { save(true) })
		}
	})
	stepHeading(3, l.ProjectSaveAs())
	soundRow(func() {
		id := a.selectedSound().ID
		soundButton(l.SfxExportOne(), p.busy() || id == "", func() { a.exportSoundSet([]string{id}) })
		soundButton(l.SfxExportPage(), p.busy() || len(p.library.Items) == 0, func() {
			var ids []string
			for _, s := range p.library.Items {
				ids = append(ids, s.ID)
			}
			a.exportSoundSet(ids)
		})
	})
	if e.folder != "" {
		elidedText(e.folder)
		soundButton(l.SfxSaveZIP(), p.busy(), func() {
			folder := e.folder
			a.runSound(l.SfxSaveZIP(), func(ctx context.Context, c soundbox.Client) (func(), error) {
				path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: l.SfxSaveZIP(), DefaultPath: filepath.Base(folder) + ".zip"})
				if err != nil || path == "" {
					return nil, err
				}
				if err = zipSounds(folder, path); err != nil {
					return nil, err
				}
				return func() { a.lastOutput = path }, nil
			})
		})
	}
}

func zipSounds(folder, path string) error {
	files, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".sound-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	z := zip.NewWriter(out)
	for _, entry := range files {
		if !entry.Type().IsRegular() {
			continue
		}
		name := entry.Name()
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(folder, name))
		if err != nil {
			return err
		}
		_, err = io.Copy(w, f)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Link(out.Name(), path)
}
func (a *NativeApp) exportSoundSet(ids []string) {
	e := &a.sound.export
	preset := e.settings()
	a.runSound(l.SfxExportPreset(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: l.RecognitionChooseFolder(), Directory: true})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		folder, err := exportSoundFiles(ctx, c, a.ffmpeg, paths[0], preset, ids)
		if err != nil {
			return nil, err
		}
		return func() { e.folder = folder; a.lastOutput = folder }, nil
	})
}

func (v soundPreset) filename(s soundbox.Sound, i int) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s.Name)
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	switch v.Case {
	case "snake":
		name = strings.ToLower(strings.Join(words, "_"))
	case "kebab":
		name = strings.ToLower(strings.Join(words, "-"))
	case "pascal":
		for i, w := range words {
			rs := []rune(w)
			rs[0] = unicode.ToUpper(rs[0])
			words[i] = string(rs)
		}
		name = strings.Join(words, "")
	}
	if name == "" {
		name = s.ID
	}
	return strings.TrimSpace(strings.NewReplacer("{name}", name, "{index}", fmt.Sprintf("%03d", i+1), "{id}", s.ID).Replace(v.Naming)) + "." + v.Format
}

// v0.11.1 on Windows has no sound-export routes. Publish only after every
// file and its manifest are complete, using OneSub's bundled encoders.
func exportSoundFiles(ctx context.Context, c soundbox.Client, ff, parent string, v soundPreset, ids []string) (string, error) {
	codec := map[string]string{"wav": "pcm_s16le", "ogg": "libvorbis", "opus": "libopus", "mp3": "libmp3lame"}[v.Format]
	if v.Format == "wav" && v.Bits == 24 {
		codec = "pcm_s24le"
	}
	if codec == "" || v.Naming == "" || strings.ContainsAny(v.Naming, `<>:"/\|?*`) {
		return "", fmt.Errorf("%s: %s", l.SfxNaming(), v.Naming)
	}
	temp, err := os.MkdirTemp(parent, ".sound-export-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	var manifest []soundbox.Body
	names := map[string]bool{}
	for i, id := range ids {
		var s soundbox.Sound
		if err = c.Do(ctx, "GET", "sounds/"+url.PathEscape(id), nil, &s); err != nil {
			return "", err
		}
		name := v.filename(s, i)
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return "", fmt.Errorf("%s: %s", l.SfxNaming(), name)
		}
		for k := 2; names[strings.ToLower(name)]; k++ {
			name = fmt.Sprintf("%s-%d.%s", strings.TrimSuffix(v.filename(s, i), "."+v.Format), k, v.Format)
		}
		names[strings.ToLower(name)] = true
		source := filepath.Join(temp, ".source-"+uuid.NewString()+".wav")
		if err = c.Export(ctx, id, source); err != nil {
			return "", err
		}
		args := []string{"-v", "error", "-nostdin", "-i", source, "-vn"}
		if v.Peak != nil {
			filter := fmt.Sprintf("aresample=192000,alimiter=limit=%f:level=false:latency=true", math.Pow(10, *v.Peak/20))
			args = append(args, "-af", filter)
		}
		if v.Channels == "mono" {
			args = append(args, "-ac", "1")
		} else if v.Channels == "stereo" {
			args = append(args, "-ac", "2")
		}
		args = append(args, "-ar", strconv.Itoa(v.Rate), "-c:a", codec, filepath.Join(temp, name))
		if err = jobs.Run(ctx, jobs.CommandContext(ctx, ff, args...), nil); err != nil {
			return "", err
		}
		if err = os.Remove(source); err != nil {
			return "", err
		}
		manifest = append(manifest, soundbox.Body{"sound_id": id, "name": s.Name, "file": name})
	}
	data, err := json.MarshalIndent(soundbox.Body{"preset": v, "sounds": manifest}, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(temp, "manifest.json"), data, 0600); err != nil {
		return "", err
	}
	folder := filepath.Join(parent, "Soundbox-"+time.Now().Format("20060102-150405")+"-"+uuid.NewString()[:6])
	return folder, os.Rename(temp, folder)
}
