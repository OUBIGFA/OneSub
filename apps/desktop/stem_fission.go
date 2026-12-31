package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

//go:embed stem_fission.py
var stemWorker string

// Recognition and standalone exports use the same decoded first audio track.
// The original media remains the project's timing and playback source.
type stemOptions struct {
	Model, Output, Quality, Device string
	Dereverb                       bool
}

func (o stemOptions) validate() error {
	if o.Model != models.StemSmall && o.Model != models.StemLarge {
		return fmt.Errorf("invalid Stem Fission model %q", o.Model)
	}
	switch o.Output {
	case "vocals", "pair", "four":
	default:
		return fmt.Errorf("invalid stem output %q", o.Output)
	}
	switch o.Quality {
	case "default", "medium", "high", "highest":
	default:
		return fmt.Errorf("invalid stem quality %q", o.Quality)
	}
	if o.Device != "cpu" && o.Device != "cuda" {
		return fmt.Errorf("invalid stem device %q", o.Device)
	}
	return nil
}

func (o stemOptions) channels() []string {
	names := []string{"vocals"}
	switch o.Output {
	case "pair":
		names = append(names, "accompaniment")
	case "four":
		names = append(names, "bass", "drums", "other")
	}
	if o.Dereverb && o.Output != "vocals" {
		names = append(names, "reverb")
	}
	return names
}

func (t toolset) separateAudio(ctx context.Context, prefs settings.Settings, source, work, out string, o stemOptions, step func(recognitionStep)) error {
	if err := o.validate(); err != nil {
		return err
	}
	step(recognitionStep{Stage: "extract"})
	mix := filepath.Join(work, "mix.f32")
	cmd := jobs.CommandContext(ctx, t.ffmpeg, "-nostdin", "-v", "error", "-xerror", "-i", source, "-map", "0:a:0", "-vn", "-ac", "2", "-ar", "44100", "-f", "f32le", mix)
	if err := jobs.Run(ctx, cmd, nil); err != nil {
		return fmt.Errorf("%s: %w", locales.RecognitionExtract(), err)
	}
	info, err := os.Stat(mix)
	if err != nil {
		return err
	}
	if info.Size() == 0 || info.Size()%8 != 0 {
		return errors.New(locales.ErrAudioMissing())
	}
	client, err := prefs.NetworkProxy.HTTPClient(2 * time.Hour)
	if err != nil {
		return err
	}
	progress := func(p models.Progress) {
		switch p.Stage {
		case models.StageDownload:
			step(recognitionStep{Stage: "stem-download", Done: int(100 * p.Done / p.Total), Total: 100})
		case models.StageVerify:
			step(recognitionStep{Stage: "verify"})
		case "install":
			step(recognitionStep{Stage: "stem-install", Done: int(p.Done), Total: int(p.Total)})
		}
	}
	step(recognitionStep{Stage: "stem-install"})
	exe, err := models.StemRuntime(ctx, client, t.dataRoot, o.Device, progress)
	if err != nil {
		return fmt.Errorf("Stem Fission (%s): %w", o.Device, err)
	}
	run := func(id, mode, stage string) error {
		m, err := models.StemWeights(id, mode == "four")
		if err != nil {
			return err
		}
		dir := t.modelPath(prefs, id)
		step(recognitionStep{Stage: "verify"})
		if m.FilesPresent(dir) {
			err = t.verified.Verify(ctx, m, dir)
		} else {
			err = models.Download(ctx, client, m, dir, progress)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", m.Label, err)
		}
		step(recognitionStep{Stage: stage})
		cmd := jobs.CommandContext(ctx, exe, "-I", "-B", "-X", "utf8", "-c", stemWorker, work, strings.TrimPrefix(id, "stem-fission-"), dir, o.Device, o.Quality, mode)
		cmd.Dir = filepath.Dir(exe)
		err = jobs.Run(ctx, cmd, func(line string) {
			var done, total int64
			if n, _ := fmt.Sscan(line, &done, &total); n == 2 && total > 0 && done >= 0 && done <= total {
				step(recognitionStep{Stage: stage, Done: int(100 * done / total), Total: 100})
			}
		})
		if err != nil {
			return fmt.Errorf("%s (%s): %w", m.Label, o.Device, err)
		}
		return nil
	}
	if err = run(o.Model, o.Output, "separate"); err != nil {
		return err
	}
	if o.Dereverb {
		mode := "dry"
		if o.Output == "vocals" {
			mode = "clean"
		}
		if err = run(models.StemDereverb, mode, "stem-dereverb"); err != nil {
			return err
		}
	}
	step(recognitionStep{Stage: "stem-write"})
	for _, name := range o.channels() {
		input := name
		if o.Dereverb && name == "vocals" {
			input = "dry"
		}
		raw := filepath.Join(work, input+".f32")
		if f, e := os.Stat(raw); e != nil || f.Size() != info.Size() {
			return fmt.Errorf("Stem Fission: %s", locales.ErrStemLength(name))
		}
		path := filepath.Join(out, name+".wav")
		cmd := jobs.CommandContext(ctx, t.ffmpeg, "-nostdin", "-v", "error", "-xerror", "-f", "f32le", "-ar", "44100", "-ac", "2", "-i", raw, "-c:a", "pcm_f32le", "-rf64", "auto", path)
		if err = jobs.Run(ctx, cmd, nil); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Publish the complete set together in a new folder. Failed and cancelled
// jobs cannot expose a partial result, or replace earlier exports.
func (t toolset) exportStems(ctx context.Context, prefs settings.Settings, source, parent string, o stemOptions, step func(recognitionStep)) (map[string]string, error) {
	if parent == "" {
		parent = filepath.Dir(source)
	}
	work, err := os.MkdirTemp(t.worker.Scratch, "stem-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	stage, err := os.MkdirTemp(parent, ".onesub-stems-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err = t.separateAudio(ctx, prefs, source, work, stage, o, step); err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + "-stems"
	for n := 1; ; n++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		folder := filepath.Join(parent, name)
		if n > 1 {
			folder = fmt.Sprintf("%s (%d)", folder, n)
		}
		if _, e := os.Lstat(folder); e == nil {
			continue
		} else if !os.IsNotExist(e) {
			return nil, e
		}
		if err = os.Rename(stage, folder); err != nil {
			return nil, err
		}
		paths := map[string]string{}
		for _, ch := range o.channels() {
			paths[ch] = filepath.Join(folder, ch+".wav")
		}
		return paths, nil
	}
}
