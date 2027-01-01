package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

func TestModelDownloadsShowProgressRunConcurrentlyAndSurviveClosingManager(t *testing.T) {
	payloadA := bytes.Repeat([]byte("A"), 64*1024)
	payloadB := bytes.Repeat([]byte("B"), 96*1024)
	hashA := sha256.Sum256(payloadA)
	hashB := sha256.Sum256(payloadB)

	halfA, halfB := make(chan struct{}), make(chan struct{})
	cancelledA := make(chan struct{})
	releaseB := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []byte
		var halfCh, waitCh, cancelCh chan struct{}
		switch r.URL.Path {
		case "/a":
			payload, halfCh, cancelCh = payloadA, halfA, cancelledA
		case "/b":
			payload, halfCh, waitCh = payloadB, halfB, releaseB
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:len(payload)/2])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(halfCh)
		if cancelCh != nil {
			<-r.Context().Done()
			close(cancelCh)
			return
		}
		select {
		case <-waitCh:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(payload[len(payload)/2:])
	}))
	defer server.Close()

	a := nativeForTest(t)
	uiQueue := make(chan func(), 256)
	a.uiDispatch = func(fn func()) { uiQueue <- fn }
	drainUI := func() {
		for {
			select {
			case fn := <-uiQueue:
				fn()
			default:
				return
			}
		}
	}

	modelA := models.Model{
		ID: "Qwen3-ASR-0.6B-hf", Label: "Qwen3-ASR 0.6B", Kind: "asr",
		Files: []models.File{{Name: "model.safetensors", Size: int64(len(payloadA)), SHA256: hex.EncodeToString(hashA[:]), URL: server.URL + "/a"}},
	}
	modelB := models.Model{
		ID: "Qwen3-ASR-1.7B-hf", Label: "Qwen3-ASR 1.7B", Kind: "asr",
		Files: []models.File{{Name: "model.safetensors", Size: int64(len(payloadB)), SHA256: hex.EncodeToString(hashB[:]), URL: server.URL + "/b"}},
	}

	a.openRecognitionModels(modelA.ID)
	a.downloadModel(modelA)
	a.downloadModel(modelB)

	select {
	case <-halfA:
	case <-time.After(5 * time.Second):
		t.Fatal("model A download did not start")
	}
	select {
	case <-halfB:
	case <-time.After(5 * time.Second):
		t.Fatal("model B download did not run concurrently with model A")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		dlA, dlB := a.modelDownload(modelA.ID), a.modelDownload(modelB.ID)
		if dlA.active() && dlB.active() && dlA.done > 0 && dlB.done > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drainUI()

	if a.busy {
		t.Fatal("model downloads blocked the workbench busy flag")
	}
	if a.activeModelDownloadCount() != 2 {
		t.Fatalf("activeModelDownloadCount = %d, want 2", a.activeModelDownloadCount())
	}

	tt := settled(t, a.view, 1280, 800)
	insideRedesign(t, tt, locales.A11ySettingsContent(), locales.ModelDownloadingCount(2), locales.A11yModelDownloadProgress(), locales.ModelCancelDownload())
	captureRedesign(t, tt, "model-downloading")

	// Closing the model manager and settings must keep both downloads running and show progress in the status bar.
	a.settingsOpen = false
	publishTestEdit(tt)
	tt.Frame()
	if a.activeModelDownloadCount() != 2 {
		t.Fatalf("closing model manager stopped active downloads: %d", a.activeModelDownloadCount())
	}
	visibleRedesign(t, tt, locales.StatusModelDownloads(2), locales.StatusOwnerTask()+locales.A11yModelDownloadProgress())

	// Clicking the status bar download entry reopens the manager on an active download.
	if err := tt.Click(locales.StatusModelDownloads(2)); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen || a.settingsTab != recognitionModelsTab {
		t.Fatal("clicking status bar download progress did not reopen model manager")
	}
	a.settingsOpen = false
	publishTestEdit(tt)
	tt.Frame()

	// Cancel model A while model B continues in the background.
	a.cancelModelDownload(modelA.ID)
	select {
	case <-cancelledA:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling model A did not abort its HTTP request")
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		if dlA := a.modelDownload(modelA.ID); dlA != nil && dlA.phase == modelDownloadCancelled {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drainUI()
	if dlA := a.modelDownload(modelA.ID); dlA == nil || dlA.phase != modelDownloadCancelled {
		t.Fatalf("model A did not enter cancelled state: %+v", dlA)
	}
	if _, err := os.Stat(filepath.Join(a.modelPath(modelA.ID), "model.safetensors.partial")); err != nil {
		t.Fatalf("cancelled download lost resumable partial: %v", err)
	}
	if a.activeModelDownloadCount() != 1 || !a.modelDownloadActive(modelB.ID) {
		t.Fatalf("cancelling model A affected model B: count=%d", a.activeModelDownloadCount())
	}
	tt.Frame()
	visibleRedesign(t, tt, locales.StatusModelDownloadSingle(modelB.Label))

	// Release model B and wait for background completion + verification.
	close(releaseB)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		if a.activeModelDownloadCount() == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drainUI()
	if a.hasActiveModelDownloads() {
		t.Fatal("model B download did not finish")
	}
	if a.modelStates[modelB.ID] != locales.ModelStateVerified() {
		t.Fatalf("model B state = %q, want %q", a.modelStates[modelB.ID], locales.ModelStateVerified())
	}
	if err := models.Verify(context.Background(), modelB, a.modelPath(modelB.ID)); err != nil {
		t.Fatalf("model B verification failed: %v", err)
	}
	if a.errorText != "" {
		t.Fatalf("unexpected error after completion: %q", a.errorText)
	}
}

func TestSettingsNetworkProxyUIAndPersistence(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1440} {
				for _, dark := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%d/dark%t", language, width, dark), func(t *testing.T) {
						a := nativeForTest(t)
						a.settingsOpen, a.settingsTab = true, 0
						tt := settled(t, a.view, width, 840)
						tt.SetPreferences(ui.Preferences{ReduceMotion: true})
						tt.SetDark(dark)
						tt.Frame()

						if a.settings.NetworkProxy.NormalizedMode() != settings.ProxyModeSystem {
							t.Fatalf("default proxy mode = %q, want %q", a.settings.NetworkProxy.Mode, settings.ProxyModeSystem)
						}
						insideRedesign(t, tt, locales.A11ySettingsContent(), locales.SettingsNetwork(), locales.SettingsProxyMode(), locales.SettingsProxyAddress())

						closeBefore, _ := tt.Find(locales.ActionClose())
						ifaceBefore, _ := tt.Find(locales.SettingsInterface())

						if err := tt.Click(locales.SettingsProxyMode()); err != nil {
							t.Fatal(err)
						}
						for _, modeLabel := range []string{locales.SettingsProxyDirect(), locales.SettingsProxySystem(), locales.SettingsProxyHttp(), locales.SettingsProxySocks5()} {
							if !tt.HasText(modeLabel) {
								t.Fatalf("missing proxy option %q in %v", modeLabel, tt.Texts())
							}
						}
						if err := tt.Click(locales.SettingsProxyHttp()); err != nil {
							t.Fatal(err)
						}
						if !tt.HasText(locales.ErrProxyAddressRequired()) {
							t.Fatalf("missing inline validation error for empty HTTP proxy: %v", tt.Texts())
						}
						if closeAfter, _ := tt.Find(locales.ActionClose()); closeAfter != closeBefore {
							t.Fatalf("proxy validation moved close button: %v -> %v", closeBefore, closeAfter)
						}
						if ifaceAfter, _ := tt.Find(locales.SettingsInterface()); ifaceAfter != ifaceBefore {
							t.Fatalf("proxy validation moved interface heading: %v -> %v", ifaceBefore, ifaceAfter)
						}

						if err := tt.Click(locales.SettingsProxyAddress()); err != nil {
							t.Fatal(err)
						}
						tt.Type("127.0.0.1:7890")
						if tt.HasText(locales.ErrProxyAddressRequired()) || tt.HasText(locales.ErrProxyAddressInvalid()) {
							t.Fatalf("valid HTTP proxy still showed validation error: %v", tt.Texts())
						}
						loaded, err := settings.Load(filepath.Join(a.dataRoot, "settings.json"))
						if err != nil || loaded.NetworkProxy.Mode != settings.ProxyModeHTTP || loaded.NetworkProxy.Address != "127.0.0.1:7890" {
							t.Fatalf("HTTP proxy not persisted: %+v, err=%v", loaded.NetworkProxy, err)
						}

						if err := tt.Click(locales.SettingsProxyMode()); err != nil {
							t.Fatal(err)
						}
						if err := tt.Click(locales.SettingsProxyDirect()); err != nil {
							t.Fatal(err)
						}
						loaded, err = settings.Load(filepath.Join(a.dataRoot, "settings.json"))
						if err != nil || loaded.NetworkProxy.Mode != settings.ProxyModeDirect {
							t.Fatalf("Direct proxy not persisted: %+v, err=%v", loaded.NetworkProxy, err)
						}
					})
				}
			}
		})
	}
}
