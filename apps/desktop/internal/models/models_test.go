package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCatalogHasOneAsrAndSherpaChoices(t *testing.T) {
	c := Catalog()
	if len(c) != 21 {
		t.Fatal(len(c))
	}
	ids := map[string]bool{}
	for _, m := range c {
		if len(m.Files) == 0 || m.Size() == 0 || ids[m.ID] {
			t.Fatal(m)
		}
		ids[m.ID] = true
		if (m.Kind == "asr" && !m.OneAsr()) != (len(m.Languages) > 0) || (m.Sherpa() && m.Kind != "asr" && m.Kind != "lid") {
			t.Fatal(m)
		}
		for _, f := range m.Files {
			pinned := strings.Contains(f.URL, "/resolve/") || m.Kind == "diarization" && strings.HasPrefix(f.URL, "https://github.com/k2-fsa/sherpa-onnx/releases/download/")
			if len(f.SHA256) != 64 || !pinned || strings.Contains(f.URL, "/master/") {
				t.Fatal(f)
			}
		}
	}
}

// Ultra includes local_head files; the downloader must create their parent
// directories and reuse a completed, verified download without another request.
func TestDownloadNestedModelAssets(t *testing.T) {
	data := []byte("nested-model")
	digest := sha256.Sum256(data)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Write(data)
	}))
	defer server.Close()
	m := Model{Files: []File{{Name: "local_head/model.safetensors", Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:]), URL: server.URL}}}
	dir := t.TempDir()
	for range 2 {
		if err := Download(context.Background(), server.Client(), m, dir, func(Progress) {}); err != nil {
			t.Fatal(err)
		}
		if !m.FilesPresent(dir) {
			t.Fatal("nested model missing")
		}
		if err := Verify(context.Background(), m, dir); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 1 {
		t.Fatalf("downloaded verified assets %d times", requests)
	}
}
func TestModelPartsExcludeExternalWeights(t *testing.T) {
	for _, id := range []string{"sherpa-parakeet-tdt-0.6b-v3-int8", "sherpa-parakeet-tdt-0.6b-v3-fp32"} {
		m, err := ByID(id)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"encoder", "decoder", "joiner"} {
			if name := m.Part(part); !strings.HasSuffix(name, ".onnx") {
				t.Fatal(id, part, name)
			}
		}
		if m.Part("tokens") != "tokens.txt" || m.Part("missing") != "" {
			t.Fatal(id, "incorrect catalog part")
		}
	}
	// External weights may precede the executable graph in the catalog.
	m := Model{Files: []File{{Name: "encoder.weights"}, {Name: "encoder.onnx.data"}, {Name: "encoder.onnx"}}}
	if m.Part("encoder") != "encoder.onnx" {
		t.Fatal("external data was used as a graph", m.Part("encoder"))
	}
}

func TestRoutesCoverEveryGroup(t *testing.T) {
	for _, group := range RouteGroups {
		model, err := ByID(DefaultRoute(group))
		if err != nil || !model.GroupSupported(group) {
			t.Fatal(group, model, err)
		}
	}
	if NormalizeLanguageCode("TL") != "fil" || NormalizeLanguageCode(" AR ") != "ar" {
		t.Fatal("language normalization")
	}
	if RouteGroup("nl") != "eu" || RouteGroup("yue") != "yue" || RouteGroup("ja") != "ja-ko" || RouteGroup("ko") != "ja-ko" || RouteGroup("ar") != "other" || RouteGroup("th") != "other" || RouteGroup("auto") != "" {
		t.Fatal("language groups")
	}
	qwen, err := ByID("Qwen3-ASR-0.6B-hf")
	if err != nil || !qwen.Supports("ar") || !qwen.Supports("tl") || !qwen.GroupSupported("ja-ko") || !qwen.GroupSupported("other") {
		t.Fatal("qwen language coverage", qwen, err)
	}
	parakeet, err := ByID("sherpa-parakeet-tdt-0.6b-v3-int8")
	if err != nil || parakeet.GroupSupported("ja-ko") || parakeet.GroupSupported("other") {
		t.Fatal("parakeet group support", parakeet, err)
	}
	ultra, err := ByID("Qwen3-ForcedAligner-Ultra")
	if err != nil || ultra.Supports("ar") || !ultra.Supports("zh") {
		t.Fatal("ultra aligner language coverage", ultra, err)
	}
	ctc, err := ByID("omniASR-CTC-300M-v2-hf")
	if err != nil || !ctc.Supports("ar") || !ctc.Supports("th") || ctc.Supports("auto") {
		t.Fatal("ctc aligner language coverage", ctc, err)
	}
	if lid, err := ByID(LanguageDetector); err != nil || lid.Kind != "lid" {
		t.Fatal(lid, err)
	}
}

// FP32's encoder graph loads a separate weights file. Verify that complete
// asset set with the same production verifier used by downloads and imports.
func TestVerifyParakeetFP32RealAssets(t *testing.T) {
	root := os.Getenv("ONESUB_SHERPA_TEST_MODELS")
	if root == "" {
		t.Skip("set ONESUB_SHERPA_TEST_MODELS to verified model folders")
	}
	model, err := ByID("sherpa-parakeet-tdt-0.6b-v3-fp32")
	if err != nil {
		t.Fatal(err)
	}
	if err = Verify(context.Background(), model, filepath.Join(root, model.ID)); err != nil {
		t.Fatal("FP32 model files failed catalog verification", err)
	}
}

