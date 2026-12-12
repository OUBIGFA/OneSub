package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type productionState struct {
	graph                 workflowInput
	selected, kind, input string
	revision              int64
	paid                  bool
}

var nodeKinds = []string{"media", "subtitles", "transcribe", "translate", "edit", "autocut", "project", "speak", "dub", "mix", "soundtrack", "compose", "story", "overlay"}

func kindLabel(kind string) string {
	if i := slices.Index(nodeKinds, kind); i >= 0 {
		return strings.Split(locales.StudioKinds(), "|")[i]
	}
	return kind
}

func (p *productionState) selectNode(id string) {
	p.selected = id
	p.input = ""
}

func (p *productionState) add(kind string) {
	for i := 1; ; i++ {
		id := fmt.Sprintf("%s%d", kind, i)
		if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.ID == id }) {
			continue
		}
		p.graph.Nodes = append(p.graph.Nodes, flowNode{ID: id, Kind: kind})
		p.selectNode(id)
		p.graph.Targets = []string{id}
		return
	}
}

// The starter graph shares subtitle timing between the cut and the dub.
// It stays a draft until an output is requested; standalone narration needs no video.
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
		{ID: "video", Kind: "media", Path: a.mediaPath},
		{ID: "lines", Kind: "subtitles"},
		{ID: "cut", Kind: "autocut", Inputs: []string{"video", "lines"}},
		{ID: "timed", Kind: "project", Inputs: []string{"lines", "cut"}},
		{ID: "dub", Kind: "dub", Inputs: []string{"timed"}},
		{ID: "film", Kind: "soundtrack", Inputs: []string{"cut", "dub"}},
		{ID: "script", Kind: "speak"},
	}
	p.graph.Targets = []string{"film"}
	p.selectNode("cut")
}

func (a *NativeApp) productionView(c *ui.Context, look studio) {
	a.initProduction()
	p := &a.production
	opts := []option{}
	visible := false
	for _, n := range p.graph.Nodes {
		if n.ID == p.selected && pageKind(a.studioPage, n.Kind) {
			visible = true
		}
		opts = append(opts, option{n.ID, kindLabel(n.Kind) + "  " + n.ID})
	}
	if !visible && a.studioPage != 4 {
		for _, n := range p.graph.Nodes {
			if pageKind(a.studioPage, n.Kind) {
				p.selectNode(n.ID)
				break
			}
		}
	}
	ui.Row(c).Height(em(c, toolbarSize)).Padding(0, em(c, 16)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		lobeButton(c, locales.StudioLoad()).Disabled(a.busy || a.store == nil).OnClick(func() { a.workflowFile("load") })
		lobeButton(c, locales.StudioSave()).Disabled(a.busy || a.store == nil).OnClick(func() { a.workflowFile("save") })
		lobeQuietButton(c, locales.StudioImport()).Disabled(a.busy).OnClick(func() { a.workflowFile("import") })
		lobeQuietButton(c, locales.StudioExport()).Disabled(a.busy).OnClick(func() { a.workflowFile("export") })
		ui.Box(c).Grow(1)
		lobeButton(c, locales.StudioCheck()).Disabled(a.busy).OnClick(func() { a.executeProduction(false) })
		lobePrimaryButton(c, locales.StudioRun()).Disabled(a.busy).OnClick(func() { a.executeProduction(true) })
	})
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Gap(em(c, 12)).Padding(em(c, 12)).Children(func() {
		if a.studioPage != 3 && a.studioPage != 4 {
			w, _ := c.Size()
			playerWidth := min(w*.42, max(w*.28, w-em(c, 720)))
			ui.Column(c).Width(playerWidth).Children(func() { a.playerViewAtWidth(c, playerWidth) })
		}
		if a.studioPage != 4 {
			ui.Column(c).Width(em(c, 228)).Background(look.panel).Padding(em(c, 12)).Gap(em(c, 8)).Children(func() {
				kinds := []option{}
				for _, k := range nodeKinds {
					if pageKind(a.studioPage, k) {
						kinds = append(kinds, option{k, kindLabel(k)})
					}
				}
				if !pageKind(a.studioPage, p.kind) {
					p.kind = kinds[0].ID
				}
				idSelect(c, &p.kind, kinds).Label(locales.StudioAdd()).Disabled(a.busy)
				lobeButton(c, locales.StudioAdd()).Disabled(a.busy).OnClick(func() { p.add(p.kind) })
				ui.Scroll(c.Key(a.studioPage)).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).Gap(em(c, 8)).Padding(0, em(c, 12), 0, 0).Children(func() {
						for _, n := range p.graph.Nodes {
							if !pageKind(a.studioPage, n.Kind) {
								continue
							}
							btn := lobeQuietButton
							if n.ID == p.selected {
								btn = lobeButton
							}
							btn(c.Key(n.ID), kindLabel(n.Kind)+"  "+n.ID).Disabled(a.busy).OnClick(func() { p.selectNode(n.ID); p.graph.Targets = []string{n.ID} })
						}
					})
				})
			})
		}
		ui.Scroll(c.Key(p.selected)).Grow(1).MinWidth(0).Background(look.panel).Children(func() {
			ui.Column(c).Padding(em(c, 20)).Gap(em(c, 12)).Children(func() {
				muted(c, locales.StudioTarget())
				idSelect(c, &p.graph.Targets[0], opts).Label(locales.StudioTarget()).Disabled(a.busy)
				a.studioPath(c, &p.graph.OutputDir, true)
				if slices.ContainsFunc(p.graph.Nodes, func(n flowNode) bool { return n.Kind == "translate" }) {
					lobeCheckbox(c, &p.paid, locales.StudioPaid()).Disabled(a.busy)
				}
				separator(c).Height(1)
				if a.studioPage == 4 {
					ui.Text(c, locales.StudioInputs()).FontWeight(600)
					for _, n := range p.graph.Nodes {
						ui.Row(c).Gap(em(c, 12)).AlignItems(ui.Center).Children(func() {
							lobeButton(c, kindLabel(n.Kind)).OnClick(func() { p.selectNode(n.ID); a.studioPage = 3 })
							elidedText(c, n.ID).Grow(1)
							elidedText(c, strings.Join(n.Inputs, ", ")).Grow(1)
						})
					}
					return
				}
				for i := range p.graph.Nodes {
					n := &p.graph.Nodes[i]
					if n.ID == p.selected && pageKind(a.studioPage, n.Kind) {
						a.nodeInspector(c, n, opts)
						return
					}
				}
			})
		})
	})
}

