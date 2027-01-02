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
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitlerender"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/nodegraph"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
	"github.com/xingkaixin/mygo-native-ui/ui/waveform"
)

type gradeClipboard struct {
	look         string
	adjust       *sequenceAdjust
	effect       string
	effectAmt    float64
	lutPath      string
	lutIntensity float64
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
	copiedInputs           []string
	copiedVideoTracks      int
	copiedAudioTracks      int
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
	files                  map[string]string
	line                   int
	voiceNode              string
	assetID                string
	track                  int
	audioTrack             int
	timelineHovered        bool
	checkpoints            []project.WorkflowCheckpoint
	loudness               media.LoudnessOptions
	silenceOpts            SilenceCutOptions
	proxies                *proxyManager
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
	dialogue               rowNavigation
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
	// OpenTV-grade node workspace state
	nodeRailTab          int // 0 add nodes, 1 node list, 2 templates, 3 consistency cards
	nodeSearch           string
	nodeViewMode         int // 0 infinite canvas, 1 storyboard view
	graphUndo, graphRedo []graphSnapshot
	nodeClip             *nodeClipboard
	quickConnect         quickConnectPopup
	canvasCtx            canvasContextPopup
	runReview            runReviewState
	entityDraftName      string
	entityDraftKind      string
	entityDraftPrompt    string
	nodeMinimap          bool
}

var nodeKinds = []string{"media", "subtitles", "transcribe", "translate", "edit", "autocut", "project", "speak", "dub", "mix", "soundtrack", "compose", "story", "overlay", "sequence", "text", "script", "image", "director"}

func kindLabel(kind string) string {
	switch kind {
	case "sequence":
		return locales.StudioSequence()
	case "text":
		return locales.NodeKindText()
	case "script":
		return locales.NodeKindScript()
	case "image":
		return locales.NodeKindImage()
	case "director":
		return locales.NodeKindDirector()
	}
	if i := slices.Index(nodeKinds, kind); i >= 0 {
		parts := strings.Split(locales.StudioKinds(), "|")
		if i < len(parts) {
			return parts[i]
		}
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
func (a *NativeApp) studioPath(n *flowNode) {
	label, choose := locales.StudioSource(), locales.StudioPick()
	path := n.Path
	ui.Row().Style(mygostyle.Gap(em(8)), mygostyle.Align(mygostyle.Center)).Children(func() {
		lobeTextInput(&path).Label(label).Placeholder(label).Style(mygostyle.MinWidth(0), mygostyle.Grow(1)).Disabled(a.nodeActionBusy()).OnChange(viewAction(func() {
			n.setSourcePath(path)
		}))
		toolIcon(choose, "folder-open").Disabled(a.nodeActionBusy()).OnClick(viewAction(func() {
			a.runEdit(choose, func(context.Context) (func(), error) {
				paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: choose})
				if err != nil || len(paths) == 0 {
					return nil, err
				}
				return func() { n.setSourcePath(paths[0]) }, nil
			})
		}))
	})
}

