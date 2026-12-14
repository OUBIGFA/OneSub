package main

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitlerender"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
)

// The timeline's lanes, top to bottom: the workbench's subtitles as they
// follow the cut, titles, then the media tracks of the sequence (V2, V1,
// A1, A2). A media clip's lane is its sequence track plus laneMedia.
const (
	laneCaption = 0
	laneTitle   = 1
	laneMedia   = 2
	laneCount   = 6

	inputCaption = -1
	inputTitle   = -2 // a title clip's Input is inputTitle minus its index
)

func isTitle(cl timeline.Clip) bool   { return cl.Input <= inputTitle }
func isCaption(cl timeline.Clip) bool { return cl.Input == inputCaption }
func titleIndex(cl timeline.Clip) int { return inputTitle - cl.Input }

// sequenceEdit is one undo step of a timeline: its clips and its titles.
type sequenceEdit struct {
	clips  []sequenceClip
	titles []sequenceTitle
}

// Extract the same half-open interval from every track. A crossing clip
// needs two different source offsets; a title can simply stay on screen.
func (p *productionState) ripple(start, end time.Duration) {
	if start >= end {
		return
	}
	out := make([]timeline.Clip, 0, len(p.clips))
	for _, cl := range p.clips {
		switch {
		case isCaption(cl):
			continue // projected again from V1
		case cl.End() <= start:
			out = append(out, cl)
		case cl.Start >= end:
			cl.Start -= end - start
			out = append(out, cl)
		case isTitle(cl):
			cl.Length -= min(end, cl.End()) - max(start, cl.Start)
			cl.Start = min(start, cl.Start)
			if cl.Length > 0 {
				out = append(out, cl)
			}
		default:
			if cl.Start < start {
				left := cl
				left.Length = start - cl.Start
				out = append(out, left)
			}
			if cl.End() > end {
				cl.In += end - cl.Start
				cl.Length = cl.End() - end
				cl.Start = start
				out = append(out, cl)
			}
		}
	}
	p.clips = out
	p.edit.Select(-1)
	p.playhead = min(start, p.end())
	p.edit.Reveal(p.playhead)
	if p.program != nil {
		p.program.Pause()
	}
	p.commitSequence()
}

func (p *productionState) joinTarget(i int) int {
	left := p.clips[i]
	for j, right := range p.clips {
		if right.Track == left.Track && right.Input == left.Input && right.Start == left.End() &&
			right.In == left.In+left.Length && right.Gain == left.Gain {
			return j
		}
	}
	return -1
}

func (p *productionState) join(i, next int) {
	p.clips[i].Length += p.clips[next].Length
	p.clips = slices.Delete(p.clips, next, next+1)
	if next < i {
		i--
	}
	p.edit.Select(i)
	p.commitSequence()
}

// timelineCaptions are the workbench's output subtitles moved with the V1
// clips of the workbench's media: what the caption lane shows, the monitor
// draws and the export burns.
func (a *NativeApp) timelineCaptions() []subtitle.Cue {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || n.Captions == nil || a.snapshot == nil {
		return nil
	}
	source := a.captionSource(n)
	if source < 0 {
		return nil
	}
	return captionCues(a.captionDocument().Cues, n.Clips, source)
}

// captionSource is the input of the sequence that plays the workbench's
// media, whose clock the subtitles follow, or -1.
func (a *NativeApp) captionSource(n *flowNode) int {
	for i, id := range n.Inputs {
		if m := a.production.node(id); m != nil && m.Kind == "media" && (m.Path == a.mediaPath && a.mediaPath != "" || m.ID == "video" && m.Path == "") {
			return i
		}
	}
	return -1
}

// captionDocument is the subtitle content the workbench outputs: original,
// translation or both, as chosen in its subtitle style.
func (a *NativeApp) captionDocument() subtitle.Document {
	options := a.settings.SubtitleOutput
	options.SkipMissing = true
	doc := a.snapshot.OutputDocument(options)
	if selected, err := subtitle.SelectOutput(doc, options); err == nil {
		return selected
	}
	return a.activeDocument()
}

