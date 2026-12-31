package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSoundboxDubbing(t *testing.T) {
	ff := os.Getenv("ONESUB_FFMPEG")
	if ff == "" {
		t.Skip("requires media tools")
	}
	root := t.TempDir()
	sample := filepath.Join(root, "test.wav")
	if err := jobs.Run(t.Context(), jobs.CommandContext(t.Context(), ff, "-v", "error", "-f", "lavfi", "-i", "anoisesrc=duration=0.25:amplitude=0.05", sample), nil); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			fmt.Fprint(w, `{"status":"ok","version":"0.11.1"}`)
		case "/api/models/voice":
			fmt.Fprint(w, `{"id":"voice","task":"tts","provider":"local","status":"installed"}`)
		case "/api/models/remote":
			fmt.Fprint(w, `{"id":"remote","task":"tts","provider":"endpoint","metered":true,"status":"loaded"}`)
		case "/api/speak":
			requests.Add(1)
			var in struct {
				Model string
				Lines []map[string]string
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Model != "voice" || len(in.Lines) != 1 || in.Lines[0]["voice_id"] != "reader" || in.Lines[0]["text"] != "Listen" {
				t.Error(in, err)
			}
			fmt.Fprint(w, `{"job_id":"job"}`)
		case "/api/jobs/job":
			fmt.Fprint(w, `{"status":"done","result":{"sounds":["take"]}}`)
		case "/files/take.wav":
			http.ServeFile(w, r, sample)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("MIRLI_DESKTOP_PORT", strconv.Itoa(server.Listener.Addr().(*net.TCPAddr).Port))
	s := mcpServer{tools: toolset{dataRoot: root, ffmpeg: ff}}
	n := flowNode{ID: "line", Kind: "dub", Model: "mirli:voice", Voices: map[string]string{"5": "reader"}}
	lines := []subtitle.Cue{{Position: 5, StartMs: 100, EndMs: 900, Text: "Listen"}}
	for _, pitch := range []int{0, 1} {
		n.Pitch = pitch
		args, _, err := s.speechTrack(t.Context(), n, lines, t.TempDir())
		if err != nil || len(args) == 0 {
			t.Fatal(args, err)
		}
	}
	n.Model = "mirli:remote"
	if _, _, err := s.speechTrack(t.Context(), n, lines, t.TempDir()); err == nil || requests.Load() != 1 {
		t.Fatal("expected one local take, no remote synthesis", requests.Load(), err)
	}
}

// Set the opt-in flag only for an isolated Mirli profile.
func TestSoundboxLive(t *testing.T) {
	if os.Getenv("ONESUB_TEST_MIRLI") != "1" || soundbox.Port() == 17494 {
		t.Skip("needs an isolated Mirli server")
	}
	root := t.TempDir()
	ff := os.Getenv("ONESUB_FFMPEG")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := newMCPServer(t.TempDir(), root, ff)
	if err != nil {
		t.Fatal(err)
	}
	b := soundBridge{root: root, client: soundbox.Local()}
	defer b.engine.Close()
	b.register(s, ff)
	names, err := b.refresh(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("tools", len(names), names)
	for _, name := range []string{"mirli.generate", "mirli.speak", "mirli.add_device", "mirli.studio_apply", "mirli.list_audiobooks"} {
		if !slices.Contains(names, name) {
			t.Fatal(name)
		}
	}
	left, right := mcp.NewInMemoryTransports()
	ss, err := s.Connect(ctx, left, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cli := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := cli.Connect(ctx, right, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	registered := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		registered[tool.Name] = tool
	}
	upstream, err := b.session(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	count := 0
	for source, err := range upstream.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		got, err := json.Marshal(registered[source.Name])
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(source)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s schema, annotations or description changed: %v", source.Name, err)
		}
	}
	if count != len(names) {
		t.Fatalf("registered %d of %d tools", len(names), count)
	}
	call := func(name string, args any) *mcp.CallToolResult {
		t.Helper()
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(name, err)
		}
		if result.IsError {
			raw, _ := json.Marshal(result.Content)
			t.Fatal(name, string(raw))
		}
		return result
	}
	call("mirli.list_models", map[string]any{})
	call("soundbox_connect", map[string]any{})
	call("mirli.list_voices", map[string]any{})
	input := filepath.Join(root, "rain.flac")
	if err := jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "anoisesrc=color=pink:duration=2:amplitude=0.1", input), nil); err != nil {
		t.Fatal(err)
	}
	imp := call("soundbox_import", map[string]any{"media_path": input})
	raw, _ := json.Marshal(imp.StructuredContent)
	var imported soundFileOut
	if err := json.Unmarshal(raw, &imported); err != nil || imported.ID == "" {
		t.Fatal(string(raw), err)
	}
	var take soundbox.Sound
	c := b.client
	if err := c.Do(ctx, "POST", "sounds/"+imported.ID+"/edit", soundbox.Body{"op": "reverse"}, &take); err != nil || take.Parent != imported.ID {
		t.Fatal(err, take)
	}
	var story soundbox.Entry
	if err := c.Do(ctx, "POST", "stories", soundbox.Body{"title": "Two tracks", "builder": "music"}, &story); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{take.ID, imported.ID} {
		if err := c.Do(ctx, "POST", "stories/"+story.ID+"/segments", soundbox.Body{"track_index": i, "sound_id": id, "start_s": float64(i) * 0.5}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Do(ctx, "PATCH", "stories/"+story.ID+"/tracks/1", soundbox.Body{"gain_db": -3}, nil); err != nil {
		t.Fatal(err)
	}
	multitrack, err := c.Studio(ctx, story.ID)
	if err != nil || len(multitrack.Segments) != 2 || multitrack.Segments[1].Sound.ID != imported.ID {
		t.Fatal(multitrack, err)
	}
	draft := soundDraft{Story: story.ID, Track: 1}
	draft.readTrack(multitrack)
	if draft.Gain != -3 {
		t.Fatal("wrong gain", draft)
	}
	draft.Track = 0
	draft.readTrack(multitrack)
	if draft.Gain != 0 {
		t.Fatal("leaked gain", draft)
	}
	job, err := c.Run(ctx, "stories/"+story.ID+"/export", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Result.Sounds) != 1 {
		t.Fatalf("mix: %+v", job)
	}
	var mix soundbox.Sound
	if err := c.Do(ctx, "GET", "sounds/"+job.Result.Sounds[0], nil, &mix); err != nil || mix.Duration < 2.45 {
		t.Fatalf("wrong mix: %+v %v", mix, err)
	}
	var book soundbox.Entry
	if err := c.Do(ctx, "POST", "audiobooks", soundbox.Body{"title": "Isolated book"}, &book); err != nil || book.ID == "" {
		t.Fatal(book, err)
	}
	var chapter soundbox.Entry
	if err := c.Do(ctx, "POST", "audiobooks/"+book.ID+"/chapters", soundbox.Body{"title": "Rain", "paragraphs": soundLines("The room was quiet.\r\n\nIt started to rain.")}, &chapter); err != nil || chapter.ID == "" {
		t.Fatal(chapter, err)
	}
	var paragraphs []struct{ Text string }
	if err := c.Do(ctx, "GET", "audiobooks/"+book.ID+"/chapters/"+chapter.ID+"/paragraphs", nil, &paragraphs); err != nil || len(paragraphs) != 2 {
		t.Fatal(paragraphs, err)
	}
	for _, op := range []string{"mirli.list_audiobooks", "mirli.list_stories", "mirli.list_sounds"} {
		call(op, map[string]any{})
	}
	models, err := c.Models(ctx)
	if err != nil || len(models) < 67 {
		t.Fatal(len(models), err)
	}
	seen := map[string]bool{}
	for _, m := range models {
		if seen[m.ID] || (m.Enabled && m.Task == "") {
			t.Fatal("inconsistent model", m.ID)
		}
		seen[m.ID] = true
	}
	if !seen["audiocpp-kokoro"] || !seen["audiocpp-htdemucs-sep"] {
		t.Fatal("missing optional voices or separation")
	}
	output := filepath.Join(root, "copy.wav")
	call("soundbox_export", map[string]any{"sound_id": mix.ID, "output_path": output})
	if err := c.Export(ctx, take.ID, output); err == nil {
		t.Fatal("overwrote output")
	}
	if err := jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-v", "error", "-xerror", "-i", output, "-f", "null", "-"), nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx, "DELETE", "sounds/"+mix.ID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx, "POST", "trash/sound/"+mix.ID+"/restore", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(ctx, "GET", "sounds/"+mix.ID, nil, &mix); err != nil {
		t.Fatal(err)
	}
}
