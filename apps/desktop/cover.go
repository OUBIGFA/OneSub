package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/imagegen"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/security"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitlerender"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/xingkaixin/mygo-native-ui/ui/timeline"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// coverZone is a part of the cover a platform may hide under its own
// controls or crop away in a feed, in fractions of the cover.
type coverZone struct{ x, y, w, h float64 }

// coverPlatform sizes are the platforms' published recommendations; they
// change, so the dialog says to check the upload page before publishing.
type coverPlatform struct {
	id    string
	w, h  int
	zones []coverZone
}

var coverPlatforms = []coverPlatform{
	// The duration badge sits at the lower right.
	{id: "youtube", w: 1280, h: 720, zones: []coverZone{{0.80, 0.84, 0.20, 0.16}}},
	// 16:10, which feeds also crop to 16:9 and 4:3.
	{id: "bilibili", w: 1146, h: 717, zones: []coverZone{{0, 0, 0.083, 1}, {0.917, 0, 0.083, 1}, {0, 0, 1, 0.05}, {0, 0.95, 1, 0.05}}},
	// 3:4 in the two-column feed; keep text off the edges.
	{id: "xiaohongshu", w: 1080, h: 1440, zones: []coverZone{{0, 0.92, 1, 0.08}}},
	// 6:7, which the profile grid crops to 3:4.
	{id: "channels", w: 1080, h: 1260, zones: []coverZone{{0, 0, 0.0625, 1}, {0.9375, 0, 0.0625, 1}}},
	// 9:16 with the account, caption and buttons over it; grids crop to 3:4.
	{id: "douyin", w: 1080, h: 1920, zones: []coverZone{{0, 0, 1, 0.125}, {0, 0.78, 1, 0.22}, {0.86, 0.3, 0.14, 0.48}}},
}

type coverState struct {
	open            bool
	platform        int
	title, subtitle string
	position        int // 0 top, 1 middle, 2 bottom
	color           string
	size            float64 // title height in fractions of the cover height
	background      string  // a picture file; "" uses the timeline frame
	frame           *image.RGBA
	frameAt         time.Duration
	preview         *ui.Bitmap
	previewKey      string
	generation      int
	rendering       bool
	prompt          string
	imageKey        string
	generating      bool
	err             string
}

type coverText struct {
	title, subtitle string
	position        int
	color           string
	size            float64
}

func (s *coverState) text() coverText {
	return coverText{title: s.title, subtitle: s.subtitle, position: s.position, color: s.color, size: s.size}
}

func coverPlatformName(id string) string {
	names := strings.Split(locales.StudioCoverPlatforms(), "|")
	for i, p := range coverPlatforms {
		if p.id == id && i < len(names) {
			return names[i]
		}
	}
	return id
}

// coverScript draws the title and the line under it as one ASS event, so the
// cover uses the same text engine as the titles and captions.
func coverScript(t coverText, w, h int) string {
	size := t.size
	if size <= 0 {
		size = 0.1
	}
	font := float64(h) * size
	if aspect := float64(w) / float64(h); aspect < 1 {
		font *= aspect * 1.4
	}
	align := []int{8, 5, 2}[max(0, min(2, t.position))]
	ink := t.color
	if ink == "" {
		ink = "#FFFFFF"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nScaledBorderAndShadow: yes\nWrapStyle: 0\n\n", w, h)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	fmt.Fprintf(&b, "Style: Cover,Microsoft YaHei,%.0f,%s,&H000000FF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,%.1f,%.1f,%d,%d,%d,%d,1\n", font, assColor(ink, 100), font*0.06, font*0.04, align, w/14, w/14, h/12)
	fmt.Fprintf(&b, "Style: CoverSub,Microsoft YaHei,%.0f,%s,&H000000FF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,%.1f,%.1f,%d,%d,%d,%d,1\n", font*0.45, assColor("#FFFFFF", 100), font*0.03, font*0.02, align, w/14, w/14, h/12)
	b.WriteString("\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	text := assText(t.title)
	if sub := assText(t.subtitle); sub != "" {
		if text != "" {
			text += `\N`
		}
		text += `{\rCoverSub}` + sub
	}
	if text != "" {
		fmt.Fprintf(&b, "Dialogue: 0,0:00:00.00,0:00:10.00,Cover,,0,0,0,,%s\n", text)
	}
	return b.String()
}

// renderCover fills a w×h cover with the background, cropped to fit, and
// draws the text over it.
func renderCover(ctx context.Context, libDir string, background image.Image, w, h int, t coverText) (*image.RGBA, error) {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{17, 24, 39, 255}), image.Point{}, draw.Src)
	if background != nil {
		b := background.Bounds()
		scale := max(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
		sw, sh := int(float64(b.Dx())*scale+0.5), int(float64(b.Dy())*scale+0.5)
		dst := image.Rect((w-sw)/2, (h-sh)/2, (w-sw)/2+sw, (h-sh)/2+sh)
		xdraw.CatmullRom.Scale(out, dst, background, b, draw.Over, nil)
	}
	if strings.TrimSpace(t.title+t.subtitle) == "" {
		return out, nil
	}
	r, err := subtitlerender.Open(ctx, libDir, styles.Document{ASS: coverScript(t, w, h), Style: styles.Style{FontName: "Microsoft YaHei"}})
	if err != nil {
		return nil, err
	}
	defer r.Close()
	text, _, err := r.Render(0, w, h)
	if err != nil {
		return nil, err
	}
	draw.Draw(out, out.Bounds(), text, image.Point{}, draw.Over)
	return out, nil
}

// shadeZones darkens the parts a platform may hide, for the preview only.
func shadeZones(img *image.RGBA, zones []coverZone) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	shade := image.NewUniform(color.RGBA{0, 0, 0, 120})
	for _, z := range zones {
		r := image.Rect(int(z.x*float64(w)), int(z.y*float64(h)), int((z.x+z.w)*float64(w)), int((z.y+z.h)*float64(h)))
		draw.Draw(img, r, shade, image.Point{}, draw.Over)
	}
}

