package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitlerender"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/nodegraph"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

type gradeClipboard struct {
	look      string
	adjust    *sequenceAdjust
	effect    string
	effectAmt float64
}

type productionState struct {
	graph                  workflowInput
	selected, kind, input  string
	revision               int64
	paid                   bool
	canvas                 nodegraph.State
	edit                   timeline.State
	clips                  []timeline.Clip
	playhead               time.Duration
	sequence               string
	assets                 map[string]*studioAsset
	undo, redo             []sequenceEdit
	titles                 []sequenceTitle
	libraryTab             int
	textCut                textCutState
	stickers               stickerState
	cover                  coverState
	inspectorTab           int
	kfEase                 int
	showSafeZones          bool
	programLoop            bool
	copiedGrade            *gradeClipboard
	copiedClips            []timeline.Clip
	unlinkMode             bool
	rippleMode             bool
	pendingEditLabel       string
	splitMonitor           bool
	overlay                *subtitlerender.Renderer
	overlayScript          string
	overlayBitmap          *ui.Bitmap
	overlayAt              int64
	lookThumbs             map[string]*ui.Bitmap
	lookThumbKey           string
	voiceMonitor           float32   // the dubbing page's monitor height above the voice settings
	savedGraph             string    // the graph as last written to the project
	workflowCheck          time.Time // when the graph is next compared with savedGraph
	workflowWake           bool      // a check is scheduled after the current wait
	files                  map[string]string
	line                   int
	voiceNode              string
	assetID                string
	track                  int
	audioTrack             int
	timelineHovered        bool
	binQuery               string
	binFilter              int
	binSortOpen            bool
	renamingAsset          string
	renameDraft            string
	renameFocus            bool
	fitted                 bool
	monitorPlayer          *nativePlayer
	monitorID, monitorPath string
	program                *programMonitor
	programPlaying         bool
	trackResizePushed      bool
	monitorMode            int
	programRev             int
	resultInfo             map[string]media.Info
	dialogue               ui.ListState
	voices                 []string
	voiceScan              bool
	cloned                 []clonedVoice // reference voices, read again after a change
	wave                   waveform.State
	wavePath               string
	peaks                  []waveform.Peak
	waveCancel             context.CancelFunc
	audition               *nativePlayer
	lines                  []subtitle.Cue
	linesNode              string
}

var nodeKinds = []string{"media", "subtitles", "transcribe", "translate", "edit", "autocut", "project", "speak", "dub", "mix", "soundtrack", "compose", "story", "overlay", "sequence"}

func kindLabel(kind string) string {
	if kind == "sequence" {
		return locales.StudioSequence()
	}
	if i := slices.Index(nodeKinds, kind); i >= 0 {
		return strings.Split(locales.StudioKinds(), "|")[i]
	}
	return kind
}

func (p *productionState) selectNode(id string) {
	p.selected = id
	p.canvas.Focus(slices.IndexFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == id }))
	p.input = ""
}

func (p *productionState) add(kind string) {
	for i := 1; ; i++ {
		id := fmt.Sprintf("%s%d", kind, i)
		if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == id }) {
			continue
		}
		// Never stack a new node on another: step down until its card is free.
		x, y := p.canvas.Center()
		for taken := true; taken; {
			taken = slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool {
				return n.Position != nil && n.Position.X > x-216 && n.Position.X < x+216 && n.Position.Y > y-140 && n.Position.Y < y+140
			})
			if taken {
				y += 140
			}
		}
		p.graph.Nodes = append(p.graph.Nodes, flowNode{ID: id, Kind: kind, Position: &canvasPoint{x, y}})
		p.selectNode(id)
		p.graph.Targets = []string{id}
		return
	}
}

func (a *NativeApp) inputName(id string) string {
	if n := a.production.node(id); n != nil {
		return kindLabel(n.Kind) + " · " + a.nodeSummary(*n)
	}
	return id
}

