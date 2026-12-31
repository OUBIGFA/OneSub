package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
)

const (
	composeScopeWorkbench = iota
	composeScopeEdit
	composeScopeDeliver
)

// Compose choices are stored by ID in settings, so the dialog opens with the
// user's last mode and quality whatever language the labels are in.
func composeModes() []option {
	return []option{
		{"hard-mp4", locales.ComposeHardMp4()},
		{"hard-mkv", locales.ComposeHardMkv()},
		{"soft-mkv", locales.ComposeSoftMkv()},
		{"soft-mp4", locales.ComposeSoftMp4()},
	}
}

// H.264 exposes its fixed OpenH264 quantizers; AV1 and GPU use measured targets.
func composeQualities(encoder string) []option {
	labels := map[string]string{
		videoencoding.QualityNearLossless: locales.CompressQualityNearLossless(),
		videoencoding.QualityHigh:         locales.CompressQualityHigh(),
		videoencoding.QualityCompact:      locales.CompressQualityCompact(),
	}
	var options []option
	for _, id := range videoencoding.Qualities(encoder) {
		label := labels[id]
		if crf, fixed := videoencoding.H264CRF(id); fixed {
			label = fmt.Sprintf("QP %g", crf)
		}
		options = append(options, option{id, label})
	}
	return options
}

func composeEncoders() []option {
	labels := map[string]string{
		videoencoding.EncoderCPU:     locales.ComposeEncoderCpu(),
		videoencoding.EncoderCPUH264: locales.ComposeEncoderH264(),
		videoencoding.EncoderGPU:     locales.ComposeEncoderGpu(),
	}
	var options []option
	for _, id := range videoencoding.Encoders() {
		options = append(options, option{id, labels[id]})
	}
	return options
}

func composeResolutions() []option {
	return []option{
		{"original", locales.SizeExportOriginal()},
		{"2160", "2160p"},
		{"1080", "1080p"},
		{"720", "720p"},
		{"480", "480p"},
	}
}

func composeContainers() []option {
	return []option{
		{"mp4", "MP4"},
		{"mkv", "MKV"},
	}
}

// sequenceRender is one timeline export: the frozen graph and subtitles, and
// the output file with its encoding. The window and the command line share it.
type sequenceRender struct {
	in                     workflowInput
	seqID                  string
	captionText, trackText []subtitle.Cue
	rangeOnly, sample      bool
	output, sourceRef      string
	maxHeight              int
	quality, encoder       string
	size                   *media.SizeExportOptions
	loudness               *media.LoudnessOptions
	revision               int64
}

// renderSequence runs the timeline's inputs, then the unified export of the
// timeline itself; a .gif output is made from the finished video.
func (s mcpServer) renderSequence(ctx context.Context, r sequenceRender, progress func(media.ComposeProgress)) (media.ComposeReport, error) {
	var report media.ComposeReport
	if err := os.MkdirAll(s.tools.worker.Scratch, 0700); err != nil {
		return report, err
	}
	in := r.in
	cleanupSubs, err := materializeFrozenProductionSubtitles(s.tools.worker.Scratch, &in, r.captionText, r.trackText)
	if err != nil {
		return report, err
	}
	defer cleanupSubs()
	nodes, err := in.plan()
	if err != nil {
		return report, err
	}
	progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
	workDir, err := os.MkdirTemp(s.tools.worker.Scratch, "seq-export-")
	if err != nil {
		return report, err
	}
	defer os.RemoveAll(workDir)
	files := map[string]string{}
	texts := map[string]string{}
	maps := map[string][]flowSpan{}
	var targetNode flowNode
	for _, n := range nodes {
		if err = ctx.Err(); err != nil {
			return report, err
		}
		if n.ID == r.seqID {
			targetNode = n
			break
		}
		path, generatedText, _, spans, stepErr := s.executeWorkflowStep(ctx, workDir, n, in.Entities, files, texts, maps)
		if stepErr != nil {
			return report, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, stepErr)
		}
		files[n.ID] = path
		if generatedText != "" {
			texts[n.ID] = generatedText
		}
		if spans != nil {
			maps[n.ID] = spans
		}
	}
	if r.rangeOnly && targetNode.RangeOut > targetNode.RangeIn {
		targetNode = trimSequenceToRange(targetNode, targetNode.RangeIn, targetNode.RangeOut)
	}
	var inputPaths []string
	for _, id := range targetNode.Inputs {
		inputPaths = append(inputPaths, files[id])
	}
	filterMaxH := r.maxHeight
	if r.size != nil {
		filterMaxH = r.size.MaxHeight
	}
	filter, err := s.sequenceFilter(ctx, workDir, inputPaths, targetNode, false, filterMaxH)
	if err != nil {
		return report, apperr.Wrap(locales.ErrCompose(err.Error()), err)
	}
	mode := "hard"
	if r.size != nil {
		mode = "size"
	}
	gif := strings.EqualFold(filepath.Ext(r.output), ".gif")
	destination := r.output
	if gif {
		destination = filepath.Join(workDir, "timeline.mp4")
	}
	opts := media.ComposeOptions{Source: r.sourceRef, Destination: destination, Mode: mode, Quality: r.quality, Encoder: r.encoder, MaxHeight: r.maxHeight, Size: r.size, Filter: &filter, Loudness: r.loudness, Sample: r.sample, Revision: r.revision}
	report, err = media.Compose(ctx, s.tools.ffmpeg, s.probePath(), s.tools.worker.Scratch, opts, styles.Document{}, progress)
	if err != nil {
		return report, apperr.Wrap(locales.ErrCompose(err.Error()), err)
	}
	if gif {
		progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
		if err = videoToGIF(ctx, s.tools.ffmpeg, destination, r.output, r.maxHeight); err != nil {
			return report, apperr.Wrap(locales.ErrCompose(err.Error()), err)
		}
	}
	return report, nil
}

// The edit timeline can also export an animated GIF; other scopes keep
// their video containers even after a GIF export from the timeline.
func (a *NativeApp) composeContainerOptions() []option {
	if a.composeScope == composeScopeEdit {
		return append(composeContainers(), option{"gif", "GIF"})
	}
	return composeContainers()
}

func (a *NativeApp) composeContainerExt() string {
	switch {
	case strings.HasSuffix(a.settings.ComposeMode, "mkv"):
		return "mkv"
	case strings.HasSuffix(a.settings.ComposeMode, "gif") && a.composeScope == composeScopeEdit:
		return "gif"
	}
	return "mp4"
}

// gifHeight is a GIF's height when no resolution is chosen: GIF stores
// every frame in 256 colours, so a full-size one is very large.
const gifHeight = 480

// videoToGIF turns a finished export into a looping GIF at 15 frames a
// second with one palette for the whole clip, and publishes it whole.
func videoToGIF(ctx context.Context, ff, video, output string, maxHeight int) error {
	if maxHeight <= 0 {
		maxHeight = gifHeight
	}
	part := output + ".part.gif"
	filter := fmt.Sprintf("fps=15,scale=-2:'min(%d,ih)':flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5:diff_mode=rectangle", maxHeight)
	cmd := jobs.CommandContext(ctx, ff, "-nostdin", "-y", "-v", "error", "-i", video, "-an", "-filter_complex", filter, "-loop", "0", part)
	if err := jobs.Run(ctx, cmd, nil); err != nil {
		os.Remove(part)
		return err
	}
	if _, err := os.Lstat(output); err == nil {
		os.Remove(part)
		return os.ErrExist
	}
	return os.Rename(part, output)
}

