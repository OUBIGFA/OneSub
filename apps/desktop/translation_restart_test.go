package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Completed and interrupted runs need an explicit fresh-start action in the
// same command slot, with the initial label restored when the result is undone.
func TestTranslationRestartAction(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			a, _, candidate := translationApp(t)
			a.workflowTab = 1
			tt := settled(t, a.workflowPanel, 360, 800)
			if !tt.HasText(locales.WorkflowStartTranslate()) {
				t.Fatal("initial translation action is missing")
			}
			before, _ := tt.Find(locales.WorkflowStartTranslate())
			a.applyTranslation(candidate, "", nil)
			publishTestEdit(tt)
			tt.Frame()
			label := "重新翻译字幕"
			if language == "en" {
				label = "Retranslate subtitles"
			}
			if !tt.HasText(label) || tt.HasText(locales.WorkflowStartTranslate()) {
				t.Fatal("completed translation has no explicit fresh-start action", tt.Texts())
			}
			if after, _ := tt.Find(label); before != after {
				t.Fatal("retranslation changed the command position or size", before, after)
			}
			a.undo(false)
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(locales.WorkflowStartTranslate()) {
				t.Fatal("undoing the translation did not restore the initial action")
			}
			a.translationLive = newTranslationLive()
			a.translationLive.texts[0] = "partial translation"
			a.translationLive.stopped = "interrupted"
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText(label) {
				t.Fatal("interrupted translation has no fresh-start action")
			}
		})
	}
}

// Every explicit whole-file run requests new answers, including when the model
// stays the same. An interrupted task must not leak its accepted text or config.
func TestFreshTranslationUsesCurrentModelAndSource(t *testing.T) {
	a, _, _ := translationApp(t)
	requests := 0
	model := "first-model"
	answer := "第一轮译文"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Model != model || len(body.Messages) != 2 {
			t.Errorf("unexpected model or conversation: %+v", body)
		}
		var payload struct {
			Units []struct{ ID, Text string }
		}
		if err := json.Unmarshal([]byte(body.Messages[len(body.Messages)-1].Content), &payload); err != nil || len(payload.Units) != 1 || payload.Units[0].Text != "Hello" {
			t.Errorf("request did not start from source: %+v, %v", payload, err)
		}
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", fmt.Sprintf(`{"1":%q}`, answer))
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	otherRequests := 0
	otherProvider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherRequests++
		server.Config.Handler.ServeHTTP(w, r)
	}))
	defer otherProvider.Close()
	a.settings.ProviderURL, a.settings.ProviderModel = server.URL+"/v1", model
	a.settings.OptimizeTimeline = false
	previousScope := ""
	for run := 0; run < 3; run++ {
		if run == 1 {
			answer = "同模型新译文"
		} else if run == 2 {
			model, answer = "second-model", "新模型译文"
			a.settings.ProviderURL, a.settings.ProviderModel = otherProvider.URL+"/v1", model
		}
		config := a.translationConfig()
		if config.CacheScope == "" || config.CacheScope == previousScope || config.Resume != nil || config.OnlyMissing {
			t.Fatal("fresh translation reused previous task state")
		}
		previousScope = config.CacheScope
		result, err := translator.Translate(context.Background(), config, a.snapshot.Document)
		if err != nil || result.Document.Cues[0].Text != answer || result.Report.Resumed != 0 || requests != run+1 {
			t.Fatalf("run %d reused old results: %v, %+v, requests=%d", run, err, result, requests)
		}
		a.applyTranslation(&translationCandidate{ProjectID: a.snapshot.Manifest.ID, Revision: a.snapshot.Revision, Result: result}, "", nil)
		if a.snapshot.Document.Cues[0].Text != answer {
			t.Fatal("new translation was not applied", a.errorText)
		}
		a.translationTask = &translationTask{ProjectPath: a.snapshot.Path, Config: config}
		a.translationLive = newTranslationLive()
		a.translationLive.resume = result.Resume
		if err := writeTranslationRecord(a.snapshot.Path, translationRecord{Task: a.translationTask}, true); err != nil {
			t.Fatal(err)
		}
	}
	if otherRequests != 1 {
		t.Fatal("fresh translation did not use the newly selected provider", otherRequests)
	}
}
