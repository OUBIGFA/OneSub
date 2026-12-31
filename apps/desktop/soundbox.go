package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/google/uuid"
)

// Only stable IDs and editable parameters belong to a project. Library audio,
// model weights and multi-track documents live in the active Mirli profile.
type soundDraft struct {
	Mode, Selected, Voice, Story, Book, Title, Reference, Language string
	SFX, Music, Speech, Conversion, Separation, Recognition        soundForm
	Script, VoiceName, Stems                                       string
	Merge                                                          bool
	Track, Offset, Gain                                            float64
	Muted, Solo                                                    bool
	Builder                                                        string
	ChapterTitle, ChapterText                                      string
}

func (d *soundDraft) readTrack(s soundbox.Studio) {
	d.Gain, d.Muted, d.Solo = 0, false, false
	if d.Story != s.ID {
		return
	}
	for _, track := range s.Tracks {
		if track.Index == int(d.Track) {
			d.Gain, d.Muted, d.Solo = track.Gain, track.Muted, track.Soloed
			return
		}
	}
}

type soundForm struct {
	Model, Prompt, Negative, Lyrics, Tags, Seed, Steps, CFG, Edit, Name string
	Duration, Variations, Start, End, Strength                          float64
	Loop                                                                bool
}

func (d *soundDraft) form() *soundForm {
	switch d.Mode {
	case "music":
		return &d.Music
	case "tts":
		return &d.Speech
	case "vc":
		return &d.Conversion
	case "sep":
		return &d.Separation
	case "asr":
		return &d.Recognition
	}
	return &d.SFX
}
func (a *NativeApp) soundDraft() *soundDraft {
	a.initProduction()
	g := &a.production.graph
	if g.Sound == nil {
		g.Sound = &soundDraft{Mode: "sfx", Builder: "music"}
	}
	return g.Sound
}

type soundPanel struct {
	engine                                      soundbox.Engine
	health                                      soundbox.Health
	models                                      []soundbox.Model
	voices, stories, books, trash               []soundbox.Entry
	jobs                                        []soundbox.Job
	library                                     soundbox.Page
	studio                                      soundbox.Studio
	query, sort, tag                            string
	favorites                                   bool
	offset                                      int
	split                                       float32
	cancel                                      context.CancelFunc
	progress                                    float64
	message, failure                            string
	selected                                    soundbox.Sound
	name, tags, op, character, loudness, manage string
	start, end, value                           float64
}

func (p *soundPanel) busy() bool  { return p.cancel != nil }
func (p *soundPanel) ready() bool { return p.health.Version != "" }
func (p *soundPanel) model(id string) soundbox.Model {
	for _, m := range p.models {
		if m.ID == id {
			return m
		}
	}
	return soundbox.Model{}
}
func (p *soundPanel) selectTake(d *soundDraft, s soundbox.Sound) {
	d.Selected = s.ID
	p.selected = s
	p.name, p.tags = s.Name, strings.Join(s.Tags, ", ")
	p.start, p.end = 0, s.Duration
	if s.Loop != nil {
		p.start, p.end = s.Loop.Start, s.Loop.End
	}
}

// The library belongs to the Mirli profile. The selection and track belong
// to one OneSub project, including when a new file replaces the workbench.
func (p *soundPanel) clearProject() {
	p.selected, p.studio = soundbox.Sound{}, soundbox.Studio{}
	p.name, p.tags, p.failure, p.message = "", "", "", ""
}
func (p *soundPanel) filters() string {
	q := url.Values{"limit": {"50"}, "offset": {strconv.Itoa(p.offset)}}
	for k, v := range map[string]string{"q": p.query, "tag": p.tag, "sort": p.sort} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if p.favorites {
		q.Set("favorite", "true")
	}
	return "sounds?" + q.Encode()
}

// Unlike the voice and export slots this task owns no subtitle state.
// Never attach a late result or a preview to a different project.
type soundWork func(context.Context, soundbox.Client) (func(), error)