func parseResolutionCap(choice string) (int, error) {
	if choice == "" || choice == "original" {
		return 0, nil
	}
	resolution, err := strconv.Atoi(choice)
	if err != nil || !media.ValidResolutionCap(resolution) || resolution == 0 {
		return 0, errors.New(locales.ErrSizeOptions())
	}
	return resolution, nil
}

func (a *NativeApp) sizeExportOptions() (*media.SizeExportOptions, error) {
	s := a.settings.SizeExport
	bytes, err := media.ParseSizeLimit(s.Value, s.Unit)
	if err != nil {
		return nil, err
	}
	resolution, err := parseResolutionCap(s.Resolution)
	if err != nil {
		return nil, err
	}
	if s.Format != "mp4" && s.Format != "mkv" {
		return nil, errors.New(locales.ErrSizeOptions())
	}
	if s.Codec != "h264" && s.Codec != "h265" {
		return nil, errors.New(locales.ErrSizeOptions())
	}
	if s.Audio != "copy" && s.Audio != "aac" && s.Audio != "none" {
		return nil, errors.New(locales.ErrSizeOptions())
	}
	if s.Subtitles != "copy" && s.Subtitles != "none" {
		return nil, errors.New(locales.ErrSizeOptions())
	}
	if _, ok := media.CompressPresetFor(s.Quality); !ok {
		return nil, errors.New(locales.ErrComposeQuality())
	}
	return &media.SizeExportOptions{
		TargetBytes: bytes,
		Codec:       s.Codec,
		MaxHeight:   resolution,
		Audio:       s.Audio,
		Subtitles:   s.Subtitles,
		Quality:     s.Quality,
	}, nil
}

func (a *NativeApp) composeDialogTitle() string {
	switch a.composeScope {
	case composeScopeEdit:
		return locales.StudioGenerate()
	case composeScopeDeliver:
		return locales.StudioExportTargets()
	default:
		return locales.ActionCompose()
	}
}

func (a *NativeApp) composePrimaryLabel() string {
	if a.composeScope == composeScopeWorkbench {
		return locales.ComposeStart()
	}
	return locales.SizeExportStart()
}

func (a *NativeApp) editExportPreflightError() error {
	p := &a.production
	seq := p.node(p.sequence)
	if seq == nil || len(seq.Clips) == 0 {
		return errors.New(locales.HintNeedsMedia())
	}
	check := *seq
	if a.settings.ComposeRangeOnly && seq.RangeOut > seq.RangeIn {
		check = trimSequenceToRange(check, seq.RangeIn, seq.RangeOut)
	}
	vCount, aCount := sequenceTrackCounts(&check)
	hasActiveVideo := false
	for _, cl := range check.Clips {
		if cl.Disabled || !isVideoTrackID(cl.Track) {
			continue
		}
		if !trackHidden(check.Tracks, trackIDToLane(cl.Track, vCount, aCount)) {
			hasActiveVideo = true
			break
		}
	}
	if !hasActiveVideo {
		return errors.New(locales.HintNeedsMedia())
	}
	return nil
}

func (a *NativeApp) deliverExportPreflightError() error {
	p := &a.production
	if len(p.graph.Targets) == 0 {
		return errors.New(locales.HintNeedsMedia())
	}
	nodes := map[string]flowNode{}
	for _, n := range p.graph.Nodes {
		nodes[n.ID] = n
	}
	hasWorkbenchCues := len(a.activeDocument().Cues) > 0
	visited := map[string]int{}
	var check func(id string) error
	check = func(id string) error {
		if visited[id] == 1 {
			return errors.New(locales.HintNeedsMedia())
		}
		if visited[id] == 2 {
			return nil
		}
		n, ok := nodes[id]
		if !ok {
			return errors.New(locales.HintNeedsMedia())
		}
		visited[id] = 1
		for _, dep := range n.Inputs {
			if dep == "" {
				return errors.New(locales.HintNeedsMedia())
			}
			if err := check(dep); err != nil {
				return err
			}
		}
		switch n.Kind {
		case "media":
			if strings.TrimSpace(n.Path) == "" {
				return errors.New(locales.HintNeedsMedia())
			}
		case "subtitles":
			if strings.TrimSpace(n.Path) == "" && !hasWorkbenchCues {
				return errors.New(locales.HintNeedsSubtitles())
			}
		case "sequence":
			vCount, aCount := sequenceTrackCounts(&n)
			hasActiveVideo := false
			for _, cl := range n.Clips {
				if !cl.Disabled && isVideoTrackID(cl.Track) && !trackHidden(n.Tracks, trackIDToLane(cl.Track, vCount, aCount)) {
					hasActiveVideo = true
					break
				}
			}
			if !hasActiveVideo {
				return errors.New(locales.HintNeedsMedia())
			}
		}
		visited[id] = 2
		return nil
	}
	for _, id := range p.graph.Targets {
		if err := check(id); err != nil {
			return err
		}
	}
	return nil
}

