package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

func TestStudioComfySettings(t *testing.T) {
	t.Setenv("ONESUB_COMFY_URL", "")
	a := nativeForTest(t)
	a.dataRoot = t.TempDir()
	a.settingsOpen = true
	tt := settled(t, a.view, 1360, 640)
	if err := tt.Click(locales.ModelManageTitle()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("ComfyUI"); err != nil {
		t.Fatal(err)
	}
	captureRedesign(t, tt, "comfy")
	if !tt.HasText("安装目录") {
		t.Fatal(tt.Texts())
	}
	insideRedesign(t, tt, locales.A11ySettingsContent(), "保存配置", "检测引擎", "安装目录", "配音工作流目录")
	if err := tt.Click("连接已有服务"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	tt.Frame()
	captureRedesign(t, tt, "comfy-server")
	insideRedesign(t, tt, locales.A11ySettingsContent(), "保存配置", "检测引擎", "本机服务地址")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/object_info" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"SaveAudio":{}}`)
	}))
	defer server.Close()
	a.comfy.draft.URL = server.URL
	if err := tt.Click("保存配置"); err != nil {
		t.Fatal(err)
	}
	engine := comfySpeech{dataRoot: a.dataRoot}
	if err := engine.probe(context.Background()); err != nil || engine.base != server.URL || engine.stop != nil {
		t.Fatal("saved service not used", err)
	}
	a.comfy.draft.URL = "https://example.org"
	if err := tt.Click("保存配置"); err != nil {
		t.Fatal(err)
	}
	if saved, err := readComfy(a.dataRoot); err != nil || saved.URL != server.URL || a.comfy.err == nil {
		t.Fatal("invalid service replaced saved engine", saved, err)
	}
	install := comfyInstallation{Mode: "local", Dir: t.TempDir()}
	storageFixture(t, install.Dir, "ComfyUI/main.py", "")
	storageFixture(t, install.Dir, "python_embeded/python.exe", "")
	install.detect()
	if err := install.save(a.dataRoot); err != nil {
		t.Fatal(err)
	}
}

func TestVoiceTuning(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		inLocale(t, lang, func() {
			a := draftApp(t)
			a.studioPage = 2
			tt := settled(t, a.view, 1360, 640)
			tt.SetDark(lang == "en")
			tt.Frame()
			if a.settings.WaveExpanded || tt.HasText(locales.StudioNoAudioTrack()) {
				t.Fatal("waveform starts expanded")
			}
			if err := tt.Click(locales.StudioExpandWave()); err != nil || !tt.HasText(locales.StudioNoAudioTrack()) {
				t.Fatal("missing waveform placeholder", err)
			}
			captureRedesign(t, tt, "wave-"+lang)
			if err := tt.Click(locales.StudioCollapseWave()); err != nil || a.settings.WaveExpanded {
				t.Fatal("cannot collapse", err)
			}
			n := a.production.node(a.production.voiceNode)
			n.Pitch, n.Rate, n.LevelDB = 2, 3, -4
			if err := tt.Click(locales.StudioLineTuning()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if n.Tuning["1"] != n.voiceDefaults() {
				t.Fatal("line did not start from current settings", n.Tuning)
			}
			captureRedesign(t, tt, "tuning-"+lang)
			frozen := a.production.snapshotGraph()
			n.Rate = 1
			if err := tt.Click(locales.StudioLineTuning()); err != nil || len(n.Tuning) != 0 || n.lineTuning("1").Rate != 1 {
				t.Fatal("line did not revert to defaults", err)
			}
			for _, node := range frozen.Nodes {
				if node.ID == n.ID && node.lineTuning("1").Rate != 3 {
					t.Fatal("editing changed a queued job")
				}
			}
		})
	}
}