func (a *NativeApp) initProduction() {
	p := &a.production
	if p.graph.Targets != nil {
		return
	}
	p.kind = "media"
	p.graph.OutputDir = a.settings.OutputDir
	if p.graph.OutputDir == "" && a.mediaPath != "" {
		p.graph.OutputDir = filepath.Dir(a.mediaPath)
	}
	p.graph.Nodes = []flowNode{
		{ID: "video", Kind: "media", Path: a.mediaPath, Position: &canvasPoint{0, 0}},
		{ID: "lines", Kind: "subtitles", Position: &canvasPoint{268, 216}},
		{ID: "cut", Kind: "sequence", Inputs: []string{"video"}, Captions: &sequenceCaptions{}, Position: &canvasPoint{268, 0}},
		{ID: "dub", Kind: "dub", Model: a.speechModels.preferred, Inputs: []string{"lines"}, Position: &canvasPoint{550, 216}},
		{ID: "film", Kind: "soundtrack", Inputs: []string{"cut", "dub"}, Position: &canvasPoint{824, 0}},
		{ID: "script", Kind: "speak", Model: a.speechModels.preferred, Position: &canvasPoint{0, 216}},
	}
	p.graph.Targets = []string{"cut"}
	p.assets = map[string]*studioAsset{}
	p.assetID = "video"
	p.track = 0
	if a.pending != nil && a.mediaPath != "" && a.pending.Selection.Media == a.mediaPath {
		p.recordAsset("video", a.mediaPath, a.pending.Media)
	}
	if a.mediaPath != "" && a.duration > 0 {
		asset := p.assets["video"]
		length := int64(a.duration*1000 + .5)
		if asset != nil && asset.length > 0 {
			length = asset.length
		}
		for _, track := range []int{1, 2} {
			if asset != nil && !asset.canPlace(track) {
				continue
			}
			p.graph.Nodes[2].Clips = append(p.graph.Nodes[2].Clips, sequenceClip{Track: track, Length: length})
		}
		if len(p.graph.Nodes[2].Clips) > 0 && p.graph.Nodes[2].Clips[0].Track == 1 {
			p.node("dub").Inputs = append(p.node("dub").Inputs, "cut")
		}
	}
	p.selectNode("cut")
}

// studioPath edits a node's source file, typed or picked.
func (a *NativeApp) studioPath(c *ui.Context, path *string) {
	label, choose := locales.StudioSource(), locales.StudioPick()
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		lobeTextInput(c, path).Label(label).Placeholder(label).MinWidth(0).Grow(1).Disabled(a.busy)
		toolIcon(c, choose, "folder-open").Disabled(a.busy).OnClick(func() {
			a.run(choose, func(context.Context) (func(), error) {
				paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: choose})
				if err != nil || len(paths) == 0 {
					return nil, err
				}
				return func() { *path = paths[0] }, nil
			})
		})
	})
}