func (a *NativeApp) nodeInspector(n *flowNode, opts []option) {
	c := ui.Current()
	p := &a.production
	busy := a.nodeActionBusy()
	markStale := func() {
		p.markDownstreamStale([]string{n.ID}, locales.NodeStaleUpstreamChanged())
	}
	// Custom node display name (inline editable for every node kind)
	designField(locales.NodeName(), func() ui.Element {
		return lobeTextInput(&n.Name).Label(locales.NodeName()).Placeholder(kindLabel(n.Kind)).Disabled(busy)
	})
	// Versioned Take switcher (OpenTV v1/v2 take history)
	if len(n.Takes) > 0 {
		ui.Column().Style(mygostyle.Gap(em(6))).Children(func() {
			ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(em(6))).Children(func() {
				muted(locales.NodeTakes()).Style(mygostyle.FontSize(em(captionSize)), mygostyle.Grow(1))
				metaPill(fmt.Sprintf("v%d / %d", n.ActiveTake+1, len(n.Takes)), pillAccent)
			})
			ui.Row().Style(mygostyle.Wrap(true), mygostyle.Gap(em(4))).Children(func() {
				for idx, tk := range n.Takes {
					active := idx == n.ActiveTake
					btn := lobeQuietButton(tk.ID).Style(mygostyle.MinHeight(em(22)), mygostyle.Height(em(22)), mygostyle.Padding(0, em(8)), mygostyle.Font(monoFont), mygostyle.FontSize(em(11))).Tooltip(tk.CreatedAt + " " + tk.Model).
						OnClick(viewAction(func() { p.selectNodeTake(n.ID, idx) }))
					if active {
						btn.Style(mygostyle.Background(studioColors().selected)).Style(mygostyle.TextColor(navigationInk(c.Theme())))
					}
				}
			})
		})
	}
	// Per-node quick actions: Run this node, Run from here, A/B branch, Duplicate.
	// Use flex column-wrap / compact short buttons so labels never elide at 256 DIP.
	if n.Kind != "media" && n.Kind != "subtitles" {
		ui.Row().Style(mygostyle.Gap(em(6))).Children(func() {
			runLabel := locales.NodeRunSingle()
			if n.Stale {
				runLabel = locales.NodeRegenerate()
			}
			iconButton(runLabel, "play").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(em(28)), mygostyle.Height(em(28)), mygostyle.Padding(0, em(8))).Disabled(busy).OnClick(viewAction(func() {
				a.openRunReview([]string{n.ID}, locales.NodeRunSingle())
			}))
			iconButton(locales.NodeRunFromHere(), "fast-forward").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(em(28)), mygostyle.Height(em(28)), mygostyle.Padding(0, em(8))).Disabled(busy).OnClick(viewAction(func() {
				targets := append([]string{n.ID}, p.graph.findDownstreamIDs([]string{n.ID})...)
				a.openRunReview(targets, locales.NodeRunFromHere())
			}))
		})
		ui.Row().Style(mygostyle.Gap(em(6))).Children(func() {
			lobeQuietButton(locales.NodeBranchAB()).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(em(26)), mygostyle.Height(em(26)), mygostyle.Padding(0, em(8))).Disabled(busy).OnClick(viewAction(func() {
				p.branchNodeAB(n.ID)
			}))
			lobeQuietButton(locales.NodeDuplicate()).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.MinHeight(em(26)), mygostyle.Height(em(26)), mygostyle.Padding(0, em(8))).Disabled(busy).OnClick(viewAction(func() {
				p.duplicateNodes([]string{n.ID})
			}))
		})
	}
	if errText := a.nodeErrors[n.ID]; errText != "" {
		ui.Text(errText).Style(mygostyle.FontSize(em(captionSize)), mygostyle.TextColor(mygostyle.Palette.Danger))
	}
	switch n.Kind {
	case "text", "script", "director":
		designField(locales.NodePrompt(), func() ui.Element {
			return lobeTextArea(&n.Text).Style(mygostyle.Height(em(112))).Label(locales.NodePrompt()).Placeholder(locales.NodePromptHint()).Disabled(busy).OnChange(viewAction(markStale))
		})
		if n.Kind == "director" || n.Kind == "script" {
			designField(locales.NodeStylePreset(), func() ui.Element {
				return lobeTextInput(&n.Style).Label(locales.NodeStylePreset()).Placeholder("9:16 cyberpunk, 35mm film...").Disabled(busy).OnChange(viewAction(markStale))
			})
			names := strings.Split(locales.StudioAspects(), "|")
			aspects := []option{{"", names[0]}}
			for i, id := range sequenceAspects {
				aspects = append(aspects, option{id, id + " · " + names[i+1]})
			}
			designField(locales.StudioAspect(), func() ui.Element {
				return idSelect(&n.Aspect, aspects).Label(locales.StudioAspect()).Disabled(busy).OnChange(viewAction(markStale))
			})
		}
		providerOpts := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
		designField(locales.OneBotProvider(), func() ui.Element {
			return idSelect(&n.Provider, providerOpts).Label(locales.OneBotProvider()).Disabled(busy).OnChange(viewAction(func() {
				n.Model = ""
				markStale()
			}))
		})
		effProvider := n.Provider
		if effProvider == "" {
			effProvider = a.settings.ActiveProvider
		}
		designField(locales.OneBotModel(), func() ui.Element {
			return idSelect(&n.Model, a.keptModelOptions(effProvider, n.Model), locales.TranslationModelPlaceholder()).Label(locales.OneBotModel()).Disabled(busy).OnChange(viewAction(markStale))
		})
		designField(locales.NodeSystemPrompt(), func() ui.Element {
			return lobeTextArea(&n.System).Style(mygostyle.Height(em(64))).Label(locales.NodeSystemPrompt()).Placeholder(locales.NodeSystemPromptHint()).Disabled(busy).OnChange(viewAction(markStale))
		})
		if len(n.Shots) > 0 {
			ui.Column().Style(mygostyle.Gap(em(6))).Children(func() {
				ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(em(6))).Children(func() {
					muted(locales.NodeStoryboardShots(len(n.Shots))).Style(mygostyle.FontSize(em(captionSize)), mygostyle.Grow(1))
					lobeButton(locales.NodeExpandShots()).Style(mygostyle.MinHeight(em(26)), mygostyle.Height(em(26))).Disabled(busy).OnClick(viewAction(func() {
						p.expandDirectorShots(n.ID, a.speechModels.preferred)
					}))
				})
				for si, sh := range n.Shots {
					if si >= 6 {
						break
					}
					elidedText(fmt.Sprintf("#%d %s · %ds", si+1, sh.Title, sh.DurationSec)).Style(mygostyle.FontSize(em(captionSize)), mygostyle.TextColor(mygostyle.Palette.TextMuted))
				}
			})
		}
		if strings.TrimSpace(n.OutputText) != "" {
			designField(locales.NodeOutputPreview(), func() ui.Element {
				return ui.Text(clipOneBotPreview(n.OutputText, 360)).Style(mygostyle.FontSize(em(captionSize)), mygostyle.TextColor(mygostyle.Palette.TextMuted))
			})
		}
	case "image":
		designField(locales.NodePrompt(), func() ui.Element {
			return lobeTextArea(&n.Text).Style(mygostyle.Height(em(92))).Label(locales.NodePrompt()).Placeholder(locales.NodeImagePromptHint()).Disabled(busy).OnChange(viewAction(markStale))
		})
		designField(locales.NodeStylePreset(), func() ui.Element {
			return lobeTextInput(&n.Style).Label(locales.NodeStylePreset()).Placeholder("cinematic lighting, 35mm...").Disabled(busy).OnChange(viewAction(markStale))
		})
		names := strings.Split(locales.StudioAspects(), "|")
		aspects := []option{{"16:9", "16:9 · " + names[1]}, {"9:16", "9:16 · " + names[2]}, {"1:1", "1:1 · " + names[3]}, {"4:3", "4:3 · " + names[4]}}
		if n.Aspect == "" {
			n.Aspect = "16:9"
		}
		designField(locales.StudioAspect(), func() ui.Element {
			return idSelect(&n.Aspect, aspects).Label(locales.StudioAspect()).Disabled(busy).OnChange(viewAction(markStale))
		})
		providerOpts := append([]option{{"", locales.OneBotFollowTranslation()}}, a.providerOptions()...)
		designField(locales.StudioCoverImageProvider(), func() ui.Element {
			return idSelect(&n.Provider, providerOpts).Label(locales.StudioCoverImageProvider()).Disabled(busy).OnChange(viewAction(func() {
				n.Model = ""
				markStale()
			}))
		})
		effProv := n.Provider
		if effProv == "" {
			effProv = a.settings.ImageProvider
		}
		designField(locales.StudioCoverImageModel(), func() ui.Element {
			return idSelect(&n.Model, a.keptModelOptions(effProv, n.Model), locales.TranslationModelPlaceholder()).Label(locales.StudioCoverImageModel()).Disabled(busy).OnChange(viewAction(markStale))
		})
		a.studioPath(n)
	case "sequence":
		muted(fmt.Sprintf("%s   %d", locales.StudioClip(), len(n.Clips)))
		for i, id := range n.Inputs {
			ui.Row().Key(i).Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(em(8))).Children(func() {
				muted(fmt.Sprintf("%02d", i+1))
				if id == "" {
					ui.Text(locales.StudioConnect()).Style(mygostyle.TextColor(mygostyle.Palette.Danger))
				} else {
					elidedText(a.inputName(id))
				}
			})
		}
		iconButton(locales.StudioCut(), "clapperboard").OnClick(viewAction(func() {
			if p.sequence != n.ID {
				p.sequence = n.ID
				p.restoreTimeline(n)
				p.undo, p.redo = nil, nil
				w, _ := a.workspaceSize()
				p.edit.Fit(w-em(160), p.end())
			}
			a.studioPage = 1
		}))
		return
	case "media", "subtitles":
		a.studioPath(n)
		if n.Kind == "subtitles" {
			lobeButton(locales.StudioTrack()).Disabled(busy || len(a.activeDocument().Cues) == 0).OnClick(viewAction(func() { n.Path = ""; markStale() }))
			if n.Path == "" {
				muted(fmt.Sprintf("%s  %d", locales.StudioTrack(), len(a.activeDocument().Cues)))
			}
		}
		return
	case "speak", "dub":
		if n.Kind == "speak" {
			lobeTextArea(&n.Text).Style(mygostyle.Height(em(128))).Label(locales.StudioText()).Placeholder(locales.StudioText()).Disabled(busy).OnChange(viewAction(markStale))
		}
		a.speechControls(n)
	case "translate", "transcribe":
		lobeTextInput(&n.Language).Placeholder(locales.StudioLanguage()).Label(locales.StudioLanguage()).Disabled(busy).OnChange(viewAction(markStale))
	case "compose":
		lobeSelect(&n.Mode, []string{"soft", "hard"}).Disabled(busy).OnChange(viewAction(markStale))
	case "overlay":
		for i, v := range []*int{&n.Width, &n.X, &n.Y} {
			label := []string{locales.StudioWidth(), "X", "Y"}[i]
			x := float64(*v)
			muted(label)
			lobeNumberInput(&x, 0, 16384, 2, busy, func() { *v = int(x); markStale() }).Label(label)
		}
	}
	muted(locales.StudioInputs())
	for i, id := range n.Inputs {
		ui.Row().Key(i).Style(mygostyle.Gap(em(8)), mygostyle.Align(mygostyle.Center)).Children(func() {
			lobeQuietButton(a.inputName(id)).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Justify(mygostyle.Start)).OnClick(viewAction(func() { p.selectNode(id); a.studioPage = 3 }))
			if n.Kind == "mix" && len(n.Gains) == len(n.Inputs) {
				lobeNumberInput(&n.Gains[i], 0, 16, .1, busy).Label(locales.StudioGain())
			}
			lobeButton(locales.StudioRemove()).Disabled(busy || len(n.Spans) > 0).OnClick(viewAction(func() {
				p.pushGraphUndo(locales.NodeDisconnect())
				if len(n.Gains) == len(n.Inputs) {
					n.Gains = slices.Delete(n.Gains, i, i+1)
				}
				if n.Kind == "mix" || n.Kind == "edit" {
					n.Inputs = slices.Delete(n.Inputs, i, i+1)
				} else {
					n.Inputs[i] = ""
				}
				markStale()
			}))
		})
	}
	ui.Row().Style(mygostyle.Gap(em(8))).Children(func() {
		idSelect(&p.input, opts).Label(locales.StudioInputs()).Style(mygostyle.Grow(1)).Disabled(busy)
		lobeButton(locales.StudioConnect()).Disabled(busy || p.input == "" || p.input == n.ID).OnClick(viewAction(func() {
			p.pushGraphUndo(locales.StudioConnect())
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
			markStale()
		}))
	})
	if n.Kind != "edit" {
		return
	}
	muted(locales.StudioRange())
	var total int64
	for _, r := range n.Spans {
		total += max(0, r.End-r.Start)
	}
	if total > 0 {
		ui.Row().Style(mygostyle.Height(em(32))).Children(func() {
			for i, r := range n.Spans {
				if r.End <= r.Start {
					continue
				}
				lobeButton(fmt.Sprint(i+1)).Style(mygostyle.MinWidth(0), mygostyle.Width(mygostyle.Percent(100*float32(r.End-r.Start)/float32(total)))).Tooltip(srtClock(r.Start) + " - " + srtClock(r.End)).Disabled(busy || i == 0).OnClick(viewAction(func() {
					n.Spans[i-1], n.Spans[i] = n.Spans[i], n.Spans[i-1]
					markStale()
				}))
			}
		})
		muted(locales.StudioMoveEarlier())
	}
	for i := range n.Spans {
		r := &n.Spans[i]
		ui.Column().Key(i).Style(mygostyle.Gap(em(4))).Children(func() {
			if r.Source >= 0 && r.Source < len(n.Inputs) {
				muted(n.Inputs[r.Source])
			}
			ui.Row().Style(mygostyle.Gap(em(8))).Children(func() {
				start, end := float64(r.Start), float64(r.End)
				lobeNumberInput(&start, 0, 1e9, 100, busy, func() { r.Start = int64(start); markStale() }).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
				lobeNumberInput(&end, 0, 1e9, 100, busy, func() { r.End = int64(end); markStale() }).Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
				lobeQuietButton(locales.StudioRemove()).Disabled(busy).OnClick(viewAction(func() { n.Spans = slices.Delete(n.Spans, i, i+1); markStale() }))
			})
		})
	}
	for i, id := range n.Inputs {
		lobeButton(locales.StudioAddRange() + "  " + id).Disabled(busy).OnClick(viewAction(func() { n.Spans = append(n.Spans, flowSpan{Source: i, End: 1000}); markStale() }))
	}
}