// Content, encoding and destination are separate decisions. Fixed geometry
// and an anchored action row keep sample/export actions in the same place.
func (a *NativeApp) composeView() {
	var outputErr error
	var issues []composeSubtitleIssue
	title := a.composeDialogTitle()
	startLabel := a.composePrimaryLabel()
	bySize := a.settings.ComposeBySize
	canSelectSubtitles := a.composeScope == composeScopeWorkbench && (a.snapshot == nil || a.hasSubtitleTracks())
	hasWorkbenchSubtitles := canSelectSubtitles && (a.snapshot == nil || len(a.snapshot.OutputDocument(a.settings.SubtitleOutput).Cues) > 0)
	fixedDialog(&a.composeOpen, title, 820, 0, func() {
		hard := strings.HasPrefix(a.settings.ComposeMode, "hard")
		modes := composeModes()
		encoders := composeEncoders()
		qualities := composeQualities(a.settings.ComposeEncoder)
		resolutions := composeResolutions()
		if hasWorkbenchSubtitles && a.snapshot != nil {
			options := a.settings.SubtitleOutput
			options.SkipMissing = false
			issues = composeSubtitleIssues(*a.snapshot, options, a.problems.glyphs)
			if len(issues) > 0 {
				outputErr = composeSubtitleError(issues)
			} else {
				_, outputErr = subtitle.SelectOutput(a.snapshot.OutputDocument(options), options)
			}
		}
		if a.composeScope == composeScopeEdit && outputErr == nil {
			outputErr = a.editExportPreflightError()
		}
		if a.composeScope == composeScopeDeliver && outputErr == nil {
			outputErr = a.deliverExportPreflightError()
		}
		var sizeErr error
		if bySize {
			if _, sizeErr = a.sizeExportOptions(); sizeErr != nil && outputErr == nil {
				outputErr = sizeErr
			}
		}
		cpuNote := locales.ComposeCrfNote() + "\n" + locales.ComposeCrfRecommendation()
		gpuNote := locales.ComposeGpuNote() + "\n" + locales.ComposeCrfRecommendation()
		h264Note := locales.ComposeH264Note() + "\n" + locales.ComposeH264Recommendation()
		encodingTip := cpuNote
		if a.settings.ComposeEncoder == videoencoding.EncoderGPU {
			encodingTip = gpuNote
		} else if a.settings.ComposeEncoder == videoencoding.EncoderCPUH264 {
			encodingTip = h264Note
		}
		if hasWorkbenchSubtitles && !hard {
			encodingTip = locales.ComposeSoftNote()
		}
		if bySize {
			encodingTip = locales.SizeExportNote()
		}
		note, warning := "", false
		switch {
		case bySize && sizeErr != nil && len(issues) == 0:
			note, warning = sizeErr.Error(), true
		case outputErr != nil && len(issues) == 0:
			note, warning = outputErr.Error(), true
		case canSelectSubtitles && !hasWorkbenchSubtitles:
			note = locales.ComposeVideoOnly()
		case hasWorkbenchSubtitles && a.settings.ComposeMode == "soft-mp4":
			note, warning = locales.ComposeMovTextNote(), true
		}
		normalNote := func() {
			variants := []string{"", locales.ComposeMovTextNote(), locales.ErrSizeValue(), locales.ErrSizeOptions(), locales.HintNeedsMedia(), locales.HintNeedsSubtitles()}
			if canSelectSubtitles {
				variants = append(variants, locales.ComposeVideoOnly())
				variants = a.outputNoteVariants(variants...)
			}
			stableDialogNote(note, warning, variants...)
		}
		switch a.composeScope {
		case composeScopeWorkbench:
			dialogSection(locales.OutputTrackGroup(), nil, func() {
				if !canSelectSubtitles {
					muted(locales.ComposeVideoOnly())
					return
				}
				fields := a.outputFields(true)
				ui.Box().Style(mygostyle.Columns(mygostyle.Tracks(mygostyle.Fr(1.4), mygostyle.Fr(1), mygostyle.Fr(1))), mygostyle.GapX(em(16))).Children(func() {
					fields[0]()
					fields[1]()
					fields[2]()
				})
			})
		case composeScopeEdit:
			if seq := a.production.node(a.production.sequence); seq != nil && seq.RangeOut > seq.RangeIn {
				dialogSection(locales.StudioRange(), func() {
					inlineSwitch(&a.settings.ComposeRangeOnly, locales.ComposeExportRangeOnly()).OnChange(viewAction(a.saveSettings))
				}, func() {
					rangeSummary := locales.ComposeRangeAll()
					if a.settings.ComposeRangeOnly {
						rangeSummary = fmt.Sprintf("%s – %s", stamp(float64(seq.RangeIn)/1000), stamp(float64(seq.RangeOut)/1000))
					}
					muted(rangeSummary)
				})
			}
		}
		sizeVariant := 0
		if bySize {
			sizeVariant = 1
		}
		s := &a.settings.SizeExport
		encodeDisabled := hasWorkbenchSubtitles && !hard
		dialogSection(locales.ComposeEncodingGroup(), func() {
			ui.Row().Style(mygostyle.Gap(em(10)), mygostyle.Align(mygostyle.Center)).Children(func() {
				inlineSwitch(&a.settings.ComposeBySize, locales.SizeExportTitle()).OnChange(viewAction(a.saveSettings))
				infoHint(encodingTip)
			})
		}, func() {
			stableVariants(sizeVariant, func() {
				ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(2, mygostyle.Fr(1))), mygostyle.GapX(em(20)), mygostyle.GapY(em(12))).Children(func() {
					if hasWorkbenchSubtitles {
						designField(locales.ComposeMode(), func() ui.Element {
							return idSelect(&a.settings.ComposeMode, modes).Label(locales.ComposeMode()).OnChange(viewAction(a.saveSettings))
						})
					} else {
						container := a.composeContainerExt()
						designField(locales.CompressFormat(), func() ui.Element {
							return idSelect(&container, a.composeContainerOptions()).Label(locales.CompressFormat()).OnChange(viewAction(func() {
								a.settings.ComposeMode = "hard-" + container
								a.saveSettings()
							}))
						})
					}
					designField(locales.SizeExportResolution(), func() ui.Element {
						return idSelect(&a.settings.ComposeResolution, resolutions).Label(locales.SizeExportResolution()).Disabled(encodeDisabled).OnChange(viewAction(a.saveSettings))
					})
					designField(locales.ComposeEncoder(), func() ui.Element {
						return idSelect(&a.settings.ComposeEncoder, encoders).Label(locales.ComposeEncoder()).Disabled(encodeDisabled).OnChange(viewAction(a.saveSettings))
					})
					designField(locales.ComposeQuality(), func() ui.Element {
						return idSelect(a.settings.VideoQuality(false), qualities).Label(locales.ComposeQuality()).Disabled(encodeDisabled).OnChange(viewAction(a.saveSettings))
					})
				})
			}, func() {
				ui.Column().Style(mygostyle.MinWidth(0), mygostyle.Gap(em(12))).Children(func() {
					ui.Box().Style(mygostyle.Columns(mygostyle.Tracks(mygostyle.Fr(1.1), mygostyle.Fr(1.35), mygostyle.Fr(0.75))), mygostyle.GapX(em(14))).Children(func() {
						designField(locales.SizeExportLimit(), func() ui.Element {
							var input ui.Element
							ui.Row().Style(mygostyle.Gap(em(8))).Children(func() {
								input = lobeTextInput(&s.Value).Style(mygostyle.Grow(1), mygostyle.MinWidth(0)).Label(locales.SizeExportLimit()).OnChange(viewAction(a.saveSettings))
								idSelect(&s.Unit, []option{{"KB", "KB"}, {"MB", "MB"}, {"GB", "GB"}}).Style(mygostyle.Width(stableSelectWidth([]string{"KB", "MB", "GB"}, em(76)))).Label(locales.SizeExportUnit()).OnChange(viewAction(a.saveSettings))
							})
							return input
						})
						if hasWorkbenchSubtitles {
							designField(locales.ComposeMode(), func() ui.Element {
								return idSelect(&a.settings.ComposeMode, modes).Label(locales.ComposeMode()).OnChange(viewAction(a.saveSettings))
							})
						} else {
							designField(locales.CompressFormat(), func() ui.Element {
								return idSelect(&s.Format, []option{{"mkv", "MKV"}, {"mp4", "MP4"}}).Label(locales.CompressFormat()).OnChange(viewAction(a.saveSettings))
							})
						}
						designField(locales.SizeExportCodec(), func() ui.Element {
							return idSelect(&s.Codec, []option{{"h264", "H.264"}, {"h265", "H.265"}}).Label(locales.SizeExportCodec()).OnChange(viewAction(a.saveSettings))
						})
					})
					if a.composeScope == composeScopeWorkbench {
						ui.Box().Style(mygostyle.Columns(mygostyle.Tracks(mygostyle.Fr(1.10), mygostyle.Fr(1.14), mygostyle.Fr(0.93), mygostyle.Fr(0.83))), mygostyle.GapX(em(10))).Children(func() {
							designField(locales.SizeExportResolution(), func() ui.Element {
								return idSelect(&s.Resolution, resolutions).Label(locales.SizeExportResolution()).OnChange(viewAction(a.saveSettings))
							})
							designField(locales.SizeExportQuality(), func() ui.Element {
								return idSelect(&s.Quality, composeQualities("cpu")).Label(locales.SizeExportQuality()).OnChange(viewAction(a.saveSettings))
							})
							designField(locales.SizeExportAudio(), func() ui.Element {
								return idSelect(&s.Audio, []option{{"copy", locales.SizeExportAudioCopy()}, {"aac", locales.SizeExportAudioAAC()}, {"none", locales.SizeExportAudioNone()}}).Label(locales.SizeExportAudio()).OnChange(viewAction(a.saveSettings))
							})
							designField(locales.SizeExportSubtitles(), func() ui.Element {
								return idSelect(&s.Subtitles, []option{{"copy", locales.SizeExportSubtitlesCopy()}, {"none", locales.SizeExportSubtitlesNone()}}).Label(locales.SizeExportSubtitles()).OnChange(viewAction(a.saveSettings))
							})
						})
					} else {
						ui.Box().Style(mygostyle.Columns(mygostyle.Repeat(3, mygostyle.Fr(1))), mygostyle.GapX(em(14))).Children(func() {
							designField(locales.SizeExportResolution(), func() ui.Element {
								return idSelect(&s.Resolution, resolutions).Label(locales.SizeExportResolution()).OnChange(viewAction(a.saveSettings))
							})
							designField(locales.SizeExportQuality(), func() ui.Element {
								return idSelect(&s.Quality, composeQualities("cpu")).Label(locales.SizeExportQuality()).OnChange(viewAction(a.saveSettings))
							})
							designField(locales.SizeExportAudio(), func() ui.Element {
								return idSelect(&s.Audio, []option{{"copy", locales.SizeExportAudioCopy()}, {"aac", locales.SizeExportAudioAAC()}, {"none", locales.SizeExportAudioNone()}}).Label(locales.SizeExportAudio()).OnChange(viewAction(a.saveSettings))
							})
						})
					}
				})
			})
		})
		a.composeDestination()
		// Problems that block the export sit last, beside the action they
		// block; their reserved room is spare space at rest, not a hole
		// between groups.
		if canSelectSubtitles && a.snapshot != nil {
			selected := 0
			if len(issues) > 0 {
				selected = 1
			}
			stableVariants(selected, normalNote, func() { a.composeSubtitleActions(issues) })
		} else {
			normalNote()
		}
	}, func() {
		lobeButton(locales.ActionCancel()).OnClick(viewAction(func() { a.composeOpen = false }))
		if a.composeScope != composeScopeDeliver {
			lobeButton(locales.ComposeSample()).Disabled(outputErr != nil || bySize).OnClick(viewAction(func() {
				a.composeOpen = false
				a.startScopedCompose(true)
			}))
		}
		stylePrimaryDisabled(lobePrimaryButton(startLabel), outputErr != nil).OnClick(viewAction(func() {
			a.composeOpen = false
			a.startScopedCompose(false)
		}))
	})
}

