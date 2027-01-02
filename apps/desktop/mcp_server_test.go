package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/egoist/mygo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newMCPServer(resources, dataRoot, ffmpeg string) (*mcp.Server, error) {
	s, err := newHeadless(resources, dataRoot, ffmpeg)
	if err != nil {
		return nil, err
	}
	return s.server(), nil
}

// The official MCP client exercises the real recognition pipeline. Manual
// FP32 works without the detector; auto reads the saved language mapping and
// uses FP32 instead of the deliberately unavailable manual model. Only the
// requested subtitle reaches each output directory.
func TestMCPRecognitionUsesManualAndRoutedFP32(t *testing.T) {
	modelsRoot := os.Getenv("ONESUB_SHERPA_TEST_MODELS")
	if modelsRoot == "" {
		t.Skip("set ONESUB_SHERPA_TEST_MODELS and run build/test.ps1")
	}
	data := t.TempDir()
	server, err := newMCPServer(t.TempDir(), data, os.Getenv("ONESUB_FFMPEG"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "recognition-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	const fp32 = "sherpa-parakeet-tdt-0.6b-v3-fp32"
	for _, mode := range []string{recognitionManual, recognitionRouted} {
		t.Run(mode, func(t *testing.T) {
			prefs := settings.Default()
			prefs.RecognitionMode, prefs.AsrModel, prefs.Language = mode, fp32, "en"
			prefs.ModelPaths[fp32] = filepath.Join(modelsRoot, fp32)
			prefs.LanguageModels["en"] = fp32
			args := map[string]any{"media_path": filepath.Join(modelsRoot, "test_wavs", "en.wav"), "output_dir": t.TempDir()}
			if mode == recognitionRouted {
				prefs.AsrModel = models.FallbackModel
				prefs.ModelPaths[models.LanguageDetector] = filepath.Join(modelsRoot, models.LanguageDetector)
				args["language"] = languageAuto
			}
			if err := settings.Save(filepath.Join(data, "settings.json"), prefs); err != nil {
				t.Fatal(err)
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "transcribe_media", Arguments: args})
			if err != nil || result.IsError {
				t.Fatal("MCP recognition failed", mode, result, err)
			}
			raw, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			var out subtitleOut
			if err := json.Unmarshal(raw, &out); err != nil || out.Cues == 0 || filepath.Dir(out.SubtitlePath) != args["output_dir"] {
				t.Fatal("MCP returned no recognition artifact", string(raw), err)
			}
			text, err := os.ReadFile(out.SubtitlePath)
			if err != nil || !strings.Contains(string(text), "Ask not what your country can do for you") {
				t.Fatal("FP32 speech did not reach the subtitle", string(text), err)
			}
			files, err := os.ReadDir(filepath.Dir(out.SubtitlePath))
			if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".srt" {
				t.Fatal("MCP recognition wrote unrelated output files", files, err)
			}
		})
	}
}

// Translation uses the same streamed engine and real subtitle/checker
// workers as the desktop. A second MCP call reuses accepted results but
// still publishes a new file rather than overwriting either input or output.
func TestMCPTranslationSavesAndResumes(t *testing.T) {
	var requests atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream || len(body.Messages) != 2 {
			t.Error("invalid translation request", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if r.URL.Path != "/v1/chat/completions" || !strings.Contains(body.Messages[0].Content, "# Operation: translate\n") {
			t.Error("unexpected operation", r.URL.Path)
		}
		var payload struct{ Units []struct{ ID, Text string } }
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &payload); err != nil || len(payload.Units) != 1 || payload.Units[0].Text != "Hello, world" {
			t.Error("source did not reach the provider", err)
			http.Error(w, "bad units", http.StatusBadRequest)
			return
		}
		answer, _ := json.Marshal(map[string]string{payload.Units[0].ID: "你好。世界。"})
		chunk, _ := json.Marshal(string(answer))
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", chunk)
	}))
	defer provider.Close()
	data := t.TempDir()
	prefs := settings.Default()
	// The MCP surface freezes the same local output options as the desktop;
	// internal periods convert and the trailing period strips after the reply.
	prefs.ReplacePeriods = true
	prefs.ProviderURL, prefs.ProviderModel, prefs.OptimizeTimeline = provider.URL+"/v1", "protocol-test", false
	if err := settings.Save(filepath.Join(data, "settings.json"), prefs); err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(data, "lesson.srt")
	const source = "1\n00:00:00,100 --> 00:00:02,900\nHello, world\n"
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	server, err := newMCPServer(t.TempDir(), data, os.Getenv("ONESUB_FFMPEG"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, name := range []string{"lesson-zh.srt", "lesson-zh-OneSub.srt"} {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "translate_subtitles", Arguments: map[string]any{"subtitle_path": input}})
		if err != nil || res.IsError {
			t.Fatal(res, err)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var out subtitleOut
		if err := json.Unmarshal(raw, &out); err != nil || out.Cues != 1 || out.SubtitlePath != filepath.Join(data, name) || len(out.Warnings) != 0 {
			t.Fatal(string(raw), err)
		}
		want := strings.Replace(source, "Hello, world", "你好，世界", 1)
		if bytes, err := os.ReadFile(out.SubtitlePath); err != nil || strings.TrimSpace(string(bytes)) != strings.TrimSpace(want) {
			t.Fatal("local punctuation choices did not reach the published MCP subtitle", err, string(bytes))
		}
	}
	if requests.Load() != 1 {
		t.Fatal("accepted translation requested again", requests.Load())
	}
	if bytes, err := os.ReadFile(input); err != nil || string(bytes) != source {
		t.Fatal("source changed", err)
	}
}

