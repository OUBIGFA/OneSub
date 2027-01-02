package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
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
		case "/api/models":
			fmt.Fprint(w, `[{"id":"voice","task":"tts","provider":"local","status":"installed"}]`)
		case "/api/models/audiocpp/catalog":
			fmt.Fprint(w, `[]`)
		case "/api/voices":
			fmt.Fprint(w, `[{"id":"reader","name":"Reader","kind":"clone"}]`)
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
	t.Run("ModelSettings", func(t *testing.T) {
		a := nativeForTest(t)
		uiQueue := make(chan func(), 1)
		a.uiDispatch = func(fn func()) { uiQueue <- fn }
		a.refreshSoundModels()
		select {
		case apply := <-uiQueue:
			apply()
		case <-time.After(5 * time.Second):
			t.Fatal("model catalog did not return")
		}
		if a.production.graph.Targets != nil || a.production.graph.Sound != nil {
			t.Fatal("reading model settings initialized a project")
		}
		voices := a.sound.voiceOptions("voice", false)
		if !localMirliVoice(a.sound.model("voice")) || len(voices) != 2 || voices[1].ID != "reader" {
			t.Fatal(voices, a.sound.failure)
		}
	})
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
	if os.Getenv("ONESUB_TEST_MIRLI") != "1" || os.Getenv("ONESUB_SOUNDBOX_RESOURCES") == "" {
		t.Skip("needs an isolated Mirli server")
	}
	root := t.TempDir()
	t.Setenv("MIRLI_DATA_DIR", filepath.Join(root, "profile"))
	t.Setenv("MIRLI_DESKTOP_PORT", "")
	t.Setenv("SOUNDBOX_DESKTOP_PORT", "")
	ff := os.Getenv("ONESUB_FFMPEG")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, err := newMCPServer(t.TempDir(), root, ff)
	if err != nil {
		t.Fatal(err)
	}
	b := soundBridge{engine: soundbox.Engine{Resources: os.Getenv("ONESUB_SOUNDBOX_RESOURCES")}, root: root, client: soundbox.Local()}
	defer b.engine.Close()
	b.register(s, ff)
	names, err := b.loadCatalog(s)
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
	if _, err := os.Stat(filepath.Join(root, "runtimes")); !os.IsNotExist(err) {
		t.Fatal("listing tools should not extract the engine", err)
	}
	for _, name := range []string{"list_languages", "mirli.list_models"} {
		result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		if err != nil || result.IsError {
			t.Fatal(name, result, err)
		}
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
	if count != len(names) || count != 49 {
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
	testSoundboxEditor(t, ctx, c, root, ff, input, imported.ID, take.ID)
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
	t.Run("Manuscript", func(t *testing.T) {
		var b bookEditor
		if err := b.load(ctx, c, book.ID, chapter.ID); err != nil || len(b.lines) != 2 || b.chapter != chapter.ID {
			t.Fatal(err, b)
		}
		body := soundbox.Body{"text": "The rain stopped.", "locked": true}
		if err := c.Do(ctx, "PATCH", "audiobooks/"+book.ID+"/paragraphs/"+b.lines[1].ID, body, nil); err != nil {
			t.Fatal(err)
		}
		var reopened bookEditor
		if err := reopened.load(ctx, c, book.ID, chapter.ID); err != nil || !reopened.lines[1].Locked || reopened.lines[1].Text != "The rain stopped." {
			t.Fatal(err, reopened.lines)
		}
		base := "audiobooks/" + book.ID
		for _, op := range []struct {
			method, path string
			body         soundbox.Body
		}{
			{"PATCH", base, soundbox.Body{"settings": soundbox.Body{"cast_mode": "multi", "dialogue_only": true, "pacing": soundbox.Body{"paragraph_gap_s": 1.5}}}},
			{"POST", base + "/snapshots", soundbox.Body{"label": "First draft"}},
			{"POST", base + "/characters", soundbox.Body{"name": "Editor"}},
			{"POST", base + "/pronunciations", soundbox.Body{"term": "pm", "replacement": "afternoon"}},
			{"POST", base + "/chapters/" + chapter.ID + "/beds", soundbox.Body{"kind": "ambience", "sound_id": imported.ID, "gain_db": -20, "loop": true, "duck": soundbox.Body{"depth_db": 6}}},
			{"POST", base + "/replace", soundbox.Body{"find": "The", "replace": "My"}},
		} {
			if err := c.Do(ctx, op.method, op.path, op.body, nil); err != nil {
				t.Error(op.path, err)
			}
		}
		var updated bookEditor
		if err := updated.load(ctx, c, book.ID, chapter.ID); err != nil || len(updated.lines) != 2 || updated.lines[1].Text != "The rain stopped." || updated.lines[0].Text != "My room was quiet." || len(updated.beds) != 1 || len(updated.versions) != 1 || len(updated.rules) != 1 || len(updated.Characters) != 1 || updated.Settings.Cast != "multi" || updated.Settings.Pacing.Paragraph != 1.5 {
			t.Fatal(err, updated)
		}
		var parsed bookEditor
		if err := c.Do(ctx, "POST", "audiobooks/import/parse?filename=demo.txt", bytes.NewBufferString("Chapter 1\n\nLight rain.\n\nThe room was empty."), &parsed.preview); err != nil || parsed.preview.ID == "" || len(parsed.preview.Sections) == 0 {
			t.Fatal(err, parsed.preview)
		}
		var committed soundbox.Entry
		if err := c.Do(ctx, "POST", "audiobooks/import/commit", soundbox.Body{"preview_id": parsed.preview.ID, "edits": soundbox.Body{"metadata": soundbox.Body{"title": "Test book"}}}, &committed); err != nil || committed.ID == "" {
			t.Fatal(err, committed)
		}
		var encoder struct {
			Available bool
			Encoders  struct{ Mp3, Flac, Aac bool }
		}
		if err := c.Do(ctx, "GET", "audiobooks/ffmpeg", nil, &encoder); err != nil || !encoder.Available || !encoder.Encoders.Mp3 || !encoder.Encoders.Flac || !encoder.Encoders.Aac {
			t.Fatal(encoder, err)
		}
	})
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
	t.Run("ParagraphModelOverride", func(t *testing.T) {
		var b bookEditor
		if err := b.load(ctx, c, book.ID, chapter.ID); err != nil || len(b.lines) == 0 {
			t.Fatal(err)
		}
		const id = "audiocpp-kokoro"
		if err := c.Enable(ctx, id); err != nil {
			t.Fatal(err)
		}
		var model soundbox.Model
		if err := c.Do(ctx, "GET", "models/"+id, nil, &model); err != nil || model.Task != "tts" || model.Provider != "local" || localMirliVoice(model) {
			t.Fatal("expected an uninstalled local speech model", model, err)
		}
		path := "audiobooks/" + book.ID + "/paragraphs/" + b.lines[0].ID
		if err := c.Do(ctx, "PATCH", path, soundbox.Body{"model_id": id}, nil); err != nil {
			t.Fatal(err)
		}
		err := c.Do(ctx, "POST", path+"/generate", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "installed, unmetered local speech model") {
			t.Fatal("paragraph override bypassed model check", err)
		}
	})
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

func testSoundboxEditor(t *testing.T, ctx context.Context, c soundbox.Client, root, ff, input, left, right string) {
	probe := os.Getenv("ONESUB_FFPROBE")
	t.Run("Library", func(t *testing.T) {
		var status promptAssistant
		var page soundbox.Page
		var shelves []soundbox.Entry
		var activity []soundbox.Job
		var instruments []soundbox.Instrument
		var trash struct{ Items []soundbox.Entry }
		for path, out := range map[string]any{"sounds?limit=50&sort=newest": &page, "voices": &shelves, "stories?limit=200": &shelves, "audiobooks": &shelves, "instruments": &instruments, "trash": &trash, "jobs?limit=50": &activity, "llm/status": &status} {
			if err := c.Do(ctx, "GET", path, nil, out); err != nil {
				t.Fatal(path, err)
			}
		}
		if len(status.Catalog) == 0 || len(page.Items) < 2 || len(instruments) == 0 {
			t.Fatal(status, len(page.Items), len(instruments))
		}
		if models, err := c.Models(ctx); err != nil || len(models) == 0 {
			t.Fatal(err, len(models))
		}
	})
	t.Run("VoiceFile", func(t *testing.T) {
		var voice, duplicate soundbox.Entry
		if err := c.Do(ctx, "POST", "voices", soundbox.Body{"name": "Sample", "kind": "clone", "source_sound_id": left, "reference_text": "Noise", "tidy": true}, &voice); err != nil || voice.ID == "" {
			t.Fatal(err, voice)
		}
		path := filepath.Join(root, "sample.soundbox-voice.json")
		if err := c.SaveDocument(ctx, "voices/"+voice.ID+"/export", path); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Do(ctx, "POST", "voices/import", json.RawMessage(raw), &duplicate); err != nil || duplicate.ID == "" || duplicate.ID == voice.ID || len(duplicate.Samples) != 1 || duplicate.Samples[0].Text != "Noise" {
			t.Fatal(err, duplicate)
		}
	})
	t.Run("Dialogue", func(t *testing.T) {
		var doc soundbox.Entry
		if err := c.Do(ctx, "POST", "stories", soundbox.Body{"title": "Lines", "builder": "script"}, &doc); err != nil {
			t.Fatal(err)
		}
		base := "stories/" + doc.ID + "/segments"
		var line soundbox.Segment
		if err := c.Do(ctx, "POST", base, soundbox.Body{"sound_id": left, "start_s": 2.5, "text": "Rain"}, &line); err != nil {
			t.Fatal(err)
		}
		if err := c.Do(ctx, "PATCH", base+"/"+line.ID, soundbox.Body{"speaker": "Narrator", "gain_db": -2, "fade_out_s": .12}, nil); err != nil {
			t.Fatal(err)
		}
		if err := c.Do(ctx, "POST", base+"/"+line.ID+"/split", soundbox.Body{"at_s": .7}, nil); err != nil {
			t.Fatal(err)
		}
		if err := c.Do(ctx, "POST", base, soundbox.Body{"kind": "pause", "duration_s": .4, "start_s": 5}, nil); err != nil {
			t.Fatal(err)
		}
		doc2, err := c.Studio(ctx, doc.ID)
		if err != nil || len(doc2.Segments) != 3 || doc2.Segments[0].Duration != .7 || doc2.Segments[1].Start != 3.2 || doc2.Segments[2].Kind != "pause" {
			t.Fatal(err, doc2)
		}
	})
	t.Run("Loop", func(t *testing.T) {
		points := soundbox.LoopPoints{Start: .25, End: 1.5}
		path := filepath.Join(root, "preview.wav")
		if err := renderLoop(ctx, ff, input, path, points, false); err != nil {
			t.Fatal(err)
		}
		s, err := c.Upload(ctx, path, "Preview")
		if err != nil || s.Duration < 1.24 || s.Duration > 1.26 {
			t.Fatal(err, s)
		}
		s, err = processLibraryAudio(ctx, c, ff, root, soundbox.Sound{ID: left, Name: "Rain", Loop: &points}, "loop", "", "")
		if err != nil || s.Duration < 1.19 || s.Duration > 1.21 {
			t.Fatal(err, s)
		}
	})
	t.Run("Presets", func(t *testing.T) {
		presets, err := soundPresets(root)
		if err != nil || len(presets) != 6 {
			t.Fatal(err, presets)
		}
		for _, format := range []string{"wav", "ogg", "mp3", "opus"} {
			v := presets[0]
			v.Format, v.Rate = format, 48000
			dir, err := exportSoundFiles(ctx, c, ff, root, v, []string{left, right})
			if err != nil {
				t.Fatal(format, err)
			}
			files, err := filepath.Glob(filepath.Join(dir, "*."+format))
			if err != nil || len(files) != 2 {
				t.Fatal(format, err, files)
			}
			for _, file := range files {
				if err = jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-v", "error", "-xerror", "-i", file, "-f", "null", "-"), nil); err != nil {
					t.Fatal(file, err)
				}
			}
			dest := dir + ".zip"
			if err = zipSounds(dir, dest); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(dest)
			if err != nil {
				t.Fatal(err)
			}
			if len(z.File) != 3 {
				t.Fatal(len(z.File))
			}
			z.Close()
		}
		for _, op := range []string{"repair", "master"} {
			s, err := processLibraryAudio(ctx, c, ff, root, soundbox.Sound{ID: left, Name: "Rain"}, op, "warm", "medium")
			if err != nil || s.ID == "" || s.ID == left || s.Duration < 1.9 {
				t.Fatal(op, s, err)
			}
		}
	})
	t.Run("Media", func(t *testing.T) {
		a := draftApp(t)
		a.dataRoot, a.probe = root, probe
		a.studioPage = soundPage
		d := a.soundDraft()
		a.prepareTimeline(750, true)
		p := &a.production
		n := p.node(p.sequence)
		clips := len(n.Clips)
		p.pushNodeEdit("before generation")
		var job soundbox.Job
		job.Result.Sounds = []string{left, right, left}
		job.Result.SoundID = right
		var ids []string
		apply, err := a.collectSounds(ctx, c, d, job, func(v []string) { ids = v })
		if err != nil {
			t.Fatal(err)
		}
		a.quitAfterTask = true
		apply()
		if len(ids) != 2 || len(p.node(p.sequence).Clips) != clips || d.Selected != left {
			t.Fatal(ids, d.Selected)
		}
		p.history(false)
		p.history(true)
		for _, id := range ids {
			src := p.node(id)
			if src == nil || src.SoundID == "" || p.assets[id].length < 1900 || !p.assets[id].audio {
				t.Fatal("lost sound", id, src)
			}
		}
	})
	t.Run("Duck", func(t *testing.T) {
		n := flowNode{Kind: "sequence", Inputs: []string{"src"}, Clips: []sequenceClip{
			{Track: audioTrackID(1), Start: 400, Length: 1200},
			{Track: audioTrackID(2), Length: 2000, Duck: true},
		}}
		v, ac := sequenceTrackCounts(&n)
		ensureTrackStatesN(&n.Tracks, laneMedia+v+ac)
		n.Tracks[laneMedia+v+1].GainDB = -4
		var levels [2]float64
		for i, muted := range []bool{true, false} {
			n.Tracks[laneMedia+v].Muted = muted
			id, err := renderTimelineStory(ctx, c, root, ff, probe, "Background", n, []string{input}, 2, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			st, err := c.Studio(ctx, id)
			if err != nil || len(st.Segments) != 1 {
				t.Fatal(st, err)
			}
			job, err := c.Run(ctx, "stories/"+id+"/export?normalize=false", nil, nil)
			if err != nil || len(job.Result.Sounds) != 1 {
				t.Fatal(job, err)
			}
			path := filepath.Join(root, id+".wav")
			if err := c.Export(ctx, job.Result.Sounds[0], path); err != nil {
				t.Fatal(err)
			}
			// Compare identical samples between the attack and release ramps.
			level, err := media.MeasureLoudness(ctx, ff, path, 700, 600)
			if err != nil || !level.IsFinite() {
				t.Fatal(level, err)
			}
			levels[i] = level.IntegratedLUFS
			stem := filepath.Join(root, id+"-stem.wav")
			if err := c.Export(ctx, st.Segments[0].Sound.ID, stem); err != nil {
				t.Fatal(err)
			}
			dry, err := media.MeasureLoudness(ctx, ff, stem, 700, 600)
			if err != nil || !dry.IsFinite() || math.Abs(level.IntegratedLUFS-dry.IntegratedLUFS+4) > .3 {
				t.Fatalf("track gain: dry %+v, mix %+v, %v", dry, level, err)
			}
		}
		delta := levels[1] - levels[0]
		t.Logf("A2 level change with audible A1 = %.1f dB", delta)
		if math.Abs(delta-20*math.Log10(media.DefaultDuckLevel)) > .3 {
			t.Fatalf("A2 level change with audible A1 = %.1f dB, levels %v", delta, levels)
		}
	})
	t.Run("Rack", func(t *testing.T) {
		var chain []soundbox.Device
		for _, name := range []string{"gate", "autotune", "eq", "compressor", "distortion", "delay", "reverb", "limiter"} {
			dev := newRackDevice(name)
			dev.Bypassed = name == "autotune"
			chain = append(chain, dev)
		}
		take := &midiTake{Instrument: "keys", Notes: []midiNote{{Pitch: 60, Velocity: .5, Duration: .25}}, BPM: 115, Role: "dry", TakeID: "take-1", Prompt: "keys", Strength: .6}
		n := flowNode{Kind: "sequence", Inputs: []string{"src"}, Clips: []sequenceClip{{Track: 2, Length: 1200, Start: 200, In: 110, FadeIn: 40, FadeOut: 70}, {Track: 3, Length: 800, Start: 800}}}
		v, ac := sequenceTrackCounts(&n)
		ensureTrackStatesN(&n.Tracks, laneMedia+v+ac)
		n.Tracks[laneMedia+v] = sequenceTrackState{Name: "Rain", GainDB: -3, Rack: rackJSON(chain)}
		zero := 0.0
		n.Clips[0].Gain = &zero
		for _, save := range []bool{true, false} {
			id, err := renderTimelineStory(ctx, c, root, ff, probe, "Mix", n, []string{input}, 0, save, map[int]*midiTake{0: take})
			if err != nil {
				t.Fatal(save, err)
			}
			st, err := c.Studio(ctx, id)
			if err != nil || len(st.Segments) != 2 || len(st.Tracks) < 2 {
				t.Fatal(st, err)
			}
			i := slices.IndexFunc(st.Tracks, func(track soundbox.Track) bool { return track.Name == "Rain" })
			if i < 0 || len(st.Tracks[i].Devices) != 8 || !st.Tracks[i].Devices[1].Bypassed || st.Tracks[i].Gain != -3 {
				t.Fatal(st.Tracks)
			}
			if save {
				s := st.Segments[0]
				if !s.Muted {
					t.Errorf("zero-gain clip became audible at %g dB", s.Gain)
				}
				m := midiFromSegment(s.Midi)
				if s.Start != .2 || s.Trim != .11 || s.FadeOut != .07 || s.FadeIn != .04 || m == nil || m.Prompt != take.Prompt || m.TakeID != take.TakeID || !slices.Equal(m.Notes, take.Notes) {
					t.Fatal(s, m)
				}
			}
			j, err := c.Run(ctx, "stories/"+id+"/export", nil, nil)
			if err != nil || len(j.Result.Sounds) != 1 {
				t.Fatal(j, err)
			}
			var audio soundbox.Sound
			if err := c.Do(ctx, "GET", "sounds/"+j.Result.Sounds[0], nil, &audio); err != nil || audio.Duration < 1.58 {
				t.Fatal(audio, err)
			}
		}
	})
}