func (a *NativeApp) openRunReview(targets []string, title string) {
	if len(targets) == 0 {
		return
	}
	rows, needsPaid := a.buildPreflightRows(targets)
	a.production.runReview = runReviewState{
		open:      true,
		title:     title,
		targets:   slices.Clone(targets),
		rows:      rows,
		needsPaid: needsPaid,
		execute:   true,
	}
}

func (a *NativeApp) executeProduction(execute bool) {
	p := &a.production
	targets := p.graph.Targets
	if a.timelineWorkspace() {
		targets = []string{p.sequence}
	}
	if a.studioPage == 2 {
		targets = []string{p.voiceNode}
	}
	a.executeProductionTargets(targets, execute, p.paid)
	p.paid = false
}

func (p *productionState) populateReusableInputs(in *workflowInput) {
	if in == nil || len(p.files) == 0 {
		return
	}
	in.reuseFiles = map[string]string{}
	in.reuseTexts = map[string]string{}
	in.reuseShots = map[string][]scriptShot{}
	for _, n := range in.Nodes {
		if !canReuseNode(n, p.files, in.Targets) {
			continue
		}
		in.reuseFiles[n.ID] = p.files[n.ID]
		if n.OutputText != "" {
			in.reuseTexts[n.ID] = n.OutputText
		}
		if len(n.Shots) > 0 {
			in.reuseShots[n.ID] = slices.Clone(n.Shots)
		}
	}
}