func pageKind(page int, k string) bool {
	switch page {
	case 1:
		return slices.Contains([]string{"media", "subtitles", "edit", "autocut", "project", "soundtrack", "compose", "story", "overlay"}, k)
	case 2:
		return slices.Contains([]string{"speak", "dub", "mix", "soundtrack"}, k)
	}
	return true
}

func (a *NativeApp) studioPath(c *ui.Context, path *string, folder bool) {
	label, choose := locales.StudioSource(), locales.StudioPick()
	if folder {
		label, choose = locales.StudioFolder(), locales.RecognitionChooseFolder()
	}
	ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
		lobeTextInput(c, path).Label(label).Placeholder(label).MinWidth(0).Grow(1).Disabled(a.busy)
		lobeButton(c, choose).Disabled(a.busy).OnClick(func() {
			a.run(choose, func(context.Context) (func(), error) {
				paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: choose, Directory: folder})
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
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Text(c, kindLabel(n.Kind)).FontWeight(600).Grow(1)
		lobeQuietButton(c, locales.StudioRemove()).Disabled(a.busy || len(opts) < 2 || slices.ContainsFunc(p.graph.Nodes, func(other flowNode) bool { return slices.Contains(other.Inputs, n.ID) })).OnClick(func() {
			id := n.ID
			p.graph.Nodes = slices.DeleteFunc(p.graph.Nodes, func(x flowNode) bool { return x.ID == id })
			p.selectNode(p.graph.Nodes[0].ID)
			p.graph.Targets = []string{p.selected}
		})
	})
	switch n.Kind {
	case "media", "subtitles":
		a.studioPath(c, &n.Path, false)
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
		muted(c, locales.StudioSpeaker())
		lobeTextInput(c, &n.Voice).Label(locales.StudioSpeaker()).Disabled(a.busy)
		rate := float64(n.Rate)
		muted(c, locales.StudioRate())
		lobeNumberInput(c, &rate, -10, 10, 1, a.busy, func() { n.Rate = int(rate) }).Label(locales.StudioRate())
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
	if a.studioPage == 3 {
		// Navigate both directions without duplicating the editable graph.
		ui.Row(c).Gap(em(c, 12)).Children(func() {
			for _, up := range []bool{true, false} {
				ui.Column(c.Key(up)).Grow(1).MinWidth(0).Gap(em(c, 4)).Children(func() {
					if up {
						muted(c, locales.StudioUpstream())
					} else {
						muted(c, locales.StudioDownstream())
					}
					for _, other := range p.graph.Nodes {
						if up && !slices.Contains(n.Inputs, other.ID) || !up && !slices.Contains(other.Inputs, n.ID) {
							continue
						}
						lobeButton(c, kindLabel(other.Kind)+"  "+other.ID).OnClick(func() { p.selectNode(other.ID) })
					}
				})
			}
		})
	}
	muted(c, locales.StudioInputs())
	for i, id := range n.Inputs {
		ui.Row(c.Key(i)).Gap(em(c, 8)).AlignItems(ui.Center).Children(func() {
			lobeQuietButton(c, id).OnClick(func() { p.selectNode(id); a.studioPage = 3 })
			if n.Kind == "mix" && len(n.Gains) == len(n.Inputs) {
				lobeNumberInput(c, &n.Gains[i], 0, 16, .1, a.busy).Label(locales.StudioGain())
			}
			lobeButton(c, locales.StudioRemove()).Disabled(a.busy || len(n.Spans) > 0).OnClick(func() {
				if len(n.Gains) == len(n.Inputs) {
					n.Gains = slices.Delete(n.Gains, i, i+1)
				}
				n.Inputs = slices.Delete(n.Inputs, i, i+1)
			})
		})
	}
	ui.Row(c).Gap(em(c, 8)).Children(func() {
		idSelect(c, &p.input, opts).Label(locales.StudioInputs()).Grow(1).Disabled(a.busy)
		lobeButton(c, locales.StudioConnect()).Disabled(a.busy || p.input == "" || p.input == n.ID).OnClick(func() {
			n.Inputs = append(n.Inputs, p.input)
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
	in := p.graph
	in.Nodes = slices.Clone(in.Nodes)
	in.Targets = slices.Clone(in.Targets)
	in.Execute, in.AllowTranslation = execute, p.paid
	p.paid = false
	doc := a.activeDocument()
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	a.run(locales.StudioRun(), func(ctx context.Context) (func(), error) {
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
		return func() {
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
	graph, rev := p.graph, p.revision
	graph.Targets = slices.Clone(graph.Targets)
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
		if len(in.Targets) == 0 || len(in.Nodes) == 0 || len(in.Nodes) > 512 {
			return nil, errors.New("invalid workflow")
		}
		in.Execute, in.AllowTranslation = false, false
		return func() {
			*p = productionState{graph: in, selected: in.Targets[0], kind: "media", revision: rev}
			a.studioPage = 3
		}, nil
	})
}