func (a *NativeApp) composeDestination() {
	c := ui.Current()
	if a.composeScope == composeScopeDeliver {
		var action func()
		if h := c.Size().Get().Height; h < em(760) {
			action = func() {
				inlineSwitch(&a.settings.ComposeAskPath, locales.ComposeAskPath()).OnChange(viewAction(a.saveSettings))
			}
		}
		dir := a.production.graph.OutputDir
		if dir == "" {
			dir = a.settings.OutputDir
		}
		dialogSection(locales.RecognitionDirectory(), action, func() {
			pathRow(dir, locales.RecognitionBesideMedia(), a.composeSlotBusy(), false, func() {
				a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
					paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: dir})
					if err != nil || len(paths) == 0 {
						return nil, err
					}
					return func() {
						a.production.graph.OutputDir = paths[0]
						a.settings.OutputDir = paths[0]
						a.saveSettings()
					}, nil
				})
			}, func() {
				a.production.graph.OutputDir = ""
				a.settings.OutputDir = ""
				a.saveSettings()
			})
			if action == nil {
				inlineSwitch(&a.settings.ComposeAskPath, locales.ComposeAskPath()).OnChange(viewAction(a.saveSettings))
			}
		})
		return
	}
	a.outputDestination()
}

// outputDestination reads in one direction: the heading, the folder in use
// as the row's primary text with its commands, then the per-export prompt
// as a switch row.
func (a *NativeApp) outputDestination() {
	// A short window keeps the whole form in view: the prompt moves to the
	// end of the heading row instead of taking a row of its own.
	c := ui.Current()
	var action func()
	if h := c.Size().Get().Height; h < em(760) {
		action = func() {
			inlineSwitch(&a.settings.ComposeAskPath, locales.ComposeAskPath()).OnChange(viewAction(a.saveSettings))
		}
	}
	dialogSection(locales.RecognitionDirectory(), action, func() {
		pathRow(a.settings.OutputDir, locales.RecognitionBesideMedia(), a.composeSlotBusy(), false, a.pickComposeDir, func() { a.settings.OutputDir = ""; a.saveSettings() })
		if action == nil {
			inlineSwitch(&a.settings.ComposeAskPath, locales.ComposeAskPath()).OnChange(viewAction(a.saveSettings))
		}
	})
}

// Progress occupies the player's media area, not a status-bar-only indicator.
// Preparation and full decode verification have unknown duration, never a fake %.
func (a *NativeApp) composeProgressView() {
	ui.Column().Style(mygostyle.Grow(1), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(em(16))).Label(locales.A11yComposeProgressArea()).Children(func() {
		title, cancel := locales.ComposeRunning(), locales.ComposeCancel()
		if a.compressRunning {
			title, cancel = locales.CompressRunning(), locales.ActionCancelTask()
		}
		if a.audioExtractRunning {
			title, cancel = locales.AudioExtractRunning(), locales.ActionCancelTask()
		}
		if a.stemRunning {
			title = locales.StemTitle()
		}
		if a.sizeExportRunning {
			title = locales.SizeExportRunning()
		}
		dialogTitle(title)
		muted(composeStageLabel(a.composeProgress.Stage)).Label(locales.A11yComposeStage())
		lobeProgress(a.composeProgress.Fraction).Style(mygostyle.Width(em(400))).Label(locales.A11yComposeProgress())
		if a.composeProgress.Fraction >= 0 {
			ui.Text(locales.Percent(100*a.composeProgress.Fraction)).Style(mygostyle.FontSize(em(28)), mygostyle.FontWeight(600), mygostyle.FontFeatures("tnum"))
		}
		ui.Row().Style(mygostyle.Gap(em(8)), mygostyle.Align(mygostyle.Center)).Children(func() {
			if a.composeRunning && !a.compressRunning && !a.audioExtractRunning {
				iconButton(locales.ComposeBackground(), "arrow-down-to-line").Disabled(!a.composeCanCancel()).OnClick(viewAction(a.runComposeInBackground))
			}
			lobeButton(cancel).Disabled(!a.composeCanCancel()).OnClick(viewAction(a.cancelCompose))
		})
	})
}

// composeShowsInWorkspace reports whether the foreground compose overlay
// belongs to the active workspace so a Subtitle-workspace video export never
// hijacks the Edit or Dubbing monitor.
func (a *NativeApp) composeShowsInWorkspace() bool {
	if !a.composeRunning {
		return false
	}
	switch a.composeScope {
	case composeScopeEdit:
		return a.timelineWorkspace()
	case composeScopeDeliver:
		return a.studioPage == 4
	default:
		return a.studioPage == 0
	}
}

// runComposeInBackground releases only the player surface. The same context,
// frozen export options and cancellation handle continue on the worker.
func (a *NativeApp) runComposeInBackground() {
	if !a.composeRunning || a.compressRunning || a.audioExtractRunning || !a.composeCanCancel() {
		return
	}
	a.composeInBackground = true
}

// showComposeProgress is the return path for a video export that continues
// after its player overlay was dismissed.
func (a *NativeApp) showComposeProgress() {
	if a.composeRunning && a.composeInBackground && !a.compressRunning && !a.audioExtractRunning {
		a.composeInBackground = false
	}
}