func decodePicture(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// timelineFrame composes one frame of the timeline at full size, without
// titles or captions: the cover draws its own text.
func (a *NativeApp) timelineFrame(at time.Duration) func(context.Context) (*image.RGBA, error) {
	p := &a.production
	clips, w, h := p.programInput(previewFull)
	look, adj, fps := "", sequenceAdjust{}, frameRate(sequenceFPS(0))
	if n := p.node(p.sequence); n != nil {
		look, fps = n.Look, frameRate(sequenceFPS(n.FPS))
		if n.Adjust != nil {
			adj = *n.Adjust
		}
	}
	ff := a.ffmpeg
	return func(ctx context.Context) (*image.RGBA, error) {
		if len(clips) == 0 || ff == "" {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		frames := make(chan programPicture, 1)
		k := fps.index(at)
		go renderProgram(ctx, ff, clips, w, h, look, adj, fps, k, k+1, make(chan *image.RGBA), frames, func() {})
		select {
		case pic := <-frames:
			return pic.img, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (a *NativeApp) openCover() {
	p := &a.production
	if a.busy || p.node(p.sequence) == nil {
		return
	}
	s := &p.cover
	s.open, s.err, s.previewKey = true, "", ""
	if s.size == 0 {
		s.size, s.position, s.color = 0.11, 1, "#FFFFFF"
	}
	if s.title == "" {
		s.title = a.projectName()
	}
	s.frame, s.frameAt = nil, p.playhead
	grab := a.timelineFrame(p.playhead)
	a.run(locales.StudioCover(), func(ctx context.Context) (func(), error) {
		frame, err := grab(ctx)
		return func() { s.frame, s.previewKey = frame, "" }, err
	})
}

func (s *coverState) backgroundImage() image.Image {
	if s.background != "" {
		if img, err := decodePicture(s.background); err == nil {
			return img
		}
	}
	if s.frame != nil {
		return s.frame
	}
	return nil
}

// refreshCoverPreview renders a small preview off the UI thread whenever
// the cover changes; a newer change replaces an older render.
func (a *NativeApp) refreshCoverPreview() {
	s := &a.production.cover
	plat := coverPlatforms[s.platform]
	key := fmt.Sprintf("%d|%s|%s|%d|%s|%g|%s|%p", s.platform, s.title, s.subtitle, s.position, s.color, s.size, s.background, s.frame)
	if key == s.previewKey || a.ffmpeg == "" {
		return
	}
	s.previewKey = key
	s.generation++
	gen, bg, text, libDir := s.generation, s.backgroundImage(), s.text(), filepath.Dir(a.ffmpeg)
	w, h := plat.w*720/max(plat.w, plat.h), plat.h*720/max(plat.w, plat.h)
	s.rendering = true
	render := func() {
		img, err := renderCover(context.Background(), libDir, bg, w, h, text)
		if err == nil {
			shadeZones(img, plat.zones)
		}
		a.batchUpdate(func() {
			if s.generation != gen {
				return
			}
			s.rendering = false
			if err != nil {
				s.err = err.Error()
				return
			}
			s.preview = ui.NewBitmap(img)
		})
	}
	// Without a window (in tests) the preview is drawn at once.
	if a.win == nil {
		render()
		return
	}
	go render()
}

func (a *NativeApp) exportCover() {
	s := &a.production.cover
	plat := coverPlatforms[s.platform]
	bg, text, libDir := s.backgroundImage(), s.text(), filepath.Dir(a.ffmpeg)
	name := fmt.Sprintf("%s-cover-%s.png", a.projectName(), plat.id)
	dir := a.production.graph.OutputDir
	a.run(locales.StudioCoverExport(), func(ctx context.Context) (func(), error) {
		path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: locales.StudioCoverExport(), DefaultPath: filepath.Join(dir, name), Filters: []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}}})
		if err != nil || path == "" {
			return nil, err
		}
		if !strings.EqualFold(filepath.Ext(path), ".png") {
			path += ".png"
		}
		img, err := renderCover(ctx, libDir, bg, plat.w, plat.h, text)
		if err != nil {
			return nil, err
		}
		if err = savePNG(path, img); err != nil {
			return nil, err
		}
		return func() { a.lastOutput, a.status = path, locales.StatusExported(filepath.Base(path)) }, nil
	})
}

// useCoverAsIntro renders the cover at the project frame and puts it before
// everything as a one-second still: every track moves later by that second.
func (a *NativeApp) useCoverAsIntro() {
	p := &a.production
	s := &p.cover
	n := p.node(p.sequence)
	if a.busy || n == nil {
		return
	}
	if vCount, aCount := sequenceTrackCounts(n); p.isLaneLocked(trackIDToLane(1, vCount, aCount)) {
		return
	}
	_, vw, vh := p.programInput(previewFull)
	w, h := sequenceFrame(n.Aspect, vw, vh)
	bg, text, libDir := s.backgroundImage(), s.text(), filepath.Dir(a.ffmpeg)
	ff, probe, stills := a.ffmpeg, a.probe, filepath.Join(a.dataRoot, "cache", "worker", "stills")
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%+v|%s|%p", w, h, text, s.background, s.frame)))
	png := filepath.Join(a.dataRoot, "cache", "worker", "covers", fmt.Sprintf("%x.png", sum[:10]))
	a.run(locales.StudioCoverIntro(), func(ctx context.Context) (func(), error) {
		img, err := renderCover(ctx, libDir, bg, w, h, text)
		if err != nil {
			return nil, err
		}
		if err = savePNG(png, img); err != nil {
			return nil, err
		}
		clip, err := stillClip(ctx, ff, stills, png)
		if err != nil {
			return nil, err
		}
		info, err := media.Probe(ctx, probe, clip)
		if err != nil {
			return nil, err
		}
		return func() {
			p.insertIntro(clip, locales.StudioCover(), info, time.Second)
			s.open = false
		}, nil
	})
}

func (p *productionState) insertIntro(path, name string, info media.Info, length time.Duration) {
	n := p.node(p.sequence)
	if n == nil {
		return
	}
	id := p.mediaNodeFor(path)
	p.node(id).Name = name
	p.recordAsset(id, path, info)
	input := slices.Index(n.Inputs, id)
	if input < 0 {
		input = len(n.Inputs)
		n.Inputs = append(n.Inputs, id)
	}
	for i := range p.clips {
		if !isCaption(p.clips[i]) && !p.isLaneLocked(p.clips[i].Track) {
			p.clips[i].Start += length
		}
	}
	vCount, aCount := sequenceTrackCounts(n)
	m := p.assets[id]
	p.clips = append(p.clips, timeline.Clip{Input: input, Name: name, Track: trackIDToLane(1, vCount, aCount), Start: 0, Length: length, Source: time.Duration(m.length) * time.Millisecond, Gain: 1, Speed: 1, Opacity: 1, Extra: &sequenceClip{}})
	p.noteEdit(locales.StudioCoverIntro())
	p.commitSequence()
	for i := range n.Markers {
		n.Markers[i].At += length.Milliseconds()
	}
	p.playhead = 0
	p.edit.Reveal(0)
}

func (a *NativeApp) pickCoverBackground() {
	s := &a.production.cover
	a.run(locales.StudioCoverPicture(), func(ctx context.Context) (func(), error) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.StudioCoverPicture(), Filters: []mygo.FileFilter{{Name: locales.StudioCoverPicture(), Extensions: []string{"png", "jpg", "jpeg", "webp"}}}})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		if _, err = decodePicture(paths[0]); err != nil {
			return nil, err
		}
		return func() { s.background, s.previewKey = paths[0], "" }, nil
	})
}