func (a *NativeApp) runSound(label string, work soundWork) {
	p := &a.sound
	if p.busy() {
		return
	}
	d := a.soundDraft()
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.failure, p.message, p.progress = cancel, "", label, 0
	go func() {
		apply, err := work(ctx, soundbox.Local())
		cancel()
		a.dispatchUI(func() {
			p.cancel = nil
			p.message = ""
			if d == a.production.graph.Sound {
				if apply != nil {
					apply()
				}
				if errors.Is(err, context.Canceled) {
					p.message = locales.StatusCancelled()
				} else if err != nil {
					p.failure = err.Error()
				} else if p.message == "" {
					p.message = locales.StatusDone()
				}
			} else if a.studioPage == soundPage && !a.quitAfterTask && a.win != nil {
				a.soundConnect(false)
			}
			if a.quitAfterTask && !a.anyTaskRunning() && !a.hasActiveModelDownloads() {
				a.quitAfterTask = false
				a.requestExit()
			}
		})
	}()
}
func (a *NativeApp) soundProgress(j soundbox.Job) {
	a.dispatchUI(func() { a.sound.progress = j.Progress; a.sound.message = strings.TrimSpace(j.Phase + "  " + j.Message) })
}
func (a *NativeApp) soundConnect(install bool) {
	p := &a.sound
	if p.busy() {
		return
	}
	root := a.dataRoot
	d := a.soundDraft()
	filters := p.filters()
	selected, story := d.Selected, d.Story
	a.runSound(locales.SfxConnect(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		if install {
			last := -1
			if err := soundbox.Prepare(ctx, root, func(v models.Progress) {
				pc := int(100 * v.Done / max(1, v.Total))
				if pc != last {
					last = pc
					a.soundProgress(soundbox.Job{Progress: float64(pc) / 100, Message: v.File})
				}
			}); err != nil {
				return nil, err
			}
		}
		health, err := p.engine.Connect(ctx, root, c)
		if err != nil {
			if errors.Is(err, soundbox.ErrMissing) {
				err = nil
			}
			return func() { p.health = soundbox.Health{}; p.message = locales.SfxSetupHint() }, err
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		models, err := c.Models(ctx)
		if err != nil {
			return nil, err
		}
		var voices, stories, books []soundbox.Entry
		var trash struct{ Items []soundbox.Entry }
		var jobs []soundbox.Job
		var page soundbox.Page
		for _, r := range []struct {
			path string
			out  any
		}{{filters, &page}, {"voices", &voices}, {"stories", &stories}, {"audiobooks", &books}, {"trash", &trash}, {"jobs?limit=50", &jobs}} {
			if err := c.Do(ctx, "GET", r.path, nil, r.out); err != nil {
				return nil, err
			}
		}
		var studio soundbox.Studio
		if story != "" && slices.ContainsFunc(stories, func(s soundbox.Entry) bool { return s.ID == story }) {
			studio, err = c.Studio(ctx, story)
			if err != nil {
				return nil, err
			}
		}
		var take soundbox.Sound
		if selected != "" {
			if i := slices.IndexFunc(page.Items, func(s soundbox.Sound) bool { return s.ID == selected }); i >= 0 {
				take = page.Items[i]
			} else {
				if err := c.Do(ctx, "GET", "sounds/"+url.PathEscape(selected), nil, &take); err != nil && !strings.Contains(err.Error(), "404 Not Found") {
					return nil, err
				}
			}
		}
		return func() {
			p.health, p.models, p.voices, p.stories, p.books, p.trash, p.jobs, p.library = health, models, voices, stories, books, trash.Items, jobs, page
			if selected == d.Selected {
				p.selectTake(d, take)
			}
			if story == d.Story {
				p.studio = studio
				d.readTrack(studio)
			}
			p.message = fmt.Sprintf("Mirli %s · %s", health.Version, strings.ToUpper(health.Device))
		}, nil
	})
}

func (a *NativeApp) soundLibrary(reset bool) {
	p := &a.sound
	if reset {
		p.offset = 0
	}
	path := p.filters()
	a.runSound(locales.SfxLibrary(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		var page soundbox.Page
		err := c.Do(ctx, "GET", path, nil, &page)
		if err != nil {
			return nil, err
		}
		return func() { p.library = page }, nil
	})
}

func (a *NativeApp) soundResult(d *soundDraft, id string) func() {
	return func() {
		if id != "" {
			d.Selected = id
			a.sound.offset = 0
			a.sound.query, a.sound.tag, a.sound.sort = "", "", "newest"
			a.sound.favorites = false
		}
		if !a.quitAfterTask {
			a.soundConnect(false)
		}
	}
}
func (a *NativeApp) soundJob(path string, body soundbox.Body) {
	d := a.soundDraft()
	a.runSound(locales.SfxRun(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		j, err := c.Run(ctx, path, body, a.soundProgress)
		if err != nil {
			return nil, err
		}
		id := j.Result.SoundID
		if len(j.Result.Sounds) > 0 {
			id = j.Result.Sounds[0]
		}
		return a.soundResult(d, id), nil
	})
}
func (a *NativeApp) soundChange(method, path string, body soundbox.Body, apply func(soundbox.Entry)) {
	a.runSound(locales.SfxUpdate(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		var r soundbox.Entry
		if err := c.Do(ctx, method, path, body, &r); err != nil {
			return nil, err
		}
		return func() {
			if apply != nil {
				apply(r)
			}
			if !a.quitAfterTask {
				a.soundConnect(false)
			}
		}, nil
	})
}
func (a *NativeApp) soundImport(paths []string) {
	if !a.sound.ready() {
		a.sound.failure = locales.SfxSetupHint()
		return
	}
	d := a.soundDraft()
	ff, root := a.ffmpeg, a.dataRoot
	a.runSound(locales.SfxImport(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		if len(paths) == 0 {
			var err error
			paths, err = a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.SfxImport(), Multiple: true})
			if err != nil || len(paths) == 0 {
				return nil, err
			}
		}
		var s soundbox.Sound
		for i, path := range paths {
			a.soundProgress(soundbox.Job{Progress: float64(i) / float64(len(paths)), Message: filepath.Base(path)})
			var err error
			s, err = importSound(ctx, c, ff, root, path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
			}
		}
		return a.soundResult(d, s.ID), nil
	})
}