// composeStageLabel says media.Compose's stage IDs in the app's language.
func composeStageLabel(stage string) string {
	switch stage {
	case media.StageChooseOutput:
		return locales.ComposeStageChooseOutput()
	case media.StagePrepare:
		return locales.ComposeStagePrepare()
	case media.StageVerifyInput:
		return locales.ComposeStageVerifyInput()
	case media.StageAnalyze:
		return locales.ComposeStageAnalyze()
	case media.StageEncode:
		return locales.ComposeStageEncode()
	case media.StageMux:
		return locales.ComposeStageMux()
	case media.StageVerifyOutput:
		return locales.ComposeStageVerifyOutput()
	case media.StageSizePass1:
		return locales.SizeExportPass1()
	case media.StageSizePass2:
		return locales.SizeExportPass2()
	case media.StageSizeQuality:
		return locales.SizeExportQualityCheck()
	}
	return stage
}

func composeFilename(source, extension string, sample bool) string {
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + "-OneSub"
	if sample {
		name += "-preview"
	}
	return name + "." + extension
}

func (a *NativeApp) showSizeError(scope string, err error) {
	a.showValidationError(scope, err, func() error {
		if !a.settings.ComposeBySize {
			return nil
		}
		_, err := a.sizeExportOptions()
		return err
	})
}

func (a *NativeApp) startCompose(sample bool) {
	if !sample && a.settings.ComposeBySize {
		options, err := a.sizeExportOptions()
		if err != nil {
			a.composeOpen = true
			a.showSizeError(locales.ActionCompose(), err)
			return
		}
		a.startVideoExport(false, false, options)
		return
	}
	a.startVideoExport(sample, false)
}

func (a *NativeApp) startScopedCompose(sample bool) {
	switch a.composeScope {
	case composeScopeEdit:
		a.startSequenceExport(sample)
	case composeScopeDeliver:
		a.startDeliverExport()
	default:
		a.startCompose(sample)
	}
}

// Exports freeze inputs and share atomic publication and cancellation.
// Compression and audio extraction bypass the subtitle pipeline.
func (a *NativeApp) startVideoExport(sample, compress bool, sizeOptions ...*media.SizeExportOptions) {
	if a.composeSlotBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "" {
		return
	}
	if !a.commitEdit(true) {
		return
	}
	state, style, mode, aspect := *a.snapshot, a.currentStyle, a.settings.ComposeMode, a.frameAspect
	secondary, outputOptions := a.secondaryStyle, a.settings.SubtitleOutput
	outputOptions.SkipMissing = false
	hasSubtitles := !compress && len(state.OutputDocument(outputOptions).Cues) > 0
	// Composition cannot omit incomplete or broken subtitles. Check before
	// starting a task or opening a file picker, including the sample path.
	if hasSubtitles {
		if err := composeSubtitleError(composeSubtitleIssues(state, outputOptions, a.problems.glyphs)); err != nil {
			a.composeOpen = true
			a.showValidationError(locales.ActionCompose(), err, func() error {
				if a.snapshot == nil {
					return nil
				}
				return composeSubtitleError(composeSubtitleIssues(*a.snapshot, a.settings.SubtitleOutput, a.problems.glyphs))
			})
			return
		}
	}
	language := a.settings.TargetLanguage
	if outputOptions.Normalized().Mode == "source" {
		// Smart routing does not keep the language it detected.
		language = "und"
		if a.settings.RecognitionMode == recognitionManual {
			language = a.settings.Language
		}
	}
	if outputOptions.Normalized().Mode == "bilingual" {
		language = "mul"
	}
	quality, encoder, title := *a.settings.VideoQuality(false), a.settings.ComposeEncoder, locales.ActionCompose()
	maxHeight := 0
	if !compress {
		if h, err := parseResolutionCap(a.settings.ComposeResolution); err == nil {
			maxHeight = h
		}
	}
	var size *media.SizeExportOptions
	if len(sizeOptions) > 0 && sizeOptions[0] != nil {
		frozen := *sizeOptions[0]
		size = &frozen
	}
	audio := compress && size == nil && a.settings.MediaProcessMode == "audio"
	if compress {
		mode, quality, encoder, title = "compress-"+a.settings.CompressionFormat, *a.settings.VideoQuality(true), a.settings.CompressionEncoder, locales.ActionCompress()
	}
	if audio {
		mode, title = "audio-"+a.settings.AudioFormat, locales.MediaExtractAudio()
	}
	if size != nil && !hasSubtitles {
		mode, title = "size-"+a.settings.SizeExport.Format, locales.SizeExportTitle()
	} else if size != nil {
		title = locales.SizeExportTitle()
	}
	outputDir, askPath := a.settings.OutputDir, a.settings.ComposeAskPath
	a.composeRunning, a.compressRunning = true, compress
	a.audioExtractRunning = audio
	a.sizeExportRunning = size != nil
	a.composeInBackground = false
	a.composeProgress = media.ComposeProgress{Stage: media.StageChooseOutput, Fraction: -1}
	a.pausePlayback()
	module := timingCompose
	if compress {
		module = timingMedia
	} else {
		a.clearError(locales.ActionCompose())
	}
	a.runCompose(module, title, func(ctx context.Context) (func(), error) {
		progress := func(p media.ComposeProgress) {
			a.update(func() { a.composeProgress = p; a.status = composeStageLabel(p.Stage) })
		}
		var document styles.Document
		var err error
		if hasSubtitles {
			progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
			document, err = a.styledDocument(ctx, state, style, secondary, outputOptions, aspect)
			if err != nil {
				return nil, err
			}
			// The actual selected fonts, including their fallbacks, are resolved
			// by the shared style worker. Cached preview results are insufficient.
			if err = composeSubtitleError(composeSubtitleIssues(state, outputOptions, document.Report.MissingGlyphs)); err != nil {
				return func() {
					a.problems.glyphs = append([]string(nil), document.Report.MissingGlyphs...)
					a.problems.glyphRevision++
					a.composeOpen = true
				}, err
			}
		}
		extension := "mp4"
		if strings.HasSuffix(mode, "mkv") {
			extension = "mkv"
		}
		if audio {
			extension = strings.TrimPrefix(mode, "audio-")
		}
		name := composeFilename(state.Manifest.MediaPath, extension, sample)
		if audio {
			name = strings.TrimSuffix(name, "."+extension) + "-audio." + extension
		} else if size != nil {
			name = strings.TrimSuffix(name, "."+extension) + "-sized." + extension
		} else if compress {
			name = strings.TrimSuffix(name, "."+extension) + "-compressed." + extension
		}
		output, err := uniqueVideoOutputPath(state.Manifest.MediaPath, outputDir, name)
		if err != nil {
			return nil, err
		}
		if askPath {
			resumeTiming := pauseTaskTiming(ctx)
			output, err = a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: title, DefaultPath: output, Filters: []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}})
			resumeTiming()
			if err != nil || output == "" {
				return nil, err
			}
		}
		if !strings.EqualFold(filepath.Ext(output), "."+extension) {
			output += "." + extension
		}
		progress(media.ComposeProgress{Stage: media.StagePrepare, Fraction: -1})
		subtitleMode := "compress"
		if audio {
			subtitleMode = "audio"
		}
		if size != nil {
			subtitleMode = "size"
		}
		if hasSubtitles {
			subtitleMode = "hard"
			if strings.HasPrefix(mode, "soft") {
				subtitleMode = "soft"
			}
		}
		options := media.ComposeOptions{
			Source:      state.Manifest.MediaPath,
			Destination: output,
			Mode:        subtitleMode,
			Quality:     quality,
			Encoder:     encoder,
			MaxHeight:   maxHeight,
			Sample:      sample,
			Language:    language,
			Revision:    state.Revision,
		}
		options.Size = size
		report, err := media.Compose(ctx, a.ffmpeg, a.probe, filepath.Join(a.dataRoot, "cache", "worker"), options, document, progress)
		if err != nil {
			if audio {
				return nil, apperr.Wrap(locales.ErrAudioExport(err.Error()), err)
			}
			if compress {
				return nil, apperr.Wrap(locales.ErrCompress(err.Error()), err)
			}
			return nil, apperr.Wrap(locales.ErrCompose(err.Error()), err)
		}
		reportErr := saveComposeReport(state.Path, report)
		return func() {
			a.lastOutput, a.status = output, locales.StatusExported(filepath.Base(output))
			if reportErr != nil {
				// The validated media is already published. Keep it reachable
				// instead of reporting a failed encode and inviting a rerun.
				a.showError("compose-report", locales.ErrComposeReport(reportErr.Error()))
			} else {
				a.clearError("compose-report")
			}
		}, nil
	})
}

