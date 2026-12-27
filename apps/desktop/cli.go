package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/settings"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/egoist/mygo"
)

// "OneSub.exe cli ..." checks projects, exports their subtitles and renders
// their edit timelines without a window, with the same export pipeline,
// subtitle styles and settings as the window. It takes no instance lock.
const cliArgument = "cli"

const cliUsage = `OneSub command line

  OneSub.exe cli validate PROJECT.onesub... [--json]
  OneSub.exe cli captions PROJECT.onesub --output FILE.srt|.vtt|.ass [--mode source|translation|bilingual]
  OneSub.exe cli export PROJECT.onesub... --output FILE|FOLDER [--format mp4|mkv|gif|fcpxml|otio] [--fps 24|25|30|60] [--height N] [--normalize] [--loudness-preset streaming|podcast|broadcast_ebu|broadcast_atsc] [--loudness-target -14] [--json]
  OneSub.exe cli windows [--json]
  OneSub.exe cli checkpoint <save|list|restore|delete> [--name NAME] [--note NOTE] [--json] [PROJECT.onesub]

Outputs must be new files. With more than one project, --output is a folder.
In PowerShell, pipe the command (for example "| Out-Host") to wait for it.
`

type cliProject struct {
	Path           string   `json:"path"`
	OK             bool     `json:"ok"`
	Sequence       string   `json:"sequence,omitempty"`
	Clips          int      `json:"clips"`
	Captions       int      `json:"captions"`
	DurationMs     int64    `json:"duration_ms"`
	Output         string   `json:"output,omitempty"`
	SizeBytes      int64    `json:"size_bytes,omitempty"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	IntegratedLUFS *float64 `json:"integrated_lufs,omitempty"`
	TruePeakDBTP   *float64 `json:"true_peak_dbtp,omitempty"`
	Problems       []string `json:"problems,omitempty"`
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, cliUsage)
		return 0
	}
	resources, data, ffmpeg, err := appFolders()
	if err == nil {
		if prefs, loadErr := settings.Load(filepath.Join(data, "settings.json")); loadErr == nil {
			mygo.App.SetLocale(prefs.UILanguage)
		}
	}
	var s mcpServer
	if err == nil {
		s, err = newHeadless(resources, data, ffmpeg)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx := context.Background()
	switch args[0] {
	case "validate":
		return s.cliValidate(ctx, args[1:], stdout, stderr)
	case "captions":
		return s.cliCaptions(ctx, args[1:], stdout, stderr)
	case "export":
		return s.cliExport(ctx, args[1:], stdout, stderr)
	case "windows":
		return s.cliWindows(ctx, args[1:], stdout, stderr)
	case "checkpoint":
		return s.cliCheckpoint(ctx, args[1:], stdout, stderr)
	}
	fmt.Fprint(stderr, cliUsage)
	return 2
}

// cliFlags reads flags placed before or after the project paths.
func cliFlags(name string, args []string, define func(*flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	define(fs)
	var paths []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		paths = append(paths, fs.Arg(0))
		args = fs.Args()[1:]
	}
	return paths, nil
}

// cliTimeline is a project's saved edit timeline, frozen with the subtitles
// and styles the window would export it with.
type cliTimeline struct {
	state                  project.Snapshot
	in                     workflowInput
	seqID                  string
	captionText, trackText []subtitle.Cue
	sourceRef              string
	problems               []string
}

func (s mcpServer) loadTimeline(path string, prefs settings.Settings) (cliTimeline, error) {
	var t cliTimeline
	store, err := project.Open(path)
	if err != nil {
		return t, err
	}
	defer store.Close()
	if t.state, err = store.Snapshot(); err != nil {
		return t, err
	}
	_, raw, err := store.Workflow(0)
	if err != nil {
		return t, err
	}
	if len(raw) == 0 {
		return t, errors.New("the project has no edit timeline")
	}
	if err = json.Unmarshal(raw, &t.in); err != nil {
		return t, err
	}
	for _, n := range t.in.Nodes {
		if n.Kind == "sequence" && (t.seqID == "" || slices.Contains(t.in.Targets, n.ID)) {
			t.seqID = n.ID
		}
	}
	if t.seqID == "" {
		return t, errors.New("the project has no edit timeline")
	}
	t.in.Targets = []string{t.seqID}
	nodes := map[string]*flowNode{}
	for i := range t.in.Nodes {
		nodes[t.in.Nodes[i].ID] = &t.in.Nodes[i]
	}
	seq := nodes[t.seqID]
	mediaPath := t.state.Manifest.MediaPath
	for _, n := range t.in.Nodes {
		// The workbench's own media node keeps no path in the graph.
		if n.Kind == "media" && n.Path == "" && n.ID == "video" {
			nodes[n.ID].Path = mediaPath
		}
	}
	for _, id := range seq.Inputs {
		if m := nodes[id]; m != nil && m.Kind == "media" {
			if _, statErr := os.Stat(m.Path); statErr != nil {
				t.problems = append(t.problems, "missing media: "+m.Path)
			} else if t.sourceRef == "" {
				t.sourceRef = m.Path
			}
		}
	}
	if len(seq.Clips) == 0 {
		t.problems = append(t.problems, "the edit timeline is empty")
	}
	if t.sourceRef == "" {
		t.sourceRef = mediaPath
	}
	t.trackText = slices.Clone(t.state.Document.Cues)
	if seq.Captions != nil {
		captions := *seq.Captions
		captions.Source = 0
		for i, id := range seq.Inputs {
			if m := nodes[id]; m != nil && m.Kind == "media" && strings.EqualFold(m.Path, mediaPath) && mediaPath != "" {
				captions.Source = i
				break
			}
		}
		style := defaultCaptionStyle()
		if prefs.LastStyle != nil {
			style = *prefs.LastStyle
		}
		captions.Style = &style
		if prefs.SubtitleOutput.Normalized().Mode == "bilingual" {
			second := style
			second.FontSize = style.FontSize / 2
			if prefs.SecondaryStyle != nil {
				second = *prefs.SecondaryStyle
			}
			captions.Secondary = &second
		}
		seq.Captions = &captions
		if doc, ok := captionOutput(t.state, prefs.SubtitleOutput, true); ok {
			t.captionText = doc.Cues
		}
	}
	return t, nil
}

func (t cliTimeline) report(path string) cliProject {
	r := cliProject{Path: path, Sequence: t.seqID, Captions: len(t.captionText), Problems: t.problems}
	for _, n := range t.in.Nodes {
		if n.ID == t.seqID {
			r.Clips = len(n.Clips)
			for _, c := range n.Clips {
				r.DurationMs = max(r.DurationMs, c.Start+c.Length)
			}
			for _, title := range n.Titles {
				r.DurationMs = max(r.DurationMs, title.Start+title.Length)
			}
		}
	}
	r.OK = len(r.Problems) == 0
	return r
}

func printProjects(stdout io.Writer, asJSON bool, reports []cliProject) {
	if asJSON {
		data, _ := json.MarshalIndent(reports, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return
	}
	for _, r := range reports {
		state := "ok"
		if !r.OK {
			state = "failed"
		}
		fmt.Fprintf(stdout, "%s: %s · %d clips · %d captions · %.1f s\n", r.Path, state, r.Clips, r.Captions, float64(r.DurationMs)/1000)
		if r.Output != "" {
			fmt.Fprintf(stdout, "  -> %s\n", r.Output)
		}
		for _, p := range r.Problems {
			fmt.Fprintf(stdout, "  %s\n", p)
		}
	}
}

func (s mcpServer) cliValidate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var asJSON bool
	paths, err := cliFlags("validate", args, func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") })
	if err != nil || len(paths) == 0 {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	prefs, _ := s.prefs()
	code := 0
	var reports []cliProject
	for _, path := range paths {
		t, err := s.loadTimeline(path, prefs)
		r := t.report(path)
		if err != nil {
			r.OK, r.Problems = false, append(r.Problems, err.Error())
		}
		if !r.OK {
			code = 1
		}
		reports = append(reports, r)
	}
	printProjects(stdout, asJSON, reports)
	return code
}

func (s mcpServer) cliCaptions(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var output, mode string
	paths, err := cliFlags("captions", args, func(fs *flag.FlagSet) {
		fs.StringVar(&output, "output", "", "")
		fs.StringVar(&output, "o", "", "")
		fs.StringVar(&mode, "mode", "", "")
	})
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(output)), ".")
	if err != nil || len(paths) != 1 || !slices.Contains([]string{"srt", "vtt", "ass"}, format) {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	store, err := project.Open(paths[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	state, err := store.Snapshot()
	store.Close()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	prefs, _ := s.prefs()
	options := prefs.SubtitleOutput
	if mode != "" {
		options.Mode = mode
	}
	doc, err := subtitle.SelectOutput(state.OutputDocument(options), options)
	if err == nil {
		var data []byte
		// ASS from another format is drawn in the saved style, as MCP does.
		if format == "ass" && doc.Format != "ass" && doc.Format != "ssa" {
			var styled styles.Document
			if styled, err = s.styledSubtitles(ctx, doc, 0); err == nil {
				data = []byte(styled.ASS)
			}
		} else {
			doc.TargetFormat = format
			data, err = s.tools.worker.Write(ctx, doc)
		}
		if err == nil {
			err = subtitle.Publish(output, data)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s: %d captions -> %s\n", paths[0], len(doc.Cues), output)
	return 0
}

func (s mcpServer) cliExport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var output, format string
	var fps, height int
	var asJSON bool
	var normalize bool
	var loudnessPreset string
	var loudnessTarget float64
	paths, err := cliFlags("export", args, func(fs *flag.FlagSet) {
		fs.StringVar(&output, "output", "", "")
		fs.StringVar(&output, "o", "", "")
		fs.StringVar(&format, "format", "", "")
		fs.IntVar(&fps, "fps", 0, "")
		fs.IntVar(&height, "height", 0, "")
		fs.BoolVar(&normalize, "normalize", false, "")
		fs.StringVar(&loudnessPreset, "loudness-preset", "", "")
		fs.Float64Var(&loudnessTarget, "loudness-target", 0, "")
		fs.BoolVar(&asJSON, "json", false, "")
	})
	format = strings.ToLower(strings.TrimSpace(format))
	single := len(paths) == 1 && filepath.Ext(output) != ""
	if format == "" && single {
		format = strings.TrimPrefix(strings.ToLower(filepath.Ext(output)), ".")
	}
	if format == "" {
		format = "mp4"
	}
	if err != nil || len(paths) == 0 || output == "" || !slices.Contains([]string{"mp4", "mkv", "gif", "fcpxml", "otio"}, format) ||
		fps != 0 && !slices.Contains(sequenceRates, fps) || height != 0 && !media.ValidResolutionCap(height) {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	if !single {
		if err = os.MkdirAll(output, 0755); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	prefs, _ := s.prefs()
	code := 0
	var reports []cliProject
	for _, path := range paths {
		t, err := s.loadTimeline(path, prefs)
		r := t.report(path)
		if err == nil && len(t.problems) > 0 {
			code = 1
			reports = append(reports, r)
			continue
		}
		target := output
		if err == nil && !single {
			name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) + "." + format
			target, err = uniqueVideoOutputPath(path, output, name)
		}
		if err == nil {
			if _, statErr := os.Lstat(target); statErr == nil {
				err = fmt.Errorf("%s exists; outputs must be new files", target)
			}
		}
		if err == nil {
			if fps != 0 {
				for i := range t.in.Nodes {
					if t.in.Nodes[i].ID == t.seqID {
						t.in.Nodes[i].FPS = fps
					}
				}
			}
			if format == "fcpxml" || format == "otio" {
				seqNode, findErr := findTimelineNode(&t.in, t.seqID)
				if findErr != nil {
					err = findErr
				} else {
					nodes := map[string]flowNode{}
					for _, n := range t.in.Nodes {
						nodes[n.ID] = n
					}
					inputs := make([]string, len(seqNode.Inputs))
					for i, id := range seqNode.Inputs {
						inputs[i] = nodes[id].Path
					}
					w, h := sequenceFrame(seqNode.Aspect, 1920, 1080)
					var sz int64
					sz, err = writeTimelineExchange(format, target, *seqNode, inputs, t.captionText, w, h, sequenceFPS(seqNode.FPS))
					if err == nil {
						r.SizeBytes = sz
					}
				}
			} else {
				var loud *media.LoudnessOptions
				if normalize || loudnessPreset != "" || loudnessTarget != 0 {
					lo := media.LoudnessOptions{Enabled: true, Preset: loudnessPreset, TargetLUFS: loudnessTarget, TruePeakEnabled: true}
					norm := lo.Normalized()
					loud = &norm
				}
				progress := func(p media.ComposeProgress) {
					if !asJSON && p.Fraction >= 0 {
						fmt.Fprintf(stderr, "\r%s %3.0f%%", filepath.Base(target), p.Fraction*100)
					}
				}
				var rep media.ComposeReport
				rep, err = s.renderSequence(ctx, sequenceRender{in: t.in, seqID: t.seqID, captionText: t.captionText, trackText: t.trackText, output: target, maxHeight: height,
					quality: *prefs.VideoQuality(false), encoder: prefs.ComposeEncoder, sourceRef: t.sourceRef, revision: t.state.Revision, loudness: loud}, progress)
				if !asJSON {
					fmt.Fprintln(stderr)
				}
				if err == nil {
					r.SizeBytes = rep.SizeBytes
					r.Width = rep.Width
					r.Height = rep.Height
					r.IntegratedLUFS = rep.IntegratedLUFS
					r.TruePeakDBTP = rep.TruePeakDBTP
				}
			}
		}
		if err != nil {
			r.OK, r.Problems, code = false, append(r.Problems, err.Error()), 1
		} else {
			r.Output = target
		}
		reports = append(reports, r)
	}
	printProjects(stdout, asJSON, reports)
	return code
}

func (s mcpServer) cliWindows(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var asJSON bool
	if _, err := cliFlags("windows", args, func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") }); err != nil {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	live, ok := discoverLiveWindow(ctx, s.tools.dataRoot, "")
	if !ok {
		if asJSON {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"active": false})
		} else {
			fmt.Fprintln(stdout, "no active OneSub window")
		}
		return 0
	}
	st, err := live.State(ctx)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if asJSON {
		_ = json.NewEncoder(stdout).Encode(map[string]any{"active": true, "window": st})
	} else {
		fmt.Fprintf(stdout, "pid=%d project=%s sequence=%s revision=%d playhead=%dms\n", st.PID, st.ProjectPath, st.Timeline.SequenceID, st.Timeline.Revision, st.PlayheadMs)
	}
	return 0
}

func (s mcpServer) cliCheckpoint(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	action := args[0]
	var name, note string
	var asJSON bool
	paths, err := cliFlags("checkpoint", args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "")
		fs.StringVar(&note, "note", "", "")
		fs.BoolVar(&asJSON, "json", false, "")
	})
	if err != nil {
		fmt.Fprint(stderr, cliUsage)
		return 2
	}
	proj := ""
	if len(paths) > 0 {
		proj = paths[0]
	}
	_, res, err := s.timelineCheckpoint(ctx, nil, timelineCheckpointIn{Path: proj, Action: action, Name: name, Note: note})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if asJSON {
		_ = json.NewEncoder(stdout).Encode(res)
	} else {
		switch res.Action {
		case "list":
			for _, cp := range res.Checkpoints {
				fmt.Fprintf(stdout, "%s\trev=%d\t%s\n", cp.Name, cp.Revision, cp.Note)
			}
		default:
			fmt.Fprintf(stdout, "%s ok (revision %d)\n", res.Action, res.Revision)
		}
	}
	return 0
}