func soundTags(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, func(c rune) bool { return c == ',' || c == '，' || c == '\n' }) {
		if tag := strings.TrimSpace(part); tag != "" {
			out = append(out, tag)
		}
	}
	return out
}
func (f soundForm) generation(m soundbox.Model, source string) (soundbox.Body, error) {
	b := soundbox.Body{"prompt": strings.TrimSpace(f.Prompt), "model": m.ID, "duration_s": f.Duration, "variations": int(f.Variations), "loop": f.Loop}
	if f.Tags != "" {
		b["tags"] = soundTags(f.Tags)
	}
	if f.Name != "" {
		b["track_name"] = f.Name
	}
	if m.Supports["lyrics"] {
		b["lyrics"] = f.Lyrics
	}
	if m.Supports["negative_prompt"] {
		b["negative_prompt"] = f.Negative
	}
	for _, param := range []struct{ k, v string }{{"steps", f.Steps}, {"seed", f.Seed}, {"cfg", f.CFG}} {
		if !m.Supports[param.k] || strings.TrimSpace(param.v) == "" {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(param.v), 64)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", param.k, err)
		}
		b[param.k] = v
	}
	if f.Edit != "" {
		if !m.Supports[f.Edit] || source == "" {
			return nil, errors.New(locales.SfxChoose())
		}
		b["source_sound_id"], b["edit"] = source, f.Edit
		switch f.Edit {
		case "cover":
			b["edit_options"] = soundbox.Body{"cover_strength": f.Strength}
		case "repaint":
			b["edit_options"] = soundbox.Body{"repaint_start_s": f.Start, "repaint_end_s": f.End, "repaint_strength": f.Strength}
		}
	}
	return b, nil
}
func soundLines(script string) []string {
	lines := []string{}
	for _, text := range strings.Split(script, "\n") {
		if text = strings.TrimSpace(text); text != "" {
			lines = append(lines, text)
		}
	}
	return lines
}

func (a *NativeApp) generateSound() {
	d := a.soundDraft()
	f := *d.form()
	m := a.sound.model(f.Model)
	id := d.Selected
	switch d.Mode {
	case "sfx", "music":
		body, err := f.generation(m, id)
		if err != nil {
			a.sound.failure = err.Error()
			return
		}
		a.soundJob("generate", body)
	case "tts":
		var lines []soundbox.Body
		for _, text := range soundLines(d.Script) {
			line := soundbox.Body{"text": text}
			if d.Voice != "" {
				line["voice_id"] = d.Voice
			}
			lines = append(lines, line)
		}
		a.soundJob("speak", soundbox.Body{"model": m.ID, "lines": lines})
	case "vc":
		a.soundJob("convert", soundbox.Body{"source_sound_id": id, "model": m.ID, "voice_id": d.Voice})
	case "sep":
		body := soundbox.Body{"source_sound_id": id, "model": m.ID}
		if d.Stems != "" {
			rest := "discard"
			if d.Merge {
				rest = "merge"
			}
			body["stems"] = soundbox.Body{"keep": soundTags(d.Stems), "rest": rest}
		}
		a.soundJob("separate", body)
	case "asr":
		path := "transcribe?" + url.Values{"model": {m.ID}, "sound_id": {id}, "language": {d.Language}}.Encode()
		a.runSound(locales.SfxAsr(), func(ctx context.Context, c soundbox.Client) (func(), error) {
			var result struct{ Text string }
			if err := c.Do(ctx, "POST", path, nil, &result); err != nil {
				return nil, err
			}
			return func() { d.Recognition.Prompt = result.Text }, nil
		})
	}
}

func (a *NativeApp) soundPreview() {
	if a.studioPage != soundPage || !a.sound.ready() {
		return
	}
	p := &a.production
	if p.monitorPlayer != nil && p.monitorID == "mirli:"+a.sound.selected.ID {
		p.toggleMonitor()
		return
	}
	a.useSound("preview")
}