func (a *NativeApp) captionClips(cues []subtitle.Cue) []timeline.Clip {
	clips := make([]timeline.Clip, 0, len(cues))
	for _, c := range cues {
		clips = append(clips, timeline.Clip{Input: inputCaption, Track: laneCaption, Name: strings.Join(strings.Fields(c.Text), " "), Start: time.Duration(c.StartMs) * time.Millisecond, Length: time.Duration(c.EndMs-c.StartMs) * time.Millisecond})
	}
	return clips
}

// addTitle puts a title of the chosen preset at the playhead, three
// seconds long, and chooses it so its text can be typed at once.
func (a *NativeApp) addTitle(preset int) {
	p := &a.production
	if p.node(p.sequence) == nil {
		return
	}
	start := p.playhead
	length := 3 * time.Second
	for _, cl := range p.clips {
		if isTitle(cl) && cl.Start < start+length && start < cl.End() {
			start = cl.End()
		}
	}
	p.titles = append(p.titles, sequenceTitle{Text: locales.StudioTitleSample(), Preset: titlePresets[preset].id})
	p.clips = append(p.clips, timeline.Clip{Input: inputTitle - (len(p.titles) - 1), Track: laneTitle, Name: locales.StudioTitleSample(), Start: start, Length: length})
	p.edit.Select(len(p.clips) - 1)
	p.commitSequence()
}

// splitTitles gives each half of a split title its own text entry.
func (p *productionState) splitTitles() {
	seen := map[int]bool{}
	for i := range p.clips {
		cl := &p.clips[i]
		if !isTitle(*cl) {
			continue
		}
		if k := titleIndex(*cl); seen[k] && k < len(p.titles) {
			p.titles = append(p.titles, p.titles[k])
			cl.Input = inputTitle - (len(p.titles) - 1)
		}
		seen[titleIndex(*cl)] = true
	}
}

// removeSilence keeps only where the timeline's source speaks, as one
// undo step. It applies to the continuous original pair a new timeline
// starts with, the same rough cut the subtitle-based cut makes.
func (a *NativeApp) removeSilence() {
	p := &a.production
	m := p.cutSource()
	if m == nil {
		return
	}
	ff, path, length := a.ffmpeg, m.path, time.Duration(m.length)*time.Millisecond
	a.run(locales.StudioRemoveSilence(), func(ctx context.Context) (func(), error) {
		spans, err := speechRanges(ctx, ff, path, length)
		if err != nil {
			return nil, err
		}
		return func() {
			if cut := p.cutTo(spans); len(cut) > 0 {
				p.applyCut(cut)
			}
		}, nil
	})
}

// cutSource is the source of a timeline that holds one continuous
// original pair (and titles), the only shape a rough cut rewrites.
func (p *productionState) cutSource() *studioAsset {
	if !p.cutShape() {
		return nil
	}
	for _, c := range p.clips {
		if c.Input >= 0 {
			return p.source(c.Input)
		}
	}
	return nil
}

func (p *productionState) cutShape() bool {
	var media []timeline.Clip
	for _, c := range p.clips {
		if c.Input >= 0 {
			media = append(media, c)
		}
	}
	if len(media) == 0 || len(media) > 2 || media[0].Track != laneMedia+1 {
		return false
	}
	first := media[0]
	for i, c := range media {
		if c.Input != first.Input || c.Start != 0 || c.In != 0 || c.Length != first.Length || c.Track != laneMedia+1+i {
			return false
		}
	}
	return true
}

// cutTo lays the kept source ranges end to end on the original pair's
// tracks. Titles keep their place.
func (p *productionState) cutTo(spans []flowSpan) []timeline.Clip {
	if !p.cutShape() || len(spans) == 0 {
		return nil
	}
	var pair, rest []timeline.Clip
	for _, c := range p.clips {
		if c.Input >= 0 {
			pair = append(pair, c)
		} else {
			rest = append(rest, c)
		}
	}
	var cut []timeline.Clip
	var offset time.Duration
	for _, span := range spans {
		if span.Start < 0 || span.End > pair[0].Length.Milliseconds() || span.End <= span.Start {
			return nil
		}
		d := time.Duration(span.End-span.Start) * time.Millisecond
		for _, c := range pair {
			c.Start, c.In, c.Length = offset, time.Duration(span.Start)*time.Millisecond, d
			cut = append(cut, c)
		}
		offset += d
	}
	if len(cut) > 4096 {
		return nil
	}
	return append(cut, rest...)
}

