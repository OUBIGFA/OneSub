package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// sampleSpeech writes a tone long enough to serve as a reference recording.
func sampleSpeech(t *testing.T, ff string, seconds float64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "speaker.flac")
	if err := jobs.CommandContext(t.Context(), ff, "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=220:duration=%g", seconds), path).Run(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClonedVoiceLibraryKeepsAVerifiedClip(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	tools := toolset{dataRoot: t.TempDir(), ffmpeg: ff}
	source := sampleSpeech(t, ff, 30)
	v, err := tools.addClonedVoice(t.Context(), source, 2*time.Second, 0, "Narrator", " Hello there ")
	if err != nil {
		t.Fatal(err)
	}
	got, path, err := tools.clonedVoice(v.ID)
	if err != nil || got.Name != "Narrator" || got.Text != "Hello there" {
		t.Fatal(got, err)
	}
	info, err := media.Probe(t.Context(), strings.Replace(ff, "ffmpeg", "ffprobe", 1), path)
	if err != nil || info.DurationMs() != maxReference.Milliseconds() {
		t.Fatal("the reference was not cut to the kept length", info.DurationMs(), err)
	}
	if library := tools.voiceLibrary(); len(library) != 1 || voiceNames(library)[clonePrefix+v.ID] != "Narrator" {
		t.Fatal(library)
	}
	if err = os.WriteFile(path, []byte("RIFF changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = tools.clonedVoice(v.ID); err == nil {
		t.Fatal("a changed recording was used as the saved voice")
	}
	if _, err = tools.addClonedVoice(t.Context(), source, 0, 200*time.Millisecond, "Short", ""); err == nil {
		t.Fatal("a clip without enough speech was kept")
	}
}

func TestClonedVoiceNeedsACloningModel(t *testing.T) {
	for _, model := range []string{"", "windows", mossModel, qwenLarge} {
		n := flowNode{Kind: "dub", Model: model, Roles: map[string]string{"A": clonePrefix + "abc"}}
		if err := n.validateSpeechModel(); err == nil {
			t.Fatal("a cloned voice was sent to a model without cloning", model)
		}
	}
	for _, model := range []string{dotsModel, "audiocpp:higgs", "comfy:clone"} {
		n := flowNode{Kind: "dub", Model: model, Voice: clonePrefix + "abc"}
		if err := n.validateSpeechModel(); err != nil {
			t.Fatal(model, err)
		}
	}
}

func TestClonedVoiceReachesComfyTemplate(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	dir := t.TempDir()
	s := mcpServer{tools: toolset{dataRoot: dir, ffmpeg: ff}}
	v, err := s.tools.addClonedVoice(t.Context(), sampleSpeech(t, ff, 5), 0, 0, "Host", "Original words")
	if err != nil {
		t.Fatal(err)
	}
	sample, err := jobs.CommandContext(t.Context(), ff, "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.5", "-c:a", "flac", "-f", "flac", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var uploads, prompts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/object_info":
			fmt.Fprint(w, `{"LoadAudio":{},"CloneSpeech":{},"SaveAudio":{}}`)
		case "/upload/image":
			file, _, err := r.FormFile("image")
			if err != nil || r.FormValue("type") != "input" {
				t.Error("bad upload", err)
			} else {
				file.Close()
			}
			uploads.Add(1)
			fmt.Fprint(w, `{"name":"onesub-ref.wav","subfolder":"","type":"input"}`)
		case "/prompt":
			var body struct {
				Prompt map[string]struct {
					Inputs map[string]any `json:"inputs"`
				} `json:"prompt"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if body.Prompt["ref"].Inputs["audio"] != "onesub-ref.wav" || body.Prompt["tts"].Inputs["prompt_text"] != "Original words" || body.Prompt["tts"].Inputs["text"] != "Translated line" {
				t.Errorf("reference inputs were not filled: %#v", body.Prompt)
			}
			prompts.Add(1)
			fmt.Fprint(w, `{"prompt_id":"clone"}`)
		case "/history/clone":
			fmt.Fprint(w, `{"clone":{"status":{"completed":true,"status_str":"success"},"outputs":{"save":{"audio":[{"filename":"voice.flac","type":"output"}]}}}}`)
		case "/view":
			w.Write(sample)
		default:
			t.Errorf("unexpected call %s", r.URL)
		}
	}))
	defer server.Close()
	t.Setenv("ONESUB_COMFY_URL", server.URL)
	templates := filepath.Join(dir, "models", "comfy-tts")
	if err = os.MkdirAll(templates, 0700); err != nil {
		t.Fatal(err)
	}
	template := `{"ref":{"class_type":"LoadAudio","inputs":{"audio":"{{reference_audio}}"}},"tts":{"class_type":"CloneSpeech","inputs":{"text":"{{text}}","prompt_audio":["ref",0],"prompt_text":"{{reference_text}}"}},"save":{"class_type":"SaveAudio","inputs":{"audio":["tts",0]}}}`
	if err = os.WriteFile(filepath.Join(templates, "clone.json"), []byte(template), 0600); err != nil {
		t.Fatal(err)
	}
	if !localSpeechModels(dir).cloning["clone"] {
		t.Fatal("the template's reference input was not detected")
	}
	n := flowNode{Kind: "dub", Model: "comfy:clone", Voice: clonePrefix + v.ID}
	lines := []subtitle.Cue{{Position: 1, Text: "Translated line", EndMs: 1000}}
	for range 2 {
		if _, ms, err := s.speechTrack(t.Context(), n, lines, t.TempDir()); err != nil || ms != 1000 {
			t.Fatal(ms, err)
		}
	}
	if uploads.Load() != 1 || prompts.Load() != 1 {
		t.Fatal("a cached cloned take was synthesized again", uploads.Load(), prompts.Load())
	}
	if err = os.WriteFile(filepath.Join(templates, "clone.json"), []byte(strings.Replace(template, `"{{reference_audio}}"`, `"fixed.wav"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.speechTrack(t.Context(), n, []subtitle.Cue{{Position: 1, Text: "Another line", EndMs: 1000}}, t.TempDir()); err == nil {
		t.Fatal("a template without a reference input ignored the cloned voice")
	}
}

// TestDotsVoiceClone runs the real audio.cpp runtime and dots.tts weights
// from an installed data folder. It writes its voices to a temporary folder.
func TestDotsVoiceClone(t *testing.T) {
	installed, ff := os.Getenv("ONESUB_TEST_AUDIOCPP_DATA"), os.Getenv("ONESUB_FFMPEG")
	if installed == "" || ff == "" {
		t.Skip("requires installed dots.tts files and media tools")
	}
	dir := t.TempDir()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "models"), filepath.Join(installed, "models")).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	defer os.Remove(filepath.Join(dir, "models"))
	s := mcpServer{tools: toolset{dataRoot: dir, ffmpeg: ff}}
	reference := os.Getenv("ONESUB_TEST_REFERENCE")
	if reference == "" {
		t.Skip("requires ONESUB_TEST_REFERENCE, a recording of speech")
	}
	v, err := s.tools.addClonedVoice(t.Context(), reference, 0, 0, "Reference", os.Getenv("ONESUB_TEST_REFERENCE_TEXT"))
	if err != nil {
		t.Fatal(err)
	}
	n := flowNode{Kind: "dub", Model: dotsModel, Voice: clonePrefix + v.ID}
	lines := []subtitle.Cue{{Position: 1, Text: "Hello, this is a cloned voice.", EndMs: 4000}, {Position: 2, StartMs: 4000, EndMs: 8000, Text: "你好，这是克隆的声音。"}}
	scratch := t.TempDir()
	if _, ms, err := s.speechTrack(t.Context(), n, lines, scratch); err != nil || ms != 8000 {
		t.Fatal(ms, err)
	}
	raw, err := os.ReadFile(filepath.Join(scratch, "track.pcm"))
	if err != nil {
		t.Fatal(err)
	}
	var peak float32
	for _, v := range voiceSamples(raw[:len(raw)/2]) {
		peak = max(peak, v, -v)
	}
	if peak < 0.05 {
		t.Fatal("silent cloned speech", peak)
	}
}