func (a *NativeApp) nodeInspector(c *ui.Context, n *flowNode, opts []option) {
	p := &a.production
	switch n.Kind {
	case "sequence":
		muted(c, fmt.Sprintf("%s   %d", locales.StudioClip(), len(n.Clips)))
		for i, id := range n.Inputs {
			ui.Row(c.Key(i)).AlignItems(ui.Center).Gap(em(c, 8)).Children(func() {
				muted(c, fmt.Sprintf("%02d", i+1))
				if id == "" {
					ui.Text(c, locales.StudioConnect()).TextColor(c.Theme().Danger)
				} else {
					elidedText(c, a.inputName(id))
				}
			})
		}
		iconButton(c, locales.StudioCut(), "clapperboard").OnClick(func() {
			if p.sequence != n.ID {
				p.sequence = n.ID
				p.restoreTimeline(n)
				p.undo, p.redo = nil, nil
				w, _ := a.workspaceSize(c)
				p.edit.Fit(w-em(c, 160), p.end())
			}
			a.studioPage = 1
		})
		return
	case "media", "subtitles":
		a.studioPath(c, &n.Path)
		if n.Kind == "subtitles" {
			lobeButton(c, locales.StudioTrack()).Disabled(a.busy || len(a.activeDocument().Cues) == 0).OnClick(func() { n.Path = "" })
			if n.Path == "" {
				muted(c, fmt.Sprintf("%s  %d", locales.StudioTrack(), len(a.activeDocument().Cues)))
			}
		}
		return
	case "speak", "dub":
		if n.Kind == "speak" {
			lobeTextArea(c, &n.Text).Height(em(c, 148)).Label(locales.StudioText()).Placeholder(locales.StudioText()).Disabled(a.busy)
		}
		a.speechControls(c, n)
		if n.Kind == "speak" {
			return
		}
	case "translate", "transcribe":
		lobeTextInput(c, &n.Language).Placeholder(locales.StudioLanguage()).Label(locales.StudioLanguage()).Disabled(a.busy)
	case "compose":
		lobeSelect(c, &n.Mode, []string{"soft", "hard"}).Disabled(a.busy)
	case "overlay":
		for i, v := range []*int{&n.Width, &n.X, &n.Y} {
			label := []string{locales.StudioWidth(), "X", "Y"}[i]
			x := float64(*v)
			muted(c, label)
			lobeNumberInput(c, &x, 0, 16384, 2, a.busy, func() { *v = int(x) }).Label(label)
		}
	}
	muted(c, locales.StudioInputs())
	for i, id := range n.Inputs {
		ui.Row(c.Key(i)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			lobeQuietButton(c, a.inputName(id)).OnClick(func() { p.selectNode(id); a.studioPage = 3 })
			if n.Kind == "mix" && len(n.Gains) == len(n.Inputs) {
				lobeNumberInput(c, &n.Gains[i], 0, 16, .1, a.busy).Label(locales.StudioGain())
			}
			lobeButton(c, locales.StudioRemove()).Disabled(a.busy || len(n.Spans) > 0).OnClick(func() {
				if len(n.Gains) == len(n.Inputs) {
					n.Gains = slices.Delete(n.Gains, i, i+1)
				}
				if n.Kind == "mix" || n.Kind == "edit" {
					n.Inputs = slices.Delete(n.Inputs, i, i+1)
				} else {
					n.Inputs[i] = ""
				}
			})
		})
	}
	ui.Row(c).Gap(em(c, 8)).Children(func() {
		idSelect(c, &p.input, opts).Label(locales.StudioInputs()).Grow(1).Disabled(a.busy)
		lobeButton(c, locales.StudioConnect()).Disabled(a.busy || p.input == "" || p.input == n.ID).OnClick(func() {
			if i := slices.Index(n.Inputs, ""); i >= 0 {
				n.Inputs[i] = p.input
			} else {
				n.Inputs = append(n.Inputs, p.input)
			}
			if n.Kind == "mix" {
				for len(n.Gains) < len(n.Inputs) {
					n.Gains = append(n.Gains, 1)
				}
			}
		})
	})
	if n.Kind != "edit" {
		return
	}
	muted(c, locales.StudioRange())
	var total int64
	for _, r := range n.Spans {
		total += max(0, r.End-r.Start)
	}
	if total > 0 {
		ui.Row(c).Height(em(c, 32)).Children(func() {
			for i, r := range n.Spans {
				if r.End <= r.Start {
					continue
				}
				lobeButton(c.Key(i), fmt.Sprint(i+1)).MinWidth(0).WidthPercent(100 * float32(r.End-r.Start) / float32(total)).Tooltip(srtClock(r.Start) + " - " + srtClock(r.End)).Disabled(a.busy || i == 0).OnClick(func() {
					n.Spans[i-1], n.Spans[i] = n.Spans[i], n.Spans[i-1]
				})
			}
		})
		muted(c, locales.StudioMoveEarlier())
	}
	for i := range n.Spans {
		r := &n.Spans[i]
		ui.Column(c.Key(i)).Gap(em(c, 4)).Children(func() {
			if r.Source >= 0 && r.Source < len(n.Inputs) {
				muted(c, n.Inputs[r.Source])
			}
			ui.Row(c).Gap(em(c, 8)).Children(func() {
				start, end := float64(r.Start), float64(r.End)
				lobeNumberInput(c, &start, 0, 1e9, 100, a.busy, func() { r.Start = int64(start) }).Grow(1).MinWidth(0)
				lobeNumberInput(c, &end, 0, 1e9, 100, a.busy, func() { r.End = int64(end) }).Grow(1).MinWidth(0)
				lobeQuietButton(c, locales.StudioRemove()).Disabled(a.busy).OnClick(func() { n.Spans = slices.Delete(n.Spans, i, i+1) })
			})
		})
	}
	for i, id := range n.Inputs {
		lobeButton(c, locales.StudioAddRange()+"  "+id).Disabled(a.busy).OnClick(func() { n.Spans = append(n.Spans, flowSpan{Source: i, End: 1000}) })
	}
}