func (a *NativeApp) freezeProductionGraph(in *workflowInput) (captionText, trackText []subtitle.Cue) {
	p := &a.production
	doc := a.activeDocument()
	trackText = slices.Clone(doc.Cues)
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
			captionText = slices.Clone(a.captionLayerDocument().Cues)
		}
	}
	return captionText, trackText
}

func materializeFrozenProductionSubtitles(scratch string, in *workflowInput, captionText, trackText []subtitle.Cue) (func(), error) {
	var dirs []string
	cleanup := func() {
		for _, d := range dirs {
			_ = os.RemoveAll(d)
		}
	}
	if len(captionText) > 0 {
		dir, err := os.MkdirTemp(scratch, "captions-")
		if err != nil {
			cleanup()
			return nil, err
		}
		dirs = append(dirs, dir)
		path := filepath.Join(dir, "captions.srt")
		if err = projectLines(path, captionText, []flowSpan{{End: 1 << 62}}); err != nil {
			cleanup()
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
	if len(trackText) > 0 {
		var dir, path string
		for i := range in.Nodes {
			n := &in.Nodes[i]
			if n.Kind == "subtitles" && n.Path == "" {
				if path == "" {
					var err error
					dir, err = os.MkdirTemp(scratch, "track-")
					if err != nil {
						cleanup()
						return nil, err
					}
					dirs = append(dirs, dir)
					path = filepath.Join(dir, "track.srt")
					if err = projectLines(path, trackText, []flowSpan{{End: 1 << 62}}); err != nil {
						cleanup()
						return nil, err
					}
				}
				n.Path = path
			}
		}
	}
	return cleanup, nil
}

func (a *NativeApp) primaryGraphSourcePath(in workflowInput, seqID string) string {
	nodes := map[string]flowNode{}
	for _, n := range in.Nodes {
		nodes[n.ID] = n
	}
	if seq, ok := nodes[seqID]; ok {
		for _, id := range seq.Inputs {
			if m, exists := nodes[id]; exists && m.Path != "" {
				return m.Path
			}
		}
	}
	for _, n := range in.Nodes {
		if n.Kind == "media" && n.Path != "" {
			return n.Path
		}
	}
	if a.mediaPath != "" {
		return a.mediaPath
	}
	if a.snapshot != nil && a.snapshot.Manifest.MediaPath != "" {
		return a.snapshot.Manifest.MediaPath
	}
	return filepath.Join(a.dataRoot, "timeline.mp4")
}

func (a *NativeApp) startSequenceExport(sample bool) {
	if a.composeSlotBusy() || !a.commitEdit(true) {
		return
	}
	if err := a.editExportPreflightError(); err != nil {
		a.composeScope = composeScopeEdit
		a.composeOpen = true
		a.showValidationError(locales.StudioGenerate(), err, a.editExportPreflightError)
		return
	}
	bySize := !sample && a.settings.ComposeBySize
	var sizeOpts *media.SizeExportOptions
	if bySize {
		opts, err := a.sizeExportOptions()
		if err != nil {
			a.composeScope = composeScopeEdit
			a.composeOpen = true
			a.showSizeError(locales.StudioGenerate(), err)
			return
		}
		frozen := *opts
		sizeOpts = &frozen
	}
	maxHeight := 0
	if !bySize {
		if h, err := parseResolutionCap(a.settings.ComposeResolution); err == nil {
			maxHeight = h
		}
	}
	extension := a.composeContainerExt()
	if bySize {
		extension = a.settings.SizeExport.Format
	}
	quality, encoder := *a.settings.VideoQuality(false), a.settings.ComposeEncoder
	rangeOnly := a.settings.ComposeRangeOnly
	outputDir, askPath := a.settings.OutputDir, a.settings.ComposeAskPath
	p := &a.production
	if outputDir == "" {
		outputDir = p.graph.OutputDir
	}
	in := p.snapshotGraph()
	seqID := p.sequence
	in.Targets = []string{seqID}
	captionText, trackText := a.freezeProductionGraph(&in)
	sourceRef := a.primaryGraphSourcePath(in, seqID)
	projectPath := ""
	var revision int64
	if a.snapshot != nil {
		projectPath = a.snapshot.Path
		revision = a.snapshot.Revision
	}
	a.clearError(locales.StudioGenerate())
	title := locales.StudioGenerate()
	if bySize {
		title = locales.SizeExportTitle()
	}
	a.composeRunning, a.compressRunning, a.audioExtractRunning = true, false, false
	a.sizeExportRunning = bySize
	a.composeInBackground = false
	a.composeProgress = media.ComposeProgress{Stage: media.StageChooseOutput, Fraction: -1}
	a.pausePlayback()
	p.closeMonitor()
	if p.program != nil {
		p.program.Pause()
	}
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	var loud *media.LoudnessOptions
	if p.loudness.Enabled {
		norm := p.loudness.Normalized()
		loud = &norm
	}
	a.runCompose(timingCompose, title, func(ctx context.Context) (func(), error) {
		progress := func(pr media.ComposeProgress) {
			a.update(func() { a.composeProgress = pr; a.status = composeStageLabel(pr.Stage) })
		}
		name := composeFilename(sourceRef, extension, sample)
		if bySize {
			name = strings.TrimSuffix(name, "."+extension) + "-sized." + extension
		}
		output, err := uniqueVideoOutputPath(sourceRef, outputDir, name)
		if err != nil {
			return nil, err
		}
		if askPath {
			resumeTiming := pauseTaskTiming(ctx)
			output, err = a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: title, DefaultPath: output, Filters: []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}})
			resumeTiming()
			if err != nil || output == "" {
				return nil, err
			}
		}
		if !strings.EqualFold(filepath.Ext(output), "."+extension) {
			output += "." + extension
		}
		report, err := s.renderSequence(ctx, sequenceRender{in: in, seqID: seqID, captionText: captionText, trackText: trackText, rangeOnly: rangeOnly, output: output, maxHeight: maxHeight,
			quality: quality, encoder: encoder, size: sizeOpts, loudness: loud, sample: sample, sourceRef: sourceRef, revision: revision}, progress)
		if err != nil {
			return nil, err
		}
		outInfo, err := media.Probe(ctx, a.probe, output)
		if err != nil {
			return nil, err
		}
		var reportErr error
		if projectPath != "" {
			reportErr = saveComposeReport(projectPath, report)
		}
		return func() {
			if !sample {
				if p.files == nil {
					p.files = map[string]string{}
					p.resultInfo = map[string]media.Info{}
				}
				p.files[seqID] = output
				p.resultInfo[seqID] = outInfo
			}
			a.lastOutput, a.status = output, locales.StatusExported(filepath.Base(output))
			if reportErr != nil {
				a.showError("compose-report", locales.ErrComposeReport(reportErr.Error()))
			} else {
				a.clearError("compose-report")
			}
		}, nil
	})
}