func (p *productionState) applyCut(cut []timeline.Clip) {
	p.clips = cut
	p.edit.Select(-1)
	p.playhead = 0
	p.commitSequence()
	p.edit.Fit(p.edit.Viewport, p.end())
}

// addMusic imports an audio file and places it on A2 from the playhead.
func (a *NativeApp) addMusic() {
	probe := a.probe
	a.run(locales.StudioMusic(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioMusic(), Filters: []mygo.FileFilter{{Name: locales.StudioAudio(), Extensions: []string{"mp3", "wav", "m4a", "aac", "flac", "ogg", "opus"}}}})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		info, err := media.Probe(ctx, probe, paths[0])
		if err != nil {
			return nil, err
		}
		return func() {
			id := a.studioAsset(paths[0], info)
			a.production.place(id, 2, a.production.playhead)
		}, nil
	})
}

// studioAsset finds or adds the media node of a file and records it.
func (a *NativeApp) studioAsset(path string, info media.Info) string {
	p := &a.production
	for _, n := range p.graph.Nodes {
		if n.Kind == "media" && n.Path == path {
			p.recordAsset(n.ID, path, info)
			return n.ID
		}
	}
	selected, targets := p.selected, p.graph.Targets
	p.add("media")
	id := p.selected
	p.node(id).Path = path
	p.selectNode(selected)
	p.graph.Targets = targets
	p.recordAsset(id, path, info)
	return id
}

// autoCaptions shows the workbench's subtitles on the timeline, or makes
// them first when the media has none yet.
func (a *NativeApp) autoCaptions() {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	if n.Captions == nil {
		n.Captions = &sequenceCaptions{}
	}
	if a.snapshot == nil || len(a.snapshot.Document.Cues) == 0 {
		a.recognize()
		return
	}
	// The subtitles exist: show where they are and how they are used.
	p.libraryTab = 3
}

// overlayFrame renders the titles and captions over the monitor's frame
// at t, with the same script the export burns.
func (a *NativeApp) overlayFrame(w, h int, t time.Duration) *ui.Bitmap {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil || a.ffmpeg == "" {
		return nil
	}
	captions := a.timelineCaptions()
	if len(n.Titles) == 0 && len(captions) == 0 {
		p.closeOverlay()
		return nil
	}
	style := a.currentStyle
	script := timelineASS(n.Titles, captions, style, w, h)
	if script != p.overlayScript {
		p.closeOverlay()
		r, err := subtitlerender.Open(context.Background(), filepath.Dir(a.ffmpeg), styles.Document{ASS: script, Style: style})
		if err != nil {
			a.showError("preview", err.Error())
			return nil
		}
		a.clearError("preview")
		p.overlay, p.overlayScript, p.overlayAt = r, script, -1
	}
	ms := t.Milliseconds()
	if ms != p.overlayAt || p.overlayBitmap == nil {
		img, changed, err := p.overlay.Render(ms, w, h)
		if err != nil {
			a.showError("preview", err.Error())
			return nil
		}
		if changed || p.overlayBitmap == nil {
			p.overlayBitmap = ui.NewBitmap(img)
		}
		p.overlayAt = ms
	}
	return p.overlayBitmap
}

func (p *productionState) closeOverlay() {
	if p.overlay != nil {
		go p.overlay.Close()
	}
	p.overlay, p.overlayScript, p.overlayBitmap = nil, "", nil
}

// sequenceMeta is the timeline's format in one line, as an editor's
// title bar shows it: 16:9 · 1920×1080 · 30 fps · 1:02.
func (a *NativeApp) sequenceMeta() string {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return ""
	}
	w, h := 0, 0
	if m := p.program; m != nil {
		w, h = m.sourceW, m.sourceH
	}
	w, h = sequenceFrame(n.Aspect, w, h)
	parts := []string{}
	if n.Aspect != "" {
		parts = append(parts, n.Aspect)
	}
	if w > 0 && h > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d", w, h))
	}
	parts = append(parts, fmt.Sprintf("%d fps", sequenceFPS(n.FPS)), timeline.Clock(p.end()))
	return strings.Join(parts, " · ")
}