// generateCoverBackground asks the configured image service for a picture
// from the description and uses it as the background.
func (a *NativeApp) generateCoverBackground() {
	s := &a.production.cover
	prefs := a.settings
	if strings.TrimSpace(prefs.ImageEndpoint) == "" || strings.TrimSpace(prefs.ImageModel) == "" || strings.TrimSpace(s.prompt) == "" {
		s.err = locales.StudioCoverImageNeeded()
		return
	}
	plat := coverPlatforms[s.platform]
	req := imagegen.Request{Endpoint: prefs.ImageEndpoint, Model: prefs.ImageModel, Prompt: s.prompt, Size: imageSizeFor(plat.w, plat.h)}
	scope := imageCredentialScope(prefs.ImageEndpoint)
	dir := filepath.Join(a.dataRoot, "cache", "worker", "covers")
	s.generating, s.err = true, ""
	a.run(locales.StudioCoverGenerate(), func(ctx context.Context) (func(), error) {
		key, err := security.ReadKey(scope)
		if err == nil {
			req.Key = key
			req.Client, err = prefs.NetworkProxy.HTTPClient(0)
		}
		var data []byte
		if err == nil {
			data, err = imagegen.Generate(ctx, req)
		}
		var path string
		if err == nil {
			if _, _, decodeErr := image.Decode(bytes.NewReader(data)); decodeErr != nil {
				err = errors.New(locales.StudioCoverImageInvalid())
			}
		}
		if err == nil {
			sum := sha256.Sum256(data)
			path = filepath.Join(dir, fmt.Sprintf("ai-%x.img", sum[:10]))
			if err = os.MkdirAll(dir, 0700); err == nil {
				err = os.WriteFile(path, data, 0600)
			}
		}
		return func() {
			s.generating = false
			if err != nil {
				s.err = err.Error()
				return
			}
			s.background, s.previewKey = path, ""
		}, nil
	})
}