func TestStudioSpeechModels(t *testing.T) {
	t.Run("selector", func(t *testing.T) {
		inLocale(t, "en", func() {
			a := storeApp(t, subtitle.Cue{ID: "first", Position: 0, Text: "Hello", EndMs: 3000})
			a.studioPage = 2
			a.mediaPath, a.duration = "interview.mp4", 4
			a.production.peaks = make([]waveform.Peak, 32)
			a.speechModels.preferred = qwenLarge
			tt := settled(t, a.view, 1360, 640)
			line, ok := tt.Find("Preview line")
			wave, _ := tt.Find("Source audio")
			if !ok || line.H < 24 || line.Y+line.H > wave.Y {
				t.Fatal("preview not reachable in compact layout", line)
			}
			if err := tt.Click("Qwen3-TTS 1.7B · ComfyUI"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("Qwen3-TTS 0.6B · ComfyUI"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.production.node("dub").Model != qwenSmall || tt.HasText("Delivery instructions") {
				t.Fatal("model selection not applied", a.production.node("dub").Model)
			}
			a.production.selectNode("dub")
			a.studioPage = 3
			publishTestEdit(tt)
			tt.Frame()
			if !tt.HasText("Qwen3-TTS 0.6B · ComfyUI") {
				t.Fatal("model did not reach node inspector")
			}
		})
	})
	t.Run("import without speech", func(t *testing.T) {
		a := nativeForTest(t)
		a.speechModels.preferred = qwenLarge
		p := &a.production
		p.graph = workflowInput{Nodes: []flowNode{{ID: "source", Kind: "media"}}, Targets: []string{"source"}}
		a.prepareDialogue()
		if n := p.node(p.voiceNode); n == nil || n.Model != qwenLarge || p.graph.Targets[0] != "source" {
			t.Fatal("opening the voice desk changed delivery or ignored the local model", p.graph)
		}
	})
	t.Run("shared queue", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var prompts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/object_info":
				fmt.Fprint(w, `{"Remote":{"api_node":true},"Local":{}}`)
			case "/prompt":
				prompts.Add(1)
				fmt.Fprint(w, `{"prompt_id":"owned"}`)
			case "/history/owned":
				cancel()
			default:
				t.Error("unexpected shared queue operation", r.URL.Path)
			}
		}))
		defer server.Close()
		t.Setenv("ONESUB_COMFY_URL", server.URL)
		var c comfySpeech
		for _, class := range []string{"Remote", "Missing", "Local"} {
			g := fmt.Appendf(nil, `{"tts":{"class_type":%q,"inputs":{"text":"{{text}}"}}}`, class)
			_, err := c.synthesize(ctx, flowNode{Model: "comfy:test"}, speechRequest{Text: "hello"}, g)
			if class == "Local" {
				if !errors.Is(err, context.Canceled) || prompts.Load() != 1 {
					t.Fatal(err, prompts.Load())
				}
			} else if err == nil || prompts.Load() != 0 {
				t.Fatal("submitted unavailable or remote node", class, err)
			}
		}
	})
	dir := t.TempDir()
	ff := os.Getenv("ONESUB_FFMPEG")
	s := mcpServer{tools: toolset{dataRoot: dir, ffmpeg: ff}}
	render := func(model, style string) (string, error) {
		var n flowNode
		if err := json.Unmarshal(fmt.Appendf(nil, `{"kind":"speak","id":"talk","text":"Hello","model":%q,"style":%q}`, model, style), &n); err != nil {
			t.Fatal(err)
		}
		in := workflowInput{Nodes: []flowNode{n}, Targets: []string{"talk"}, OutputDir: dir, Execute: true}
		_, out, err := s.runWorkflow(t.Context(), nil, in)
		return out.Files["talk"], err
	}
	if _, err := render("unknown", ""); err == nil {
		t.Fatal("unknown speech model silently used a system voice")
	}
	if _, err := render("qwen3-tts-0.6b", "gentle"); err == nil {
		t.Fatal("unsupported instructions silently ignored")
	}
	if ff == "" {
		t.Skip("requires media tools")
	}
	sample, err := jobs.CommandContext(t.Context(), ff, "-v", "error", "-f", "lavfi", "-i", "sine=duration=0.75", "-c:a", "flac", "-f", "flac", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var prompts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/object_info":
			fmt.Fprint(w, `{"AILab_Qwen3TTSCustomVoice_Advanced":{},"SaveAudio":{},"OtherSpeech":{}}`)
		case "/prompt":
			var body struct {
				Prompt map[string]struct {
					Class  string         `json:"class_type"`
					Inputs map[string]any `json:"inputs"`
				} `json:"prompt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			n := body.Prompt["speech"]
			if body.Prompt["save"].Class != "SaveAudio" || n.Inputs["text"] != "Hello" || n.Inputs["speaker"] != "Vivian" || n.Inputs["instruct"] == "" {
				t.Errorf("wrong speech graph: %#v", body)
			}
			prompts.Add(1)
			fmt.Fprint(w, `{"prompt_id":"current"}`)
		case "/history/current":
			fmt.Fprint(w, `{"current":{"status":{"completed":true,"status_str":"success"},"outputs":{"save":{"audio":[{"filename":"voice.flac","type":"output"}]}}}}`)
		case "/view":
			if r.URL.Query().Get("filename") != "voice.flac" {
				t.Error("wrong output")
			}
			w.Write(sample)
		default:
			t.Errorf("unexpected call %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("ONESUB_COMFY_URL", server.URL)
	for _, style := range []string{"gentle", "gentle", "serious"} {
		path, err := render("qwen3-tts-1.7b", style)
		if err != nil {
			t.Fatal(err)
		}
		info, err := media.Probe(t.Context(), s.probePath(), path)
		if err != nil || info.DurationMs() != 750 {
			t.Fatal(info, err)
		}
	}
	if prompts.Load() != 2 {
		t.Fatalf("style cache: %d submissions", prompts.Load())
	}
	t.Run("projected mix", func(t *testing.T) {
		n := flowNode{Kind: "dub", Model: qwenLarge, Style: "gentle", LevelDB: 12, Tuning: map[string]voiceTuning{"3": {Pitch: 12, LevelDB: -6}}}
		lines := []subtitle.Cue{{Position: 3, Text: "Hello", EndMs: 1000}}
		for range 3 {
			lines = append(lines, subtitle.Cue{Position: 1, StartMs: 1000, EndMs: 2000, Text: "Hello"})
		}
		scratch := t.TempDir()
		if _, ms, err := s.speechTrack(t.Context(), n, lines, scratch); err != nil || ms != 2000 || prompts.Load() != 2 {
			t.Fatal("gain or pitch resynthesized a cached take", ms, err, prompts.Load())
		}
		raw, err := os.ReadFile(filepath.Join(scratch, "track.pcm"))
		if err != nil || len(raw) != 96000 {
			t.Fatal("bad duration", len(raw), err)
		}
		pcm := voiceSamples(raw)
		peak := func(samples []float32) float64 {
			var v float64
			for _, s := range samples {
				v = max(v, math.Abs(float64(s)))
			}
			return v
		}
		crossings := 0
		for i := 2400; i < 14400; i++ {
			if pcm[i-1] < 0 && pcm[i] >= 0 {
				crossings++
			}
		}
		// A 440 Hz take shifted one octave has 440 cycles in half a second.
		if crossings < 435 || crossings > 445 || peak(pcm[24000:]) < .99 || math.Abs(peak(pcm[:24000])-.042) > .01 {
			t.Fatal("pitch or track-wide peak protection", crossings, peak(pcm[:24000]), peak(pcm[24000:]))
		}
	})
	models := filepath.Join(dir, "models", "comfy-tts")
	if err := os.MkdirAll(models, 0700); err != nil {
		t.Fatal(err)
	}
	template := `{"speech":{"class_type":"OtherSpeech","inputs":{"text":"{{text}}","speaker":"Vivian","instruct":"{{style}}"}},"save":{"class_type":"SaveAudio","inputs":{"audio":["speech",0]}}}`
	if err := os.WriteFile(filepath.Join(models, "local.json"), []byte(template), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := render("comfy:local", "gentle"); err != nil || prompts.Load() != 3 {
		t.Fatal("local template", prompts.Load(), err)
	}
	if err := os.WriteFile(filepath.Join(models, "local.json"), []byte(`{"node":{"class_type":"OtherSpeech","inputs":{"text":"constant"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := render("comfy:local", "gentle"); err == nil || prompts.Load() != 3 {
		t.Fatal("stale template cache or ignored dialogue", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.speechArgs(ctx, flowNode{Kind: "speak", Model: qwenLarge, Style: "gentle", Text: "Hello"}, nil, dir); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestStudioInstalledVoice(t *testing.T) {
	model := os.Getenv("ONESUB_TEST_SPEECH_MODEL")
	if model == "" {
		t.Skip("requires a local model and worker")
	}
	dir := t.TempDir()
	s := mcpServer{tools: toolset{dataRoot: dir, ffmpeg: os.Getenv("ONESUB_FFMPEG")}}
	n := flowNode{ID: "narration", Kind: "speak", Model: model, Text: "清晨，花在阳光下慢慢展开。"}
	if model == qwenLarge {
		n.Style = "自然平静，语气温和"
		n.Language = "zh"
	}
	_, out, err := s.runWorkflow(t.Context(), nil, workflowInput{Execute: true, Nodes: []flowNode{n}, Targets: []string{n.ID}, OutputDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	path := out.Files[n.ID]
	info, err := media.Probe(t.Context(), s.probePath(), path)
	if err != nil || info.DurationMs() < 500 || info.DurationMs() > 10000 || len(info.Streams) != 1 || info.Streams[0].CodecType != "audio" {
		t.Fatal(info, err)
	}
	pcm, err := jobs.CommandContext(t.Context(), s.tools.ffmpeg, "-v", "error", "-i", path, "-f", "s16le", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var peak float32
	for _, v := range voiceSamples(pcm) {
		peak = max(peak, v, -v)
	}
	if peak < 0.01 {
		t.Fatal("silent synthesis", peak)
	}
	t.Log(model, info.DurationMs(), "ms, peak", peak)
}