// projectInspector is what the inspector shows with no clip chosen: the
// timeline's format first, then what it holds.
func (a *NativeApp) projectInspector(c *ui.Context) {
	p := &a.production
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	inspectorBlock(c, locales.StudioFormat(), nil, func() {
		// Five shapes do not fit one segmented row at an inspector's width,
		// so the aspect is a select naming each shape and its frame.
		names := strings.Split(locales.StudioAspects(), "|")
		aspects := []option{{"", names[0]}}
		for i, id := range sequenceAspects {
			w, h := sequenceFrame(id, 0, 0)
			aspects = append(aspects, option{id, fmt.Sprintf("%s  %s · %d×%d", id, names[i+1], w, h)})
		}
		designField(c, locales.StudioAspect(), func() ui.Element {
			return idSelect(c, &n.Aspect, aspects).Label(locales.StudioAspect()).Disabled(a.busy).OnChange(p.invalidateSequence)
		})
		rates := make([]string, len(sequenceRates))
		for i, r := range sequenceRates {
			rates[i] = strconv.Itoa(r)
		}
		rate := slices.Index(sequenceRates, sequenceFPS(n.FPS))
		inspectorChoice(c, locales.StudioFrameRate(), &rate, rates, a.busy, func() {
			n.FPS = sequenceRates[rate]
			p.invalidateSequence()
		})
	})
	inspectorBlock(c, locales.StudioContents(), nil, func() {
		media, titles := 0, 0
		for _, cl := range p.clips {
			switch {
			case cl.Input >= 0:
				media++
			case isTitle(cl):
				titles++
			}
		}
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioClip(), strconv.Itoa(media))
			inspectorRow(c, locales.StudioTitles(), strconv.Itoa(titles))
			inspectorRow(c, locales.StudioCaptionLines(), strconv.Itoa(len(a.timelineCaptions())))
			inspectorRow(c, locales.StudioLength(), timeline.Clock(p.end()))
		})
	})
}

// inspectorChoice is a labelled segmented choice on one inspector row.
func inspectorChoice(c *ui.Context, label string, value *int, options []string, disabled bool, changed func()) {
	ui.Column(c).Gap(em(c, 6)).Children(func() {
		muted(c, label).FontSize(em(c, captionSize))
		if segmentedFill(c, value, options...).Label(label).Disabled(disabled).Changed() {
			changed()
		}
	})
}

// titleInspector edits a chosen title: its text where it is read, then its
// preset and its time.
func (a *NativeApp) titleInspector(c *ui.Context, i int) {
	p := &a.production
	cl := &p.clips[i]
	k := titleIndex(*cl)
	if k < 0 || k >= len(p.titles) {
		return
	}
	t := &p.titles[k]
	// The inspector's header already names the clip a title.
	inspectorBlock(c, "", nil, func() {
		lobeTextArea(c, &t.Text).Height(em(c, 96)).Label(locales.StudioTitleText()).Placeholder(locales.StudioTitleText()).Disabled(a.busy).OnChange(func() {
			cl.Name = t.Text
			if strings.TrimSpace(t.Text) != "" {
				p.commitSequence()
			}
		})
		var names []option
		for _, preset := range titlePresets {
			names = append(names, option{preset.id, titlePresetName(preset.id)})
		}
		preset := titlePresets[max(0, titlePresetIndex(t.Preset))].id
		designField(c, locales.StudioTitlePreset(), func() ui.Element {
			return idSelect(c, &preset, names).Label(locales.StudioTitlePreset()).Disabled(a.busy).OnChange(func() {
				t.Preset = preset
				p.commitSequence()
			})
		})
		ui.Column(c).Gap(em(c, 2)).Children(func() {
			inspectorRow(c, locales.StudioSourceTime(), timeline.Clock(cl.Start))
			inspectorRow(c, locales.StudioLength(), timeline.Clock(cl.Length))
		})
		iconButton(c, locales.StudioRemove(), "trash-2").Disabled(a.busy).OnClick(func() { p.clips = slices.Delete(p.clips, i, i+1); p.edit.Select(-1) })
	})
}

func titlePresetName(id string) string {
	names := strings.Split(locales.StudioTitlePresets(), "|")
	return names[max(0, titlePresetIndex(id))]
}