func (a *NativeApp) executeProductionTargets(targets []string, execute, allowExternal bool) {
	if len(targets) == 0 || !a.commitEdit(true) {
		return
	}
	useVoiceSlot := a.studioPage == 2
	if useVoiceSlot {
		if a.voiceActionBusy() {
			return
		}
	} else if a.nodeActionBusy() {
		return
	}
	p := &a.production
	in := p.snapshotGraph()
	in.Targets = slices.Clone(targets)
	in.Execute, in.AllowTranslation = execute, allowExternal
	p.populateReusableInputs(&in)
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
	if a.nodeErrors == nil {
		a.nodeErrors = map[string]string{}
	}
	for _, id := range targets {
		delete(a.nodeErrors, id)
	}
	if a.nodeRunningIDs == nil {
		a.nodeRunningIDs = map[string]bool{}
	}
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	started := time.Now()
	runner := a.runNodes
	if useVoiceSlot {
		runner = a.runVoice
	}
	runner(locales.StudioRun(), func(ctx context.Context) (func(), error) {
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
		_, res, err := s.runWorkflowObserved(ctx, nil, in, func(id, stage string) {
			a.dispatchUI(func() {
				if a.nodeRunningIDs == nil {
					a.nodeRunningIDs = map[string]bool{}
				}
				if a.nodeErrors == nil {
					a.nodeErrors = map[string]string{}
				}
				switch {
				case stage == "running":
					a.nodeRunningIDs[id] = true
					delete(a.nodeErrors, id)
				case stage == "done":
					delete(a.nodeRunningIDs, id)
					delete(a.nodeErrors, id)
				case strings.HasPrefix(stage, "error:"):
					delete(a.nodeRunningIDs, id)
					a.nodeErrors[id] = strings.TrimPrefix(stage, "error:")
				}
			})
		})
		if err != nil {
			return nil, err
		}
		infos := map[string]media.Info{}
		if execute {
			for _, id := range res.Order {
				path := res.Files[id]
				if ext := filepath.Ext(path); ext == ".mp4" || ext == ".wav" || ext == ".mov" {
					info, e := media.Probe(ctx, s.probePath(), path)
					if e != nil {
						return nil, e
					}
					infos[id] = info
				}
			}
		}
		elapsedMs := time.Since(started).Milliseconds()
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
				reusedSet := map[string]bool{}
				for _, id := range res.Reused {
					reusedSet[id] = true
				}
				for _, n := range in.Nodes {
					if reusedSet[n.ID] {
						continue
					}
					path := res.Files[n.ID]
					txt := res.Texts[n.ID]
					shots := res.Shots[n.ID]
					if n.Kind != "media" && n.Kind != "subtitles" && (path != "" || txt != "" || len(shots) > 0) {
						if path != "" {
							p.files[n.ID] = path
						}
						p.recordNodeTake(n.ID, n.Model, n.Text, path, txt, shots, elapsedMs)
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
	a.runNodes(locales.StudioNodes(), func(ctx context.Context) (func(), error) {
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
			p.closeProjectPreview()
			a.clearProxyError()
			a.clearError("timeline-preview", "monitor", "replace-media", "checkpoint", "compound")
			*p = productionState{graph: in, selected: in.Targets[0], kind: "media", revision: rev}
			a.sound.clearProject()
			p.selectNode(in.Targets[0])
			a.studioPage = 3
			a.refreshWorkspaceSounds()
		}, nil
	})
}
