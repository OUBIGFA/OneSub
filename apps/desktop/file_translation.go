package main

import (
	"context"
	"errors"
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
	client, err := prefs.NetworkProxy.HTTPClient(0)
	if err != nil {
		return fileTranslated{}, err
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
	config := translator.Config{Endpoint: prefs.ProviderURL, API: prefs.ProviderAPI, Model: prefs.ProviderModel, Key: key, Client: client, TargetLanguage: prefs.TargetLanguage, SkillRoot: root, Glossary: prefs.Glossary, Domain3D: prefs.Domain3D, ProfileID: prefs.TranslationProfile, ProfilesDir: filepath.Join(t.dataRoot, "translation-styles"), OptimizeTimeline: prefs.OptimizeTimeline, MaxRequests: int(prefs.MaxRequests), CacheDir: filepath.Join(t.dataRoot, "cache", "translation"), CacheScope: job.CacheScope, Observe: job.Observe}
	config.Concurrency, config.BatchSize = prefs.TranslationConcurrency, prefs.TranslationBatchSize
	config.Punctuation = prefs.TextPunctuation()
	config.AutoSpacing = prefs.AutoSpacing
	if info := prefs.ModelInfo(); info != nil {
		config.MaxOutputTokens = info.MaxOutputTokens
	}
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
	result, err := translator.Translate(ctx, config, doc)
	if err != nil {
		return fileTranslated{}, err
	}
	checks, err := checker.Check(ctx, doc, result.Document, prefs.TargetLanguage, !result.Report.Rebuilt)
	if err != nil {
		return fileTranslated{}, err
	}
	if len(checks.Errors) > 0 {
		return fileTranslated{}, errors.New(locales.TranslationQueueCheckFailed(strings.Join(checks.Errors, "; ")))
	}
	out, err := subtitle.SelectOutput(result.Document, subtitle.OutputOptions{Mode: "translation"})
	if err != nil {
		return fileTranslated{}, err
	}
	data, err := t.worker.Write(ctx, out)
	if err != nil {
		return fileTranslated{}, err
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