func (a *NativeApp) executeProduction(execute bool) {
	if a.busy || !a.commitEdit(true) {
		return
	}
	p := &a.production
	in := p.snapshotGraph()
	if a.studioPage == 1 {
		in.Targets = []string{p.sequence}
	}
	if a.studioPage == 2 {
		in.Targets = []string{p.voiceNode}
	}
	in.Execute, in.AllowTranslation = execute, p.paid
	p.paid = false
	doc := a.activeDocument()
	for i := range in.Nodes {
		n := &in.Nodes[i]
		if n.Kind != "dub" || len(n.Inputs) == 0 {
			continue
		}
		source := p.node(n.Inputs[0])
		if source == nil || source.Kind != "subtitles" || source.Path != "" {
			continue
		}
		n.Speakers = map[string]string{}
		for j, cue := range doc.Cues {
			if role := singleRole(cue); role != "" {
				n.Speakers[strconv.Itoa(j+1)] = role
			}
		}
	}
	// The timeline's captions are the workbench's output subtitles in the
	// style the workbench shows them, frozen like the subtitle track.
	var captionText []subtitle.Cue
	style := a.currentStyle
	for i := range in.Nodes {
		n := &in.Nodes[i]
		if n.Kind != "sequence" || n.Captions == nil {
			continue
		}
		captions := *n.Captions
		captions.Source, captions.Style, captions.Secondary = max(0, a.captionSource(p.node(n.ID))), &style, a.captionSecondaryStyle()
		n.Captions = &captions
		if a.snapshot != nil && captionText == nil {
			captionText = a.captionLayerDocument().Cues
		}
	}
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	a.run(locales.StudioRun(), func(ctx context.Context) (func(), error) {
		if len(captionText) > 0 {
			dir, err := os.MkdirTemp(s.tools.worker.Scratch, "captions-")
			if err != nil {
				return nil, err
			}
			defer os.RemoveAll(dir)
			path := filepath.Join(dir, "captions.srt")
			if err = projectLines(path, captionText, []flowSpan{{End: 1 << 62}}); err != nil {
				return nil, err
			}
			for i := range in.Nodes {
				if c := in.Nodes[i].Captions; c != nil {
					c.Path = path
				}
			}
		} else {
			for i := range in.Nodes {
				in.Nodes[i].Captions = nil
			}
		}
		// Freeze only the active text, never save the user's subtitle file.
		if len(doc.Cues) > 0 {
			dir, err := os.MkdirTemp(s.tools.worker.Scratch, "track-")
			if err != nil {
				return nil, err
			}
			defer os.RemoveAll(dir)
			path := filepath.Join(dir, "track.srt")
			for i := range in.Nodes {
				n := &in.Nodes[i]
				if n.Kind == "subtitles" && n.Path == "" {
					if _, err = os.Stat(path); os.IsNotExist(err) {
						if err = projectLines(path, doc.Cues, []flowSpan{{End: 1 << 62}}); err != nil {
							return nil, err
						}
					}
					n.Path = path
				}
			}
		}
		_, res, err := s.runWorkflow(ctx, nil, in)
		if err != nil {
			return nil, err
		}
		infos := map[string]media.Info{}
		if execute {
			for _, id := range res.Order {
				path := res.Files[id]
				if ext := filepath.Ext(path); ext == ".mp4" || ext == ".wav" {
					info, e := media.Probe(ctx, s.probePath(), path)
					if e != nil {
						return nil, e
					}
					infos[id] = info
				}
			}
		}
		return func() {
			if execute {
				if p.files == nil {
					p.files = map[string]string{}
					p.resultInfo = map[string]media.Info{}
				}
				for id, info := range infos {
					p.files[id] = res.Files[id]
					p.resultInfo[id] = info
				}
				for _, n := range in.Nodes {
					if path := res.Files[n.ID]; path != "" && n.Kind != "media" && n.Kind != "subtitles" {
						p.files[n.ID] = path
					}
				}
				if a.studioPage != 0 && a.studioPage != 3 {
					a.previewTargets(in.Targets)
				}
			}
			a.status = strings.Join(res.Order, " / ")
			if execute && res.Files[in.Targets[0]] != "" && in.Targets[0] != "" {
				for _, n := range in.Nodes {
					if n.ID == in.Targets[0] && n.Kind != "subtitles" && n.Kind != "media" {
						a.lastOutput = res.Files[n.ID]
					}
				}
			}
		}, nil
	})
}

func (a *NativeApp) workflowFile(action string) {
	store, p := a.store, &a.production
	graph, rev := p.snapshotGraph(), p.revision
	a.run(locales.StudioNodes(), func(ctx context.Context) (func(), error) {
		raw, err := json.MarshalIndent(graph, "", "  ")
		if err != nil {
			return nil, err
		}
		switch action {
		case "save":
			next, e := store.SaveWorkflow(rev, raw)
			if e != nil {
				return nil, e
			}
			return func() { p.revision = next }, nil
		case "export":
			path, e := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: locales.StudioExport(), DefaultPath: "workflow.json"})
			if e != nil || path == "" {
				return nil, e
			}
			if e = subtitle.Publish(path, raw); e != nil {
				return nil, e
			}
			return func() { a.lastOutput = path }, nil
		case "load":
			rev, raw, err = store.Workflow(0)
		case "import":
			paths, e := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioImport(), Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
			if e != nil || len(paths) == 0 {
				return nil, e
			}
			raw, err = os.ReadFile(paths[0])
		}
		if err != nil {
			return nil, err
		}
		var in workflowInput
		if err = json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		if err := in.validateDraft(); err != nil {
			return nil, err
		}
		in.Execute, in.AllowTranslation = false, false
		return func() {
			p.closeMonitor()
			p.closeProgram()
			*p = productionState{graph: in, selected: in.Targets[0], kind: "media", revision: rev}
			p.selectNode(in.Targets[0])
			a.studioPage = 3
		}, nil
	})
}