// imageSizeFor asks for the common size closest to the cover's shape.
func imageSizeFor(w, h int) string {
	switch {
	case w > h*5/4:
		return "1536x1024"
	case h > w*5/4:
		return "1024x1536"
	}
	return "1024x1024"
}

func imageCredentialScope(endpoint string) string {
	return "image:" + strings.TrimRight(strings.TrimSpace(endpoint), "/")
}

func (a *NativeApp) coverView(c *ui.Context) {
	s := &a.production.cover
	if !s.open {
		return
	}
	a.refreshCoverPreview()
	t := c.Theme()
	plat := coverPlatforms[s.platform]
	fixedDialog(c, &s.open, locales.StudioCover(), 980, 620, func() {
		ui.Row(c).Grow(1).MinHeight(0).Gap(em(c, 20)).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Gap(em(c, 8)).Children(func() {
				ui.Column(c).Grow(1).MinHeight(0).Background(ui.RGB(10, 10, 12)).Radius(em(c, 8)).Center().Padding(em(c, 12)).Children(func() {
					if s.preview != nil {
						ui.Image(c, s.preview).Fill().Fit(ui.Contain).Label(locales.StudioCoverPreview())
					} else {
						muted(c, locales.StudioCoverRendering())
					}
				})
				ui.Row(c).Gap(em(c, 8)).AlignItems(ui.Center).Shrink(0).Children(func() {
					metaPill(c, fmt.Sprintf("%d × %d", plat.w, plat.h), pillNeutral)
					muted(c, locales.StudioCoverZonesHint()).FontSize(em(c, captionSize)).Grow(1).MinWidth(0)
				})
			})
			ui.Scroll(c).Width(em(c, 340)).Shrink(0).MinHeight(0).Clip().Children(func() {
				ui.Column(c).Gap(em(c, 16)).Padding(0, scrollbarLane(c), 0, 0).Children(func() {
					var names []option
					for i, p := range coverPlatforms {
						names = append(names, option{fmt.Sprint(i), coverPlatformName(p.id)})
					}
					chosen := fmt.Sprint(s.platform)
					designField(c, locales.StudioCoverPlatform(), func() ui.Element {
						return idSelect(c, &chosen, names).Label(locales.StudioCoverPlatform()).OnChange(func() { fmt.Sscan(chosen, &s.platform) })
					})
					designField(c, locales.StudioCoverTitle(), func() ui.Element {
						return lobeTextArea(c, &s.title).Height(em(c, 64)).Label(locales.StudioCoverTitle())
					})
					designField(c, locales.StudioCoverSubtitle(), func() ui.Element {
						return lobeTextInput(c, &s.subtitle).Label(locales.StudioCoverSubtitle())
					})
					segmentedFill(c, &s.position, strings.Split(locales.StudioCoverPositions(), "|")...).Label(locales.StudioCoverPosition())
					ui.Row(c).Gap(em(c, 6)).AlignItems(ui.Center).Children(func() {
						muted(c, locales.StudioTitleColor()).FontSize(em(c, captionSize)).Grow(1)
						for _, hex := range stickerInks {
							sw := ui.ButtonBase(c.Key("cc-"+hex)).Size(em(c, 22), em(c, 22)).Radius(em(c, 6)).Center().Label(hex).Cursor(ui.CursorPointer).OnClick(func() { s.color = hex })
							if strings.EqualFold(s.color, hex) {
								sw.Border(2, t.Accent)
							} else {
								sw.Border(1, t.Border)
							}
							sw.Children(func() { ui.Box(c).Size(em(c, 12), em(c, 12)).Radius(em(c, 6)).Background(ui.Hex(hex)) })
						}
					})
					designField(c, locales.StudioCoverSize(), func() ui.Element {
						percent := s.size * 100
						return number(c, locales.StudioCoverSize(), &percent, 4, 25, 1, func() { s.size = percent / 100 })
					})
					dialogSection(c, locales.StudioCoverBackground(), nil, func() {
						bgLabel := locales.StudioCoverFrameAt(timeline.Clock(s.frameAt))
						if s.background != "" {
							bgLabel = filepath.Base(s.background)
						}
						elidedText(c, bgLabel).FontSize(em(c, captionSize))
						ui.Row(c).Gap(em(c, 8)).Children(func() {
							lobeButton(c, locales.StudioCoverPicture()).Grow(1).Disabled(a.busy).OnClick(a.pickCoverBackground)
							lobeQuietButton(c, locales.StudioCoverUseFrame()).Grow(1).Disabled(a.busy || s.background == "").OnClick(func() { s.background, s.previewKey = "", "" })
						})
					})
					dialogSection(c, locales.StudioCoverAI(), func() { infoHint(c, locales.StudioCoverAIHint()) }, func() {
						designField(c, locales.StudioCoverImageEndpoint(), func() ui.Element {
							return lobeTextInput(c, &a.settings.ImageEndpoint).Placeholder("https://api.openai.com/v1").Label(locales.StudioCoverImageEndpoint()).OnChange(a.saveSettings)
						})
						designField(c, locales.StudioCoverImageModel(), func() ui.Element {
							return lobeTextInput(c, &a.settings.ImageModel).Placeholder("gpt-image-1").Label(locales.StudioCoverImageModel()).OnChange(a.saveSettings)
						})
						designField(c, "API Key", func() ui.Element {
							return lobeTextInput(c, &s.imageKey).Password().Placeholder(locales.TranslationKeyPlaceholder()).Label("API Key").OnChange(func() {
								if strings.TrimSpace(s.imageKey) != "" && strings.TrimSpace(a.settings.ImageEndpoint) != "" {
									if err := security.SaveKey(imageCredentialScope(a.settings.ImageEndpoint), strings.TrimSpace(s.imageKey)); err != nil {
										s.err = err.Error()
									}
								}
							})
						})
						designField(c, locales.StudioCoverPrompt(), func() ui.Element {
							return lobeTextArea(c, &s.prompt).Height(em(c, 64)).Label(locales.StudioCoverPrompt())
						})
						lobeButton(c, locales.StudioCoverGenerate()).FillWidth().Disabled(a.busy || s.generating).OnClick(a.generateCoverBackground)
					})
				})
			})
		})
		if s.err != "" {
			ui.Text(c, s.err).TextColor(t.Danger).Wrap().Shrink(0)
		}
	}, func() {
		ui.Spacer(c)
		lobeButton(c, locales.StudioCoverIntro()).Tooltip(locales.StudioCoverIntroHint()).Disabled(a.busy).OnClick(a.useCoverAsIntro)
		stylePrimaryDisabled(c, lobePrimaryButton(c, locales.StudioCoverExport()), a.busy).OnClick(a.exportCover)
	})
}
