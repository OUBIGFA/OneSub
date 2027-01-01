package main

import (
	"errors"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func TestResolveRouteArabicAndAutoAlignerSwitching(t *testing.T) {
	downloaded := func(ids ...string) func(models.Model) bool {
		set := map[string]bool{}
		for _, id := range ids {
			set[id] = true
		}
		return func(m models.Model) bool { return set[m.ID] }
	}

	// Default Ultra aligner does not support Arabic; smart routing auto-switches
	// to downloaded CTC aligner and routes Arabic to the "other" language model.
	prefs := settings.Default()
	out, route, err := resolveRoute(prefs, "ar", true, downloaded("Qwen3-ASR-0.6B-hf", "omniASR-CTC-300M-v2-hf", "Qwen3-ForcedAligner-Ultra"))
	if err != nil {
		t.Fatal(err)
	}
	if out.AsrModel != "Qwen3-ASR-0.6B-hf" || out.Aligner != "omniASR-CTC-300M-v2-hf" || out.Language != "ar" || !route.AlignerSwitched || route.Fallback {
		t.Fatalf("unexpected Arabic route: out=%+v route=%+v", out, route)
	}

	// Configured "other" route model is respected.
	prefs.LanguageModels = map[string]string{"other": "Qwen3-ASR-1.7B-hf"}
	out, route, err = resolveRoute(prefs, "ar", true, downloaded("Qwen3-ASR-0.6B-hf", "Qwen3-ASR-1.7B-hf", "omniASR-CTC-300M-v2-hf"))
	if err != nil {
		t.Fatal(err)
	}
	if out.AsrModel != "Qwen3-ASR-1.7B-hf" || out.Aligner != "omniASR-CTC-300M-v2-hf" || route.Fallback {
		t.Fatalf("configured other route ignored: out=%+v route=%+v", out, route)
	}

	// Configured/default "other" ASR missing, fallback Qwen3-ASR-1.7B-int8 + CTC downloaded.
	out, route, err = resolveRoute(prefs, "ar", true, downloaded("Qwen3-ASR-1.7B-int8", "omniASR-CTC-300M-v2-hf"))
	if err != nil {
		t.Fatal(err)
	}
	if out.AsrModel != "Qwen3-ASR-1.7B-int8" || out.Aligner != "omniASR-CTC-300M-v2-hf" || !route.Fallback || !route.AlignerSwitched {
		t.Fatalf("expected fallback ASR + CTC aligner: out=%+v route=%+v", out, route)
	}

	// ASR downloaded, Ultra selected, CTC not downloaded -> prompts to download CTC.
	_, _, err = resolveRoute(prefs, "ar", true, downloaded("Qwen3-ASR-1.7B-hf", "Qwen3-ForcedAligner-Ultra"))
	var missing *missingRouteModelError
	if !errors.As(err, &missing) || missing.MissingAligner != "omniASR-CTC-300M-v2-hf" || !missing.AlignerUnsupported || missing.PrimaryModelID() != "omniASR-CTC-300M-v2-hf" {
		t.Fatalf("expected missing CTC aligner error, got %v (%+v)", err, missing)
	}

	// Neither ASR nor CTC downloaded -> reports both missing and directs to ASR first.
	_, _, err = resolveRoute(prefs, "ar", true, downloaded("Qwen3-ForcedAligner-Ultra"))
	missing = nil
	if !errors.As(err, &missing) || missing.MissingAsr != "Qwen3-ASR-1.7B-hf" || missing.MissingAligner != "omniASR-CTC-300M-v2-hf" || missing.PrimaryModelID() != "Qwen3-ASR-1.7B-hf" {
		t.Fatalf("expected both ASR and CTC missing error, got %v (%+v)", err, missing)
	}

	// Whisper "tl" normalizes to Qwen "fil" and routes to "other".
	out, _, err = resolveRoute(settings.Default(), "tl", true, downloaded("Qwen3-ASR-0.6B-hf", "omniASR-CTC-300M-v2-hf"))
	if err != nil || out.Language != "fil" || out.AsrModel != "Qwen3-ASR-0.6B-hf" {
		t.Fatalf("unexpected tl->fil route: out=%+v err=%v", out, err)
	}
}

func TestRouteMissingModelDialogOpensModelManager(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a := nativeForTest(t)
			a.routePrompt = &missingRouteModelError{
				Language:           "ar",
				MissingAligner:     "omniASR-CTC-300M-v2-hf",
				AlignerUnsupported: true,
				Message:            locales.ErrRouteAlignerUnsupportedMissing(detectedLanguageName("ar"), "CTC 300M"),
			}
			tt := settled(t, func() {
				applyStudioTheme()
				a.routePromptView()
			}, 900, 640)
			if !tt.HasText(locales.RouteMissingModelTitle()) || !tt.HasText("CTC 300M") {
				t.Fatal("route missing model prompt not visible", tt.Texts())
			}
			if err := tt.Click(locales.ModelGoDownload()); err != nil {
				t.Fatal(err)
			}
			if a.routePrompt != nil || !a.settingsOpen || a.settingsTab != recognitionModelsTab || a.modelSelection != "omniASR-CTC-300M-v2-hf" {
				t.Fatalf("go to download did not open model manager on CTC: prompt=%v open=%t sel=%q", a.routePrompt, a.settingsOpen, a.modelSelection)
			}
		})
	}
}