func lookName(id string) string {
	names := strings.Split(locales.StudioLooks(), "|")
	return names[max(0, lookIndex(id))]
}

// editLibrary is the edit page's left panel, by what it adds: media,
// audio, titles, subtitles and the colour style, as an editor's library.
func (a *NativeApp) editLibrary(c *ui.Context, look studio) {
	p := &a.production
	tabs := strings.Split(locales.StudioLibraryTabs(), "|")
	ui.Row(c).Height(em(c, headerSize)).Shrink(0).PaddingX(em(c, 10)).Gap(em(c, 8)).AlignItems(ui.Center).InsetShadow(0, -1, 0, 0, look.hairline).Children(func() {
		lobeTabs(c, &p.libraryTab, tabs...).Label(locales.StudioLibrary()).MinWidth(0).Shrink(1)
	})
	switch p.libraryTab {
	case 0, 1:
		a.mediaBin(c, look, p.libraryTab == 1)
	case 2:
		a.titleLibrary(c, look)
	case 3:
		a.captionLibrary(c, look)
	default:
		a.lookLibrary(c, look)
	}
}

// libraryGrid lays cards two to a row when the panel has room.
func libraryGrid(c *ui.Context, body func()) {
	width, _ := c.Size()
	columns := []ui.Track{ui.Fr(1)}
	if width >= em(c, 296) {
		columns = append(columns, ui.Fr(1))
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Grid(c).ColumnTracks(columns...).Gap(em(c, 10)).Padding(em(c, 12), em(c, 12)+scrollbarLane(c), em(c, 12), em(c, 12)).Children(body)
	})
}

// libraryCard is a picked card: a 16:9 face and its name below. The ring
// of a chosen card is inset from its neighbours by the grid's gap.
func libraryCard(c *ui.Context, look studio, name string, chosen bool, face func()) ui.Element {
	t := c.Theme()
	card := ui.Column(c).Gap(em(c, 6)).Padding(em(c, 4)).Radius(em(c, 8)).MinWidth(0).Role(ui.RoleButton).Label(name).Focusable().Cursor(ui.CursorPointer)
	switch {
	case chosen:
		ring := ui.Hex("#FFFFFF")
		if !t.Dark {
			ring = t.Accent
		}
		card.Background(look.rowSelected).Border(2, ring)
	case card.Hovered():
		card.Background(t.SurfaceHover).Border(2, ui.Transparent)
	default:
		card.Border(2, ui.Transparent)
	}
	card.Children(func() {
		ui.Box(c).FillWidth().AspectRatio(16.0 / 9).Radius(em(c, 6)).Clip().Background(ui.RGB(0, 0, 0)).Children(face)
		elidedText(c, name).FontSize(em(c, captionSize)).MinWidth(0).Tooltip(name)
	})
	return card
}

func (a *NativeApp) titleLibrary(c *ui.Context, look studio) {
	p := &a.production
	libraryGrid(c, func() {
		for i, preset := range titlePresets {
			card := libraryCard(c.Key(preset.id), look, titlePresetName(preset.id), false, func() {
				ui.Column(c).Fill().Padding(em(c, 8)).Children(func() {
					align := []ui.Align{ui.Start, ui.Center, ui.End}[(preset.alignment-1)%3]
					vertical := []ui.Align{ui.End, ui.Center, ui.Start}[(preset.alignment-1)/3]
					ui.Column(c).Fill().AlignItems(align).Justify(vertical).Children(func() {
						sample := ui.Text(c, locales.StudioTitleSample()).FontSize(em(c, 6+float32(preset.size)/3)).TextColor(ui.Hex(preset.color)).SingleLine()
						if preset.bold {
							sample.FontWeight(700)
						}
						if preset.box {
							sample.Background(ui.RGB(0, 0, 0).Alpha(0.62)).Padding(em(c, 2), em(c, 6)).Radius(em(c, 3))
						}
					})
				})
			}).Tooltip(locales.StudioAddTitle())
			if card.Clicked() && !a.busy {
				a.addTitle(i)
			}
		}
	})
	_ = p
}