func (s mcpServer) executeWorkflowStep(ctx context.Context, dir string, n flowNode, entities []storyEntity, files, texts map[string]string, maps map[string][]flowSpan) (string, string, []scriptShot, []flowSpan, error) {
	if n.Kind == "dub" && len(n.Inputs) == 2 {
		n.Spans = maps[n.Inputs[1]]
	}
	if n.Kind == "speak" && len(n.Inputs) == 1 && strings.TrimSpace(n.Text) == "" {
		if upstream := strings.TrimSpace(texts[n.Inputs[0]]); upstream != "" {
			n.Text = upstream
		}
	}
	var paths []string
	for _, id := range n.Inputs {
		paths = append(paths, files[id])
	}
	base := filepath.Join(dir, "node-"+n.ID)
	switch n.Kind {
	case "media", "subtitles":
		return n.Path, "", nil, nil, nil
	case "text", "script", "director":
		generated, shots, outPath, err := s.runCreativeTextNode(ctx, n, entities, texts, paths, base)
		return outPath, generated, shots, nil, err
	case "image":
		outPath, err := s.runImageNode(ctx, n, entities, texts, base)
		return outPath, "", nil, nil, err
	case "transcribe":
		_, sub, err := s.transcribe(ctx, nil, transcribeIn{MediaPath: paths[0], Language: n.Language, Format: "srt", OutputDir: dir})
		return sub.SubtitlePath, "", nil, nil, err
	case "translate":
		_, sub, err := s.translate(ctx, nil, translateIn{SubtitlePath: paths[0], TargetLanguage: n.Language, OutputPath: base + filepath.Ext(paths[0])})
		return sub.SubtitlePath, "", nil, nil, err
	case "compose":
		mode := n.Mode
		if mode == "" {
			mode = "soft"
		}
		outPath := base + ".mp4"
		_, _, err := s.composeVideo(ctx, nil, composeVideoIn{MediaPath: paths[0], SubtitlePath: paths[1], OutputPath: outPath, Mode: mode})
		return outPath, "", nil, nil, err
	case "project":
		outPath := base + ".srt"
		doc, _, err := s.readDocument(ctx, paths[0])
		if err != nil {
			return "", "", nil, nil, err
		}
		return outPath, "", nil, nil, projectLines(outPath, doc.Cues, maps[n.Inputs[1]])
	default:
		outPath, spans, err := s.renderNode(ctx, n, paths, base)
		return outPath, "", nil, spans, err
	}
}

func copyPublishedArtifact(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return subtitle.Publish(dst, data)
}

