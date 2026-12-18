package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// fileTranslation is one subtitle file to translate outside the workbench,
// for MCP and the translation queue.
type fileTranslation struct {
	Source string
	// Output is the new file; "" publishes beside the source, or in the
	// translation folder, named after the target language.
	Output          string
	SpeakerArtifact string
	// CacheScope keeps a stopped queue item's finished batches reusable;
	// "" shares the plain result cache.
	CacheScope string
	Client     *http.Client // shared only within the running queue
	Observe    func(translator.Event)
}

type fileTranslated struct {
	Path     string
	Document subtitle.Document
	Warnings []string
	Resumed  int
}

// translationTools are the subtitle skill's rules and its checker, as the
// window finds them.
func (t toolset) translationTools() (string, translator.Checker) {
	root := filepath.Join(t.resources, "srt-subtitle-translator")
	if v := os.Getenv("ONESUB_SKILL_ROOT"); v != "" {
		root = v
	}
	executable := filepath.Join(t.resources, "skill-tools", "OneSub.SkillTools.exe")
	if v := os.Getenv("ONESUB_SKILL_WORKER"); v != "" {
		executable = v
	}
	return root, translator.Checker{Executable: executable, SkillRoot: root, Scratch: t.worker.Scratch, Subtitle: t.worker}
}

// translationReady checks, before any request, what every file of a run
// needs: a service, a model, its key and a valid rebuild phase.
func translationReady(prefs settings.Settings) error {
	if strings.TrimSpace(prefs.ProviderURL) == "" || strings.TrimSpace(prefs.ProviderModel) == "" {
		return errors.New(locales.TranslationServiceUnconfigured())
	}
	if err := prefs.NetworkProxy.Validate(); err != nil {
		return err
	}
	if _, err := security.ReadKey(prefs.CredentialScope()); err != nil {
		return err
	}
	_, _, err := prefs.RebuildPhase()
	return err
}

// translateFile translates a whole subtitle file with the window's service,
// rules and checks, and publishes the result. A translation that fails the
// full-file check is not saved, as the window does not accept it.
func (t toolset) translateFile(ctx context.Context, prefs settings.Settings, job fileTranslation) (fileTranslated, error) {
	key, err := security.ReadKey(prefs.CredentialScope())
	if err != nil {
		return fileTranslated{}, err
	}
	if job.Client == nil {
		job.Client, err = prefs.NetworkProxy.HTTPClient(0)
		if err != nil {
			return fileTranslated{}, err
		}
		defer job.Client.CloseIdleConnections()
	}
	doc, err := t.worker.Read(ctx, job.Source)
	if err != nil {
		return fileTranslated{}, err
	}
	root, checker := t.translationTools()
	doc, err = attachSpeakerArtifact(doc, job.SpeakerArtifact)
	if err != nil {
		return fileTranslated{}, err
	}
	config := translator.Config{Endpoint: prefs.ProviderURL, API: prefs.ProviderAPI, Model: prefs.ProviderModel, Key: key, Client: job.Client, TargetLanguage: prefs.TargetLanguage, SkillRoot: root, Glossary: prefs.Glossary, Domain3D: prefs.Domain3D, ProfileID: prefs.TranslationProfile, ProfilesDir: filepath.Join(t.dataRoot, "translation-styles"), OptimizeTimeline: prefs.OptimizeTimeline, MaxRequests: int(prefs.MaxRequests), CacheDir: filepath.Join(t.dataRoot, "cache", "translation"), CacheScope: job.CacheScope, Observe: job.Observe}
	config.Concurrency, config.BatchSize = prefs.TranslationConcurrency, prefs.TranslationBatchSize
	config.Punctuation = prefs.TextPunctuation()
	config.AutoSpacing = prefs.AutoSpacing
	if info := prefs.ModelInfo(); info != nil {
		config.MaxOutputTokens = info.MaxOutputTokens
	}
	checkpoint := t.translationCheckpoint(job.CacheScope, prefs)
	if config.Resume = checkpoint.load(); config.Resume == nil {
		rebuild, rebuildScope, err := prefs.RebuildPhase()
		if err != nil {
			return fileTranslated{}, err
		}
		if rebuild != nil {
			if rebuild.Key, err = security.ReadKey(rebuildScope); err != nil {
				return fileTranslated{}, err
			}
			config.Rebuild = rebuild
		}
	}
	// The frozen subtitles are saved as soon as the timeline is decided, and
	// the accepted translations when a run stops: continuing a stopped or
	// failed file neither rebuilds the timeline again nor pays twice for a
	// finished batch, whichever translation model it then uses.
	observe := config.Observe
	config.Observe = func(ev translator.Event) {
		if ev.Resume != nil {
			checkpoint.save(ev.Resume)
		}
		if observe != nil {
			observe(ev)
		}
	}
	result, err := translator.Translate(ctx, config, doc)
	if err != nil && config.Resume != nil && err.Error() == locales.TranslationResumeStale() {
		// The source or the rules changed since the checkpoint: start over.
		checkpoint.clear()
		return t.translateFile(ctx, prefs, job)
	}
	if err != nil {
		if result.Resume != nil {
			checkpoint.save(result.Resume)
		}
		return fileTranslated{}, err
	}
	checkpoint.clear()
	out, err := subtitle.SelectOutput(result.Document, subtitle.OutputOptions{Mode: "translation"})
	if err != nil {
		return fileTranslated{}, err
	}
	checks, data, err := checker.CheckFile(ctx, doc, out, prefs.TargetLanguage, !result.Report.Rebuilt)
	if err != nil {
		return fileTranslated{}, err
	}
	if len(checks.Errors) > 0 {
		return fileTranslated{}, errors.New(locales.TranslationQueueCheckFailed(strings.Join(checks.Errors, "; ")))
	}
	if err = ctx.Err(); err != nil {
		return fileTranslated{}, err
	}
	path := job.Output
	if path == "" {
		ext := strings.TrimPrefix(filepath.Ext(job.Source), ".")
		stem := strings.TrimSuffix(filepath.Base(job.Source), filepath.Ext(job.Source)) + "-" + translationSuffix(prefs.TargetLanguage)
		dir := prefs.TranslationDir
		if dir == "" {
			dir = filepath.Dir(job.Source)
		}
		path, err = publishBeside(dir, stem, ext, data)
	} else {
		err = subtitle.Publish(path, data)
	}
	if err != nil {
		return fileTranslated{}, err
	}
	warnings := append(append([]string{}, checks.Warnings...), result.Report.Warnings...)
	return fileTranslated{Path: path, Document: out, Warnings: warnings, Resumed: result.Report.Resumed}, nil
}