func (a *NativeApp) useSound(action string) {
	s := a.sound.selected
	if s.ID == "" {
		return
	}
	probe, root := a.probe, a.dataRoot
	a.runSound(s.Name, func(ctx context.Context, c soundbox.Client) (func(), error) {
		dir := filepath.Join(root, "sounds")
		if action == "preview" {
			dir = filepath.Join(root, "cache", "soundbox")
		}
		if action == "export" {
			paths, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: locales.RecognitionChooseFolder(), Directory: true})
			if err != nil || len(paths) == 0 {
				return nil, err
			}
			dir = paths[0]
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		stem := uuid.NewString()
		if action == "preview" {
			stem = uuid.NewSHA1(uuid.NameSpaceURL, []byte(s.ID)).String()
		}
		if action == "export" {
			if name := filepath.Base(s.Name); filepath.IsLocal(name) && !strings.ContainsAny(name, "<>:\"/\\|?*") && name != "." {
				stem = strings.TrimSuffix(name, ".wav")
			}
		}
		path := filepath.Join(dir, stem+".wav")
		if _, err := os.Stat(path); action != "preview" || err != nil {
			if err := c.Export(ctx, s.ID, path); err != nil {
				return nil, err
			}
		}
		info, err := media.Probe(ctx, probe, path)
		if err != nil {
			return nil, err
		}
		return func() {
			switch action {
			case "preview":
				if a.studioPage != soundPage || a.sound.selected.ID != s.ID {
					return
				}
				a.showStudioMedia("mirli:"+s.ID, path, info)
				if a.production.monitorPlayer != nil {
					a.production.toggleMonitor()
				}
			case "export":
				a.lastOutput = path
				a.sound.message = path
			default:
				a.placeSound(s.Name, path, info, action == "track")
			}
		}, nil
	})
}

func (a *NativeApp) placeSound(name, path string, info media.Info, track bool) {
	p := &a.production
	a.initProduction()
	// This path can run from a background Soundbox job before the workbench
	// owns a window.  Use a stable initial fit here.  The visible timeline
	// recalculates its viewport when the edit workspace is rendered.
	a.prepareTimeline(750, true)
	targets := p.graph.Targets
	p.add("media")
	id := p.selected
	n := p.node(id)
	n.Path, n.Name = path, name
	p.graph.Targets = targets
	p.recordAsset(id, path, info)
	p.assetID = id
	if track {
		count := len(p.clips)
		p.place(id, 2, p.playhead)
		if len(p.clips) == count {
			a.sound.failure = locales.SfxTrackLocked()
			return
		}
	}
	a.sound.message = locales.SfxAdded()
}

func (a *NativeApp) soundClone(sample bool) {
	d := a.soundDraft()
	body := soundbox.Body{"source_sound_id": d.Selected, "reference_text": d.Reference}
	path := "voices"
	if sample {
		path += "/" + url.PathEscape(d.Voice) + "/samples"
	} else {
		body["name"] = d.VoiceName
		body["kind"] = "clone"
	}
	a.runSound(locales.StudioVoiceClone(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageWarning, Title: locales.VoiceConsentTitle(), Message: locales.VoiceConsentMessage(), Detail: locales.VoiceConsentDetail(), Buttons: []string{locales.VoiceConsentConfirm(), locales.ActionCancel()}, CancelButton: 1})
		if err != nil || result.Button != 0 {
			return nil, err
		}
		var v soundbox.Entry
		if err := c.Do(ctx, "POST", path, body, &v); err != nil {
			return nil, err
		}
		return func() {
			if !sample {
				d.Voice = v.ID
			}
			a.soundConnect(false)
		}, nil
	})
}

func (a *NativeApp) soundModelDownload(m soundbox.Model) {
	a.runSound(m.Name, func(ctx context.Context, c soundbox.Client) (func(), error) {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Title: m.Name, Message: m.License.Name, Detail: m.License.Note + "\n" + m.License.URL, Buttons: []string{locales.StudioDownloadModel(), locales.ActionCancel()}, CancelButton: 1})
		if err != nil || result.Button != 0 {
			return nil, err
		}
		path := "models/" + url.PathEscape(m.ID) + "/download"
		if m.Status == "needs_runtime" {
			path = "models/audiocpp/engine/install"
		}
		if _, err := c.Run(ctx, path, nil, a.soundProgress); err != nil {
			return nil, err
		}
		return func() { a.soundConnect(false) }, nil
	})
}

func (a *NativeApp) soundEnable(id string) {
	a.runSound(locales.SfxEnable(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		if err := c.Enable(ctx, id); err != nil {
			return nil, err
		}
		return func() { a.soundConnect(false) }, nil
	})
}
