package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/transcribe"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func cohereSelected(id string) bool {
	model, err := models.ByID(id)
	return err == nil && model.Cohere()
}

func (t toolset) recognizeWithCohere(ctx context.Context, prefs settings.Settings, model models.Model, dir, vad, source string, step func(recognitionStep)) (srt string, words []byte, cleanup func(), err error) {
	scratch, err := os.MkdirTemp(t.worker.Scratch, "cohere-")
	if err != nil {
		return
	}
	cleanup = func() { os.RemoveAll(scratch) }
	defer func() {
		if err != nil {
			cleanup()
			cleanup = nil
		}
	}()
	wav := filepath.Join(scratch, "input.wav")
	step(recognitionStep{Stage: "extract"})
	if err = jobs.Run(ctx, jobs.CommandContext(ctx, t.ffmpeg, "-v", "error", "-i", source, "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav), nil); err != nil {
		return
	}
	step(recognitionStep{Stage: "vad"})
	// Bound per-request memory, while leaving the model's native 35 s energy
	// chunker in charge inside each confirmed speech region.
	regions, detectErr := detectSpeech(ctx, vad, wav, 120000)
	if detectErr != nil {
		err = detectErr
		return
	}
	if len(regions) == 0 {
		err = errors.New(locales.RecognitionNoSpeech())
		return
	}
	cues, recognizeErr := t.recognizeCohere(ctx, prefs, model, dir, wav, scratch, regions, step)
	if recognizeErr != nil {
		err = recognizeErr
		return
	}
	if len(cues) == 0 {
		err = errors.New(locales.RecognitionNoSpeech())
		return
	}
	all := []subtitle.Word{}
	for i := range cues {
		cues[i].ID = fmt.Sprintf("asr-%d", i)
		all = append(all, cues[i].Words...)
		cues[i].Words = nil
	}
	data, writeErr := t.worker.Write(ctx, subtitle.Document{Format: "srt", TargetFormat: "srt", Cues: cues})
	if writeErr != nil {
		err = writeErr
		return
	}
	srt = filepath.Join(scratch, "result.srt")
	if err = os.WriteFile(srt, data, 0600); err != nil {
		return
	}
	words, err = subtitle.MarshalOneAsrWords(all)
	return
}

func (t toolset) recognizeCohere(ctx context.Context, prefs settings.Settings, model models.Model, modelDir, wav, scratch string, regions []speechRegion, step func(recognitionStep)) ([]subtitle.Cue, error) {
	absModelDir, err := filepath.Abs(modelDir)
	if err != nil {
		return nil, err
	}
	modelInfo, err := os.Stat(absModelDir)
	if err != nil || !modelInfo.IsDir() {
		return nil, errors.New(locales.ErrModelFolder(model.ID))
	}
	runtimeDir := t.cohereCPU()
	var cuda *transcribe.CUDAFiles
	if prefs.CohereBackend == "cuda" {
		status, err := t.prepareCohereCUDAStatus(ctx, prefs.CohereCUDAFolder, prefs.CohereCUDASelection, false)
		if err != nil {
			return nil, err
		}
		if !status.Ready {
			return nil, status.needed()
		}
		runtimeDir, cuda = status.Directory, &status.Files
	}
	absRuntimeDir, err := filepath.Abs(runtimeDir)
	if err != nil {
		return nil, err
	}
	absWav, err := filepath.Abs(wav)
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Set the child's working directory to the model folder and pass only the
	// ASCII GGUF filename, avoiding junctions and ANSI path issues on any drive.
	request := cohereRequest{CUDA: cuda, Model: model.Files[0].Name, Audio: absWav, Backend: prefs.CohereBackend, Language: prefs.Language, Mode: prefs.CohereMode, Regions: regions}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	command := jobs.CommandContext(ctx, self, "cohere", absRuntimeDir)
	command.Dir = absModelDir
	command.Stdin = bytes.NewReader(data)
	results := make([]transcribe.Result, 0, len(regions))
	var protocolErr error
	step(recognitionStep{Stage: "load-asr"})
	err = jobs.Run(ctx, command, func(line string) {
		if protocolErr != nil {
			return
		}
		var result transcribe.Result
		if e := json.Unmarshal([]byte(line), &result); e != nil {
			protocolErr = e
			return
		}
		if result.Index != len(results) || len(results) >= len(regions) {
			protocolErr = errors.New("invalid Cohere result sequence")
			return
		}
		results = append(results, result)
		step(recognitionStep{Stage: "transcribe", Done: len(results), Total: len(regions)})
	})
	if err != nil {
		return nil, err
	}
	if protocolErr != nil {
		return nil, protocolErr
	}
	if len(results) != len(regions) {
		return nil, errors.New("incomplete Cohere results")
	}
	cues := []subtitle.Cue{}
	for i, result := range results {
		if strings.TrimSpace(result.Text) == "" {
			continue
		}
		region := regions[i]
		if prefs.CohereRealign {
			step(recognitionStep{Stage: "align", Done: i + 1, Total: len(results)})
			result, err = t.realignCohere(ctx, prefs, result, wav, scratch, region, i)
			if err != nil {
				return nil, err
			}
		}
		words, err := result.TimedWords(region.EndMs - region.StartMs)
		if err != nil {
			return nil, err
		}
		for j := range words {
			words[j].StartMs += region.StartMs
			words[j].EndMs += region.StartMs
		}
		cues = append(cues, subtitle.Cue{Position: len(cues), Text: result.Text, OriginalText: result.Text, StartMs: words[0].StartMs, EndMs: words[len(words)-1].EndMs, Words: words})
	}
	return cues, nil
}

// OneAsr's align command is explicitly CTC-only. Keep the original transcript
// and consume only its versioned timeline; the shared validator rejects changed
// or missing words instead of replacing text with the aligner's rendered SRT.
func (t toolset) realignCohere(ctx context.Context, prefs settings.Settings, result transcribe.Result, wav, scratch string, region speechRegion, index int) (transcribe.Result, error) {
	dir := filepath.Join(scratch, fmt.Sprintf("align-%06d", index))
	if err := os.Mkdir(dir, 0700); err != nil {
		return result, err
	}
	pcm, err := openPCM(wav)
	if err != nil {
		return result, err
	}
	defer pcm.Close()
	audio := filepath.Join(dir, "audio.wav")
	if err = pcm.write(audio, region); err != nil {
		return result, err
	}
	text := filepath.Join(dir, "transcript.txt")
	if err = os.WriteFile(text, []byte(result.Text), 0600); err != nil {
		return result, err
	}
	install := filepath.Join(t.resources, "oneasr")
	if override := os.Getenv("ONESUB_ONEASR_ROOT"); override != "" {
		install = override
	}
	// CTC uses its multilingual vocabulary directly; auto is not mapped to a
	// Qwen language. The language flag only selects OneAsr's text layout rules.
	language := prefs.Language
	if language == "auto" {
		language = "en"
	}
	args := []string{"align", "--audio", audio, "--text", text, "--aligner-model-dir", t.modelPath(prefs, "omniASR-CTC-300M-v2-hf"), "--app-root", install, "--data-root", dir, "--output-dir", dir, "--language", language, "--backend", prefs.Backend, "--script", "original"}
	if err = jobs.Run(ctx, jobs.CommandContext(ctx, filepath.Join(install, "oneasr-cli.exe"), args...), nil); err != nil {
		return result, err
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.timeline.json"))
	if err != nil || len(paths) != 1 {
		return result, fmt.Errorf("missing CTC alignment timeline: %v", err)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		return result, err
	}
	var timeline struct {
		Version int `json:"version"`
		Words   []struct {
			Text       string `json:"text"`
			Start, End float64
		} `json:"words"`
	}
	if err = json.Unmarshal(raw, &timeline); err != nil {
		return result, err
	}
	if timeline.Version != 1 {
		return result, errors.New("unsupported CTC timeline version")
	}
	// Reuse the existing seconds-to-ms validation before attaching text.
	encoded, err := json.Marshal(map[string]any{"unit": "aligner_token", "word_count": len(timeline.Words), "words": timeline.Words})
	if err != nil {
		return result, err
	}
	words, err := subtitle.ParseOneAsrWords(encoded)
	if err != nil {
		return result, err
	}
	result.Words = nil
	for _, word := range words {
		result.Words = append(result.Words, transcribe.Word{Text: word.Text, StartMs: word.StartMs, EndMs: word.EndMs})
	}
	return result, nil
}