// captionLibrary is where the workbench's subtitles meet the timeline:
// whether they show and burn in, which content, and making them.
func (a *NativeApp) captionLibrary(c *ui.Context, look studio) {
	p := &a.production
	n := p.node(p.sequence)
	t := c.Theme()
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(em(c, 14), em(c, 14)+scrollbarLane(c), em(c, 14), em(c, 14)).Gap(em(c, 20)).Children(func() {
			if n == nil {
				return
			}
			count := 0
			if a.snapshot != nil {
				count = len(a.snapshot.Document.Cues)
			}
			ui.Column(c).Gap(em(c, 10)).Children(func() {
				ui.Row(c).Gap(em(c, 10)).AlignItems(ui.Center).Children(func() {
					icon(c, "subtitles").TextColor(t.TextMuted)
					ui.Text(c, locales.StudioWorkbenchSubtitles()).FontWeight(600).Grow(1).MinWidth(0)
					if count > 0 {
						metaPill(c, locales.StudioLinesCount(count), pillNeutral)
					}
				})
				if count == 0 {
					muted(c, locales.StudioNoSubtitles()).FontSize(em(c, captionSize)).Wrap()
				}
				show := n.Captions != nil
				if inlineSwitch(c, &show, locales.StudioShowCaptions()).Disabled(a.busy).Changed() {
					n.Captions = nil
					if show {
						n.Captions = &sequenceCaptions{}
					}
					p.invalidateSequence()
				}
			})
			if count > 0 && n.Captions != nil {
				a.outputFields(c, false)[0]()
			}
			ui.Column(c).Gap(em(c, 8)).Children(func() {
				label, glyph := locales.StudioAutoCaptions(), "subtitles"
				if count > 0 {
					label = locales.StudioEditSubtitles()
				}
				iconButton(c, label, glyph).FillWidth().Disabled(a.busy || count == 0 && a.mediaPath == "").OnClick(func() {
					if count > 0 {
						a.studioPage = 0
						return
					}
					a.autoCaptions()
				})
			})
		})
	})
}

// lookLibrary shows each colour style on a frame of the timeline's main
// source, so a card is what the timeline will look like.
func (a *NativeApp) lookLibrary(c *ui.Context, look studio) {
	p := &a.production
	n := p.node(p.sequence)
	var frame image.Image
	var frameKey string
	if m := p.cutPreview(); m != nil && len(m.images) > 0 {
		frame, frameKey = m.images[len(m.images)/3], m.path
	}
	libraryGrid(c, func() {
		for _, l := range looks {
			chosen := n != nil && n.Look == l.id
			card := libraryCard(c.Key("look"+l.id), look, lookName(l.id), chosen, func() {
				if frame == nil {
					ui.Column(c).Fill().Center().Children(func() { icon(c, "palette").TextColor(ui.RGB(160, 164, 176)) })
					return
				}
				ui.Image(c, p.lookThumb(frameKey, frame, l.id)).Fill().Fit(ui.Cover)
			})
			if card.Clicked() && n != nil && !a.busy {
				n.Look = l.id
				p.invalidateSequence()
			}
		}
	})
}

// cutPreview is the asset of the first V1 clip, for the style cards.
func (p *productionState) cutPreview() *studioAsset {
	for _, cl := range p.clips {
		if cl.Input >= 0 && cl.Track == laneMedia+1 {
			return p.source(cl.Input)
		}
	}
	for _, m := range p.assets {
		if len(m.images) > 0 {
			return m
		}
	}
	return nil
}

// lookThumb recolours a contact frame once per source and look.
func (p *productionState) lookThumb(key string, frame image.Image, id string) *ui.Bitmap {
	if p.lookThumbs == nil || p.lookThumbKey != key {
		p.lookThumbs, p.lookThumbKey = map[string]*ui.Bitmap{}, key
	}
	if b := p.lookThumbs[id]; b != nil {
		return b
	}
	b := ui.NewBitmap(lookedImage(frame, id))
	p.lookThumbs[id] = b
	return b
}

// projectName is what the open project is called: its name, else its
// media's file name.
func (a *NativeApp) projectName() string {
	if a.snapshot != nil && a.snapshot.Manifest.Name != "" {
		return a.snapshot.Manifest.Name
	}
	if a.mediaPath != "" {
		return strings.TrimSuffix(filepath.Base(a.mediaPath), filepath.Ext(a.mediaPath))
	}
	return locales.StudioUntitled()
}