// An MCP client, the official SDK's, sees OneSub's tools with their
// schemas and calls them; a bad call is a tool error, not a crash.
func TestMCPServerTools(t *testing.T) {
	previous := mygo.App.Version()
	mygo.App.SetVersion("7.8.9")
	t.Cleanup(func() { mygo.App.SetVersion(previous) })
	data := t.TempDir()
	server, err := newMCPServer(t.TempDir(), data, os.Getenv("ONESUB_FFMPEG"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	serverSide, clientSide := mcp.NewInMemoryTransports()
	if _, err = server.Connect(ctx, serverSide, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	info := session.InitializeResult().ServerInfo
	if info.Name != "onesub" || info.Version != "7.8.9+"+BuildNumber {
		t.Fatalf("unexpected MCP server identity: %+v", info)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.InputSchema == nil || tool.OutputSchema == nil || tool.Annotations == nil {
			t.Fatal("tool without schemas or annotations", tool.Name)
		}
	}
	if got := strings.Join(names, " "); got != "analyze_media annotate_speakers check_subtitles compose_video convert_subtitles edit_subtitles edit_timeline export_timeline_exchange get_capabilities inspect_media list_languages measure_loudness peek_frame peek_media_grid project_workflow read_subtitles read_timeline run_workflow separate_audio sync_audio_clips timeline_checkpoint transcribe_media translate_subtitles" {
		t.Fatal(got)
	}
	for _, test := range []struct {
		inputs []string
		fail   bool
	}{
		{[]string{"voice"}, false}, {[]string{"missing"}, true}, {[]string{"mix"}, true},
	} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "run_workflow", Arguments: map[string]any{
			"nodes": []any{map[string]any{"id": "voice", "kind": "speak", "text": "Hello"},
				map[string]any{"id": "mix", "kind": "mix", "inputs": test.inputs}},
			"targets": []string{"mix"}, "output_dir": t.TempDir(),
		}})
		if err != nil || result.IsError != test.fail {
			t.Fatal(result, err)
		}
		if !test.fail {
			data, _ := json.Marshal(result.StructuredContent)
			if !strings.Contains(string(data), `"order":["voice","mix"]`) {
				t.Fatal(string(data))
			}
		}
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_languages"})
	if err != nil || res.IsError {
		t.Fatal(res, err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(raw), `"id":"ja"`) {
		t.Fatal(string(raw))
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "transcribe_media", Arguments: map[string]any{"media_path": "relative.mp4"}})
	if err != nil || !res.IsError {
		t.Fatal("a relative path was accepted", res, err)
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "translate_subtitles", Arguments: map[string]any{"subtitle_path": filepath.Join(data, "a.srt")}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "translation service") {
		t.Fatal("translation without a service was not refused", res, err)
	}
	if !strings.Contains(mcpConfig(), `"args": [`) || !strings.Contains(mcpConfig(), `"mcp"`) {
		t.Fatal(mcpConfig())
	}
}