func (a *NativeApp) startDeliverExport() {
	if a.composeSlotBusy() || !a.commitEdit(true) {
		return
	}
	p := &a.production
	if len(p.graph.Targets) == 0 {
		return
	}
	bySize := a.settings.ComposeBySize
	var sizeOpts *media.SizeExportOptions
	if bySize {
		opts, err := a.sizeExportOptions()
		if err != nil {
			a.composeScope = composeScopeDeliver
			a.composeOpen = true
			a.showSizeError(locales.StudioExportTargets(), err)
			return
		}
		frozen := *opts
		sizeOpts = &frozen
	}
	maxHeight := 0
	if !bySize {
		if h, err := parseResolutionCap(a.settings.ComposeResolution); err == nil {
			maxHeight = h
		}
	}
	extension := a.composeContainerExt()
	if bySize {
		extension = a.settings.SizeExport.Format
	}
	quality, encoder := *a.settings.VideoQuality(false), a.settings.ComposeEncoder
	askPath := a.settings.ComposeAskPath
	in := p.snapshotGraph()
	in.Execute, in.AllowTranslation = true, p.paid
	p.populateReusableInputs(&in)
	p.paid = false
	outputDir := in.OutputDir
	if outputDir == "" {
		outputDir = a.settings.OutputDir
	}
	captionText, trackText := a.freezeProductionGraph(&in)
	sourceRef := a.primaryGraphSourcePath(in, p.sequence)
	if outputDir == "" {
		outputDir = filepath.Dir(sourceRef)
	}
	projectPath := ""
	var revision int64
	if a.snapshot != nil {
		projectPath = a.snapshot.Path
		revision = a.snapshot.Revision
	}
	a.clearError(locales.StudioExportTargets())
	title := locales.StudioExportTargets()
	if bySize {
		title = locales.SizeExportTitle()
	}
	a.composeRunning, a.compressRunning, a.audioExtractRunning = true, false, false
	a.sizeExportRunning = bySize
	a.composeInBackground = false
	a.composeProgress = media.ComposeProgress{Stage: media.StageChooseOutput, Fraction: -1}
	a.pausePlayback()
	p.closeMonitor()
	if p.program != nil {
		p.program.Pause()
	}
	s := mcpServer{tools: a.toolset(), settings: filepath.Join(a.dataRoot, "settings.json")}
	a.runCompose(timingCompose, title, func(ctx context.Context) (func(), error) {
		progress := func(pr media.ComposeProgress) {
			a.update(func() { a.composeProgress = pr; a.status = composeStageLabel(pr.Stage) })
		}
		if err := os.MkdirAll(s.tools.worker.Scratch, 0700); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(outputDir, 0700); err != nil {
			return nil, err
		}
		cleanupSubs, err := materializeFrozenProductionSubtitles(s.tools.worker.Scratch, &in, captionText, trackText)
		if err != nil {
			return nil, err
		}
		defer cleanupSubs()
		nodes, err := in.plan()
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			if nodeUsesExternalService(n) && in.reuseFiles[n.ID] == "" && !in.AllowTranslation {
				return nil, errors.New("paid AI generation or translation requires allow_translation")
			}
		}
		workDir, err := os.MkdirTemp(s.tools.worker.Scratch, "deliver-export-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(workDir)
		needFile := map[string]bool{}
		targetSet := map[string]bool{}
		for _, id := range in.Targets {
			needFile[id] = true
			targetSet[id] = true
		}
		// Track intermediate video nodes that feed a soundtrack copy-video step.
		feedsSoundtrack := map[string]bool{}
		for _, n := range nodes {
			if n.Kind == "soundtrack" && len(n.Inputs) > 0 {
				feedsSoundtrack[n.Inputs[0]] = true
			}
			for j, id := range n.Inputs {
				if j != 1 || n.Kind != "dub" && n.Kind != "project" {
					needFile[id] = true
				}
			}
		}
		files := map[string]string{}
		texts := map[string]string{}
		published := map[string]string{}
		infos := map[string]media.Info{}
		maps := map[string][]flowSpan{}
		var reportErrors []error
		stem := strings.TrimSuffix(filepath.Base(sourceRef), filepath.Ext(sourceRef))
		for _, n := range nodes {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			if n.Kind == "sequence" && !needFile[n.ID] {
				maps[n.ID] = sequenceSpans(n.Clips)
				continue
			}
			isTarget := targetSet[n.ID]
			if !isTarget {
				if reused := in.reuseFiles[n.ID]; reused != "" {
					if st, statErr := os.Stat(reused); statErr == nil && !st.IsDir() && st.Size() > 0 {
						files[n.ID] = reused
						if txt := in.reuseTexts[n.ID]; txt != "" {
							texts[n.ID] = txt
						} else if n.Kind == "text" || n.Kind == "script" || n.Kind == "director" {
							if raw, readErr := os.ReadFile(reused); readErr == nil {
								texts[n.ID] = strings.TrimSpace(string(raw))
							}
						}
						switch n.Kind {
						case "sequence":
							maps[n.ID] = sequenceSpans(n.Clips)
						case "edit":
							maps[n.ID] = n.Spans
						case "autocut":
							if len(n.Inputs) >= 2 && files[n.Inputs[1]] != "" {
								if doc, _, docErr := s.readDocument(ctx, files[n.Inputs[1]]); docErr == nil {
									maps[n.ID] = speechSpans(doc.Cues)
								}
							}
						}
						continue
					}
				}
			}
			if isVideoOutputNodeKind(n.Kind) && (isTarget || (!bySize && feedsSoundtrack[n.ID])) {
				var paths []string
				for _, id := range n.Inputs {
					paths = append(paths, files[id])
				}
				dest := filepath.Join(workDir, "node-"+n.ID+"."+extension)
				if isTarget {
					defaultName := fmt.Sprintf("%s-%s.%s", stem, n.ID, extension)
					if len(in.Targets) == 1 && n.ID == p.sequence {
						defaultName = composeFilename(sourceRef, extension, false)
					}
					if bySize {
						defaultName = strings.TrimSuffix(defaultName, "."+extension) + "-sized." + extension
					}
					dest, err = uniqueVideoOutputPath(sourceRef, outputDir, defaultName)
					if err != nil {
						return nil, err
					}
					if askPath {
						dialogTitle := title
						if len(in.Targets) > 1 {
							dialogTitle = title + " · " + kindLabel(n.Kind)
						}
						resumeTiming := pauseTaskTiming(ctx)
						dest, err = a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: dialogTitle, DefaultPath: dest, Filters: []mygo.FileFilter{{Name: strings.ToUpper(extension), Extensions: []string{extension}}}})
						resumeTiming()
						if err != nil || dest == "" {
							return nil, err
						}
						if !strings.EqualFold(filepath.Ext(dest), "."+extension) {
							dest += "." + extension
						}
					}
				}
				var report media.ComposeReport
				if n.Kind == "compose" {
					mode := n.Mode
					if mode == "" {
						mode = "soft"
					}
					_, res, compErr := s.composeVideo(ctx, nil, composeVideoIn{
						MediaPath:    paths[0],
						SubtitlePath: paths[1],
						OutputPath:   dest,
						Mode:         mode,
						Quality:      quality,
						Encoder:      encoder,
						maxHeight:    maxHeight,
						size:         sizeOpts,
						onProgress:   progress,
					})
					if compErr != nil {
						return nil, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, compErr)
					}
					report = res.Report
				} else {
					filterMaxH := maxHeight
					var stepSize *media.SizeExportOptions
					if isTarget && sizeOpts != nil {
						filterMaxH = sizeOpts.MaxHeight
						stepSize = sizeOpts
					}
					filter, spans, fErr := s.videoNodeFilter(ctx, workDir, n, paths, filterMaxH)
					if fErr != nil {
						return nil, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, fErr)
					}
					maps[n.ID] = spans
					mode := "hard"
					if stepSize != nil {
						mode = "size"
					}
					report, err = media.Compose(ctx, a.ffmpeg, a.probe, s.tools.worker.Scratch, media.ComposeOptions{
						Source:      sourceRef,
						Destination: dest,
						Mode:        mode,
						Quality:     quality,
						Encoder:     encoder,
						MaxHeight:   maxHeight,
						Size:        stepSize,
						Filter:      &filter,
						Revision:    revision,
					}, styles.Document{}, progress)
					if err != nil {
						return nil, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, err)
					}
				}
				files[n.ID] = dest
				if isTarget {
					published[n.ID] = dest
					info, probeErr := media.Probe(ctx, a.probe, dest)
					if probeErr != nil {
						return nil, probeErr
					}
					infos[n.ID] = info
					if projectPath != "" {
						if rErr := saveComposeReport(projectPath, report); rErr != nil {
							reportErrors = append(reportErrors, rErr)
						}
					}
				}
				continue
			}
			path, generatedText, _, spans, stepErr := s.executeWorkflowStep(ctx, workDir, n, in.Entities, files, texts, maps)
			if stepErr != nil {
				return nil, fmt.Errorf("%s (%s): %w", n.ID, n.Kind, stepErr)
			}
			files[n.ID] = path
			if generatedText != "" {
				texts[n.ID] = generatedText
			}
			if spans != nil {
				maps[n.ID] = spans
			}
			if isTarget && n.Kind != "media" && n.Kind != "subtitles" {
				ext := strings.TrimPrefix(filepath.Ext(path), ".")
				if ext == "" {
					ext = "dat"
				}
				dest, uErr := uniqueVideoOutputPath(sourceRef, outputDir, fmt.Sprintf("%s-%s.%s", stem, n.ID, ext))
				if uErr != nil {
					return nil, uErr
				}
				if cErr := copyPublishedArtifact(path, dest); cErr != nil {
					return nil, cErr
				}
				published[n.ID] = dest
				if ext == "mp4" || ext == "mkv" || ext == "wav" {
					if info, pErr := media.Probe(ctx, a.probe, dest); pErr == nil {
						infos[n.ID] = info
					}
				}
			}
		}
		return func() {
			if p.files == nil {
				p.files = map[string]string{}
				p.resultInfo = map[string]media.Info{}
			}
			for id, path := range published {
				p.files[id] = path
				if info, ok := infos[id]; ok {
					p.resultInfo[id] = info
				}
			}
			if a.studioPage != 0 && a.studioPage != 3 {
				a.previewTargets(in.Targets)
			}
			last := ""
			for _, id := range in.Targets {
				if published[id] != "" {
					last = published[id]
				}
			}
			if last != "" {
				a.lastOutput = last
				a.status = locales.StatusExported(filepath.Base(last))
			}
			if len(reportErrors) > 0 {
				a.showError("compose-report", locales.ErrComposeReport(reportErrors[0].Error()))
			} else {
				a.clearError("compose-report")
			}
		}, nil
	})
}

// Automatic exports use the source folder unless explicitly configured. A
// collision chooses a new name; Compose's atomic publish still refuses a race.
func composeOutputPath(source, directory, extension string, sample bool) (string, error) {
	return uniqueVideoOutputPath(source, directory, composeFilename(source, extension, sample))
}

func uniqueVideoOutputPath(source, directory, name string) (string, error) {
	if directory == "" {
		directory = filepath.Dir(source)
	}
	extension := strings.TrimPrefix(filepath.Ext(name), ".")
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	for suffix := 1; ; suffix++ {
		candidate := name
		if suffix > 1 {
			candidate = fmt.Sprintf("%s (%d).%s", stem, suffix, extension)
		}
		path := filepath.Join(directory, candidate)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return path, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (a *NativeApp) pickComposeDir() {
	a.run(locales.RecognitionChooseFolder(), func(context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true, DefaultPath: a.settings.OutputDir})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		return func() { a.settings.OutputDir = paths[0]; a.saveSettings() }, nil
	})
}

// saveComposeReport retains validation evidence inside the recovery project;
// media/output directories contain only the user's requested deliverables.
func saveComposeReport(projectPath string, report media.ComposeReport) error {
	artifacts := filepath.Join(projectPath, "artifacts")
	if err := os.MkdirAll(artifacts, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return subtitle.Publish(filepath.Join(artifacts, "compose-"+uuid.NewString()+".json"), data)
}