func TestFilesPresentRequiresCompleteCatalogAssets(t *testing.T) {
	model := Model{Files: []File{{Name: "encoder.onnx", Size: 4}, {Name: "encoder.weights", Size: 6}}}
	dir := t.TempDir()
	if model.FilesPresent(dir) || (Model{}).FilesPresent(dir) {
		t.Fatal("empty directory or catalog was listed as downloaded")
	}
	os.WriteFile(filepath.Join(dir, "encoder.onnx"), []byte("onnx"), 0600)
	os.WriteFile(filepath.Join(dir, "encoder.weights.partial"), []byte("weight"), 0600)
	if model.FilesPresent(dir) {
		t.Fatal("partial external weights were accepted")
	}
	os.WriteFile(filepath.Join(dir, "encoder.weights"), []byte("short"), 0600)
	if model.FilesPresent(dir) {
		t.Fatal("wrong-size weights were accepted")
	}
	os.WriteFile(filepath.Join(dir, "encoder.weights"), []byte("weight"), 0600)
	if !model.FilesPresent(dir) {
		t.Fatal("complete local assets were excluded")
	}
	os.Remove(filepath.Join(dir, "encoder.weights"))
	os.Mkdir(filepath.Join(dir, "encoder.weights"), 0700)
	if model.FilesPresent(dir) {
		t.Fatal("directory masquerading as a model file was accepted")
	}
}

func TestDownloadResumeAndHashValidation(t *testing.T) {
	data := []byte("real fixture bytes")
	hash := sha256.Sum256(data)
	requested := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.Header.Get("Range")
		http.ServeContent(w, r, "weights", time.Time{}, strings.NewReader(string(data)))
	}))
	defer server.Close()
	m := Model{ID: "test", Files: []File{{Name: "weights", Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), URL: server.URL}}}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "weights.partial"), data[:4], 0600)
	if err := Download(context.Background(), server.Client(), m, dir, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if requested != "bytes=4-" {
		t.Fatal(requested)
	}
	if err := Verify(context.Background(), m, dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "weights"), []byte(strings.Repeat("x", len(data))), 0600)
	if err := Verify(context.Background(), m, dir); err == nil {
		t.Fatal("same-size corruption accepted")
	}
}

// A corrupt completed partial used to fail every later retry without making
// another request. Keep reporting corruption, but let the next download repair
// this invocation's cache while preserving an existing final model file.
func TestDownloadCanRetryCorruptPartial(t *testing.T) {
	data := "verified model bytes"
	hash := sha256.Sum256([]byte(data))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "weights", time.Time{}, strings.NewReader(data))
	}))
	defer server.Close()
	m := Model{ID: "test", Files: []File{{Name: "weights", Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), URL: server.URL}}}
	for _, partial := range []string{strings.Repeat("x", len(data)), "bad", data + "extra"} {
		t.Run(fmt.Sprint(len(partial)), func(t *testing.T) {
			dir := t.TempDir()
			final := filepath.Join(dir, "weights")
			if err := os.WriteFile(final, []byte("previous model"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(final+".partial", []byte(partial), 0600); err != nil {
				t.Fatal(err)
			}
			if err := Download(context.Background(), server.Client(), m, dir, func(Progress) {}); err == nil {
				t.Fatal("corruption was not reported")
			}
			if got, err := os.ReadFile(final); err != nil || string(got) != "previous model" {
				t.Fatal("failed download changed the final file", err)
			}
			if err := Download(context.Background(), server.Client(), m, dir, func(Progress) {}); err != nil {
				t.Fatal("retry is stuck on the corrupt partial", err)
			}
			if err := Verify(context.Background(), m, dir); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDownloadReportsFileProgressStagesAndResumedOffset(t *testing.T) {
	first := []byte("first-part-bytes")
	second := []byte("second-part")
	h1 := sha256.Sum256(first)
	h2 := sha256.Sum256(second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			http.ServeContent(w, r, "a.bin", time.Time{}, strings.NewReader(string(first)))
		case "/b":
			http.ServeContent(w, r, "b.bin", time.Time{}, strings.NewReader(string(second)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	m := Model{
		ID: "progress-test",
		Files: []File{
			{Name: "a.bin", Size: int64(len(first)), SHA256: hex.EncodeToString(h1[:]), URL: server.URL + "/a"},
			{Name: "b.bin", Size: int64(len(second)), SHA256: hex.EncodeToString(h2[:]), URL: server.URL + "/b"},
		},
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.bin.partial"), first[:5], 0600); err != nil {
		t.Fatal(err)
	}
	var events []Progress
	if err := Download(context.Background(), server.Client(), m, dir, func(p Progress) {
		events = append(events, p)
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) < 4 {
		t.Fatalf("expected detailed progress events, got %d: %+v", len(events), events)
	}
	if events[0].Stage != StageDownload || events[0].File != "a.bin" || events[0].FileDone != 5 || events[0].FileTotal != int64(len(first)) || events[0].Done != 5 || events[0].Total != m.Size() {
		t.Fatalf("unexpected initial resumed progress: %+v", events[0])
	}
	var sawVerifyA, sawDownloadB, sawDone bool
	for _, ev := range events {
		if ev.Stage == StageVerify && ev.File == "a.bin" && ev.FileDone == int64(len(first)) {
			sawVerifyA = true
		}
		if ev.Stage == StageDownload && ev.File == "b.bin" && ev.FileTotal == int64(len(second)) {
			sawDownloadB = true
		}
		if ev.Stage == StageDone && ev.Done == m.Size() && ev.Total == m.Size() {
			sawDone = true
		}
	}
	if !sawVerifyA || !sawDownloadB || !sawDone {
		t.Fatalf("missing expected progress stages: verifyA=%t downloadB=%t done=%t events=%+v", sawVerifyA, sawDownloadB, sawDone, events)
	}
}