// translationCheckpoint is where a queue item keeps its frozen subtitles
// and accepted translations between runs. Only items with a cache scope
// have one; the target language and timing mode it was made for travel with
// it, so a changed setting starts the file over instead of mixing results.
type translationCheckpoint struct {
	path              string
	target            string
	optimize          bool
	profile, glossary string
}

type savedCheckpoint struct {
	Target   string                  `json:"target"`
	Optimize bool                    `json:"optimize"`
	Profile  string                  `json:"profile"`
	Glossary string                  `json:"glossary"`
	Resume   *translator.ResumeState `json:"resume"`
}

func (t toolset) translationCheckpoint(scope string, prefs settings.Settings) translationCheckpoint {
	c := translationCheckpoint{target: prefs.TargetLanguage, optimize: prefs.OptimizeTimeline, profile: prefs.TranslationProfile, glossary: prefs.Glossary}
	if scope != "" && t.dataRoot != "" {
		c.path = filepath.Join(t.dataRoot, "cache", "translation-resume", scope+".json")
	}
	return c
}

func (c translationCheckpoint) load() *translator.ResumeState {
	if c.path == "" {
		return nil
	}
	data, err := os.ReadFile(c.path)
	var saved savedCheckpoint
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Resume == nil {
		return nil
	}
	if saved.Target != c.target || saved.Optimize != c.optimize || saved.Profile != c.profile || saved.Glossary != c.glossary {
		c.clear()
		return nil
	}
	return saved.Resume
}

// save writes the checkpoint; a failed write costs only the resume.
func (c translationCheckpoint) save(resume *translator.ResumeState) {
	if c.path == "" {
		return
	}
	data, err := json.Marshal(savedCheckpoint{Target: c.target, Optimize: c.optimize, Profile: c.profile, Glossary: c.glossary, Resume: resume})
	if err == nil && os.MkdirAll(filepath.Dir(c.path), 0700) == nil {
		_ = subtitle.Replace(c.path, data)
	}
}

func (c translationCheckpoint) clear() {
	if c.path != "" {
		_ = os.Remove(c.path)
	}
}

// translationEventLabel names a run's stage and its counts.
func translationEventLabel(ev translator.Event) string {
	switch ev.Stage {
	case "segment":
		return locales.TranslationSegmenting(ev.Done, ev.Total)
	case "translate":
		return locales.TranslationProgress(ev.Done, ev.Total)
	}
	return locales.TranslationAnalyzing()
}
