package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func optionalID(id string) any {
	if id == "" {
		return nil
	}
	return id
}
func (a *NativeApp) soundVoiceDetails(d *soundDraft) {
	p := &a.sound
	soundButton(l.SfxVoiceImport(), p.busy(), func() {
		a.runSound(l.SfxVoiceImport(), func(ctx context.Context, c soundbox.Client) (func(), error) {
			files, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: l.SfxVoiceImport()})
			if err != nil || len(files) == 0 {
				return nil, err
			}
			if ok, err := a.soundVoiceConsent(); err != nil || !ok {
				return nil, err
			}
			raw, err := os.ReadFile(files[0])
			if err != nil {
				return nil, err
			}
			var voice soundbox.Entry
			if err = c.Do(ctx, "POST", "voices/import", json.RawMessage(raw), &voice); err != nil {
				return nil, err
			}
			return func() { d.Voice = voice.ID; p.voiceID = ""; a.refreshSounds() }, nil
		})
	})
	for _, v := range p.voices {
		if v.ID != d.Voice {
			continue
		}
		if p.voiceID != v.ID {
			p.voiceID, p.voiceName, p.voiceNotes, p.voiceModel, p.sampleID = v.ID, v.Name, v.Notes, v.Model, ""
		}
		soundText(l.SfxName(), &p.voiceName, "", false)
		soundText(l.SfxNotes(), &p.voiceNotes, "", true)
		soundButton(l.SfxVoiceExport(), p.busy(), func() { a.saveSoundDocument("voices/"+url.PathEscape(v.ID)+"/export", "voice.soundbox-voice.json") })
		if v.Kind == "clone" {
			opts := []option{{"", l.SfxDefault()}}
			for _, m := range p.models {
				if m.Task == "tts" && m.Supports["voice_reference"] {
					opts = append(opts, option{m.ID, m.Name})
				}
			}
			soundChoice(l.SfxModel(), &p.voiceModel, opts)
			var samples []option
			for i, s := range v.Samples {
				samples = append(samples, option{s.ID, fmt.Sprintf("%s %d", l.SfxReference(), i+1)})
			}
			if len(samples) > 0 {
				if p.sampleID == "" {
					p.sampleID, p.sampleText = v.Samples[0].ID, v.Samples[0].Text
				}
				idSelect(&p.sampleID, samples).Label(l.SfxReference()).OnChange(viewAction(func() {
					for _, s := range v.Samples {
						if s.ID == p.sampleID {
							p.sampleText = s.Text
						}
					}
				}))
				soundText(l.SfxSampleText(), &p.sampleText, "", true)
				if len(samples) > 1 {
					soundButton(l.SfxSampleRemove(), p.busy(), func() {
						a.confirmSoundRemoval("voices/"+url.PathEscape(v.ID)+"/samples/"+url.PathEscape(p.sampleID), l.SfxSampleRemove(), v.Name, func() { p.voiceID = "" })
					})
				}
			}
		}
		soundButton(l.SfxApplyVoice(), p.busy() || strings.TrimSpace(p.voiceName) == "", func() {
			b := soundbox.Body{"name": p.voiceName, "notes": p.voiceNotes}
			if v.Kind == "clone" {
				b["model_id"] = optionalID(p.voiceModel)
				if p.sampleID != "" {
					b["samples"] = []soundbox.Body{{"id": p.sampleID, "reference_text": p.sampleText}}
				}
			}
			a.soundChange("PATCH", "voices/"+url.PathEscape(v.ID), b, func(soundbox.Entry) { p.voiceID = "" })
		})
		soundButton(l.SfxDeleteVoice(), p.busy(), func() {
			a.confirmSoundRemoval("voices/"+url.PathEscape(v.ID), l.SfxDeleteVoice(), v.Name, func() { p.voiceID = ""; d.Voice = "" })
		})
		break
	}
}

type bookLine struct {
	ID, Text, Status string
	Character        string `json:"character_id"`
	Sound            string `json:"sound_id"`
	Locked           bool
}
type bookBed struct {
	ID, Label, Kind, Mode string
	Gain                  float64 `json:"gain_db"`
	FadeIn                float64 `json:"fade_in_s"`
	FadeOut               float64 `json:"fade_out_s"`
	Loop, Stale           bool
	Duck                  *struct {
		Depth float64 `json:"depth_db"`
	}
}
type bookTake struct {
	ID       string
	Sound    string `json:"sound_id"`
	Selected bool
}
type bookEditor struct {
	split                  float64
	find, replace, version string
	versions               []struct {
		ID, Label string
		Created   string `json:"created_at"`
	}
	beds                         []bookBed
	bed                          bookBed
	duck                         bool
	depth                        float64
	rules                        []struct{ ID, Term, Replacement string }
	role, roleVoice, rule, added string
	takes                        []bookTake
	takeLine                     string
	source, link, classic, text  string
	classics                     struct{ Works []soundbox.Entry }
	ID, Title, Author            string
	savedModel                   string
	Settings                     struct {
		Cast     string `json:"cast_mode"`
		Dialogue bool   `json:"dialogue_only"`
		Pacing   struct {
			Paragraph float64 `json:"paragraph_gap_s"`
			Heading   float64 `json:"heading_gap_s"`
			Scene     float64 `json:"scene_break_s"`
		}
		Model    string `json:"model_id"`
		Narrator string `json:"narrator_voice_id"`
	}
	Chapters, Characters                                          []soundbox.Entry
	chapter, chapterTitle, character, term, alias, format, master string
	lines                                                         []bookLine
	runs, exports                                                 []soundbox.Entry
	preview                                                       struct {
		ID       string
		Metadata struct{ Title, Author string }
		Sections []struct{ Title string }
	}
	files bool
}

func (b *bookEditor) load(ctx context.Context, c soundbox.Client, book, chapter string) error {
	path := "audiobooks/" + url.PathEscape(book)
	if err := c.Do(ctx, "GET", path, nil, b); err != nil {
		return err
	}
	b.savedModel = b.Settings.Model
	for _, ch := range b.Chapters {
		if ch.ID == chapter || b.chapter == "" {
			b.chapter, b.chapterTitle = ch.ID, ch.Title
		}
	}
	if b.chapter != "" {
		if err := c.Do(ctx, "GET", path+"/chapters/"+url.PathEscape(b.chapter)+"/paragraphs", nil, &b.lines); err != nil {
			return err
		}
	}
	if err := c.Do(ctx, "GET", path+"/renders", nil, &b.runs); err != nil {
		return err
	}
	if b.chapter != "" {
		if err := c.Do(ctx, "GET", path+"/beds?chapter_id="+url.QueryEscape(b.chapter), nil, &b.beds); err != nil {
			return err
		}
	}
	if err := c.Do(ctx, "GET", path+"/pronunciations", nil, &b.rules); err != nil {
		return err
	}
	if err := c.Do(ctx, "GET", path+"/snapshots", nil, &b.versions); err != nil {
		return err
	}
	return c.Do(ctx, "GET", path+"/exports", nil, &b.exports)
}
func (a *NativeApp) bookImportView(d *soundDraft) {
	p := &a.sound
	b := &p.book
	idSelect(&b.source, []option{{"", l.SfxBookFile()}, {"text", l.SfxBookPaste()}, {"url", l.SfxBookLink()}, {"classic", l.SfxBookClassic()}}).Label(l.SfxBookImport())
	disabled := p.busy()
	switch b.source {
	case "text":
		soundText(l.SfxBookPaste(), &b.text, "", true)
		disabled = disabled || strings.TrimSpace(b.text) == ""
	case "url":
		soundText(l.SfxBookLink(), &b.link, "https://", false)
		disabled = disabled || strings.TrimSpace(b.link) == ""
	case "classic":
		var works []option
		for _, work := range b.classics.Works {
			works = append(works, option{work.ID, work.Title})
		}
		if len(works) > 0 {
			soundChoice(l.SfxBookClassic(), &b.classic, works)
		}
	}
	soundButton(l.SfxBookImport(), disabled, func() {
		source := b.source
		if source == "classic" && b.classic == "" {
			a.runSound(l.SfxBookClassic(), func(ctx context.Context, c soundbox.Client) (func(), error) {
				var result bookEditor
				if err := c.Do(ctx, "GET", "audiobooks/classics", nil, &result.classics); err != nil {
					return nil, err
				}
				return func() { b.classics = result.classics }, nil
			})
			return
		}
		if source != "" {
			body := map[string]soundbox.Body{"text": {"text": b.text}, "url": {"url": b.link}, "classic": {"id": b.classic}}[source]
			a.runSound(l.SfxBookImport(), func(ctx context.Context, c soundbox.Client) (func(), error) {
				var result bookEditor
				if err := c.Do(ctx, "POST", "audiobooks/import/"+source, body, &result.preview); err != nil {
					return nil, err
				}
				return func() { b.preview = result.preview }, nil
			})
			return
		}
		a.runSound(l.SfxBookImport(), func(ctx context.Context, c soundbox.Client) (func(), error) {
			names, err := a.openDialog(mygo.OpenDialogOptions{Parent: a.win, Title: l.SfxBookImport()})
			if err != nil || len(names) == 0 {
				return nil, err
			}
			f, err := os.Open(names[0])
			if err != nil {
				return nil, err
			}
			defer f.Close()
			var result bookEditor
			if err = c.Do(ctx, "POST", "audiobooks/import/parse?filename="+url.QueryEscape(filepath.Base(names[0])), f, &result.preview); err != nil {
				return nil, err
			}
			return func() { b.preview = result.preview }, nil
		})
	})
	if b.preview.ID != "" {
		soundText(l.SfxBook(), &b.preview.Metadata.Title, "", false)
		soundText(l.SfxBookAuthor(), &b.preview.Metadata.Author, "", false)
		for _, section := range b.preview.Sections {
			elidedText(section.Title)
		}
		soundButton(l.SfxBookCommit(), p.busy(), func() {
			body := soundbox.Body{"preview_id": b.preview.ID, "edits": soundbox.Body{"metadata": soundbox.Body{"title": b.preview.Metadata.Title, "author": b.preview.Metadata.Author}}}
			a.soundChange("POST", "audiobooks/import/commit", body, func(e soundbox.Entry) { d.Book = e.ID; d.Chapter = ""; b.preview.ID = "" })
		})
	}
}
func (a *NativeApp) bookEditView(d *soundDraft, path string) {
	p, b := &a.sound, &a.sound.book
	if b.ID != d.Book {
		return
	}
	busy := p.busy()
	soundText(l.SfxBook(), &b.Title, "", false)
	soundText(l.SfxBookAuthor(), &b.Author, "", false)
	soundChoice(l.SfxModel(), &b.Settings.Model, p.modelOptions("tts"))
	canRead := b.Settings.Model == b.savedModel && localMirliVoice(p.model(b.savedModel))
	soundChoice(l.SfxBookReader(), &b.Settings.Narrator, p.voiceOptions("", false))
	multi := b.Settings.Cast == "multi"
	inlineSwitch(&multi, l.SfxMultiCast()).OnChange(viewAction(func() {
		b.Settings.Cast = "single"
		if multi {
			b.Settings.Cast = "multi"
		}
	}))
	inlineSwitch(&b.Settings.Dialogue, l.SfxQuotesOnly())
	soundRow(func() {
		soundNumber(l.SfxParaGap(), &b.Settings.Pacing.Paragraph, 0, 30, .1)
		soundNumber(l.SfxTitleGap(), &b.Settings.Pacing.Heading, 0, 30, .1)
		soundNumber(l.SfxSceneGap(), &b.Settings.Pacing.Scene, 0, 30, .1)
	})
	soundButton(l.SfxBookSave(), busy || strings.TrimSpace(b.Title) == "", func() {
		a.soundChange("PATCH", path, soundbox.Body{"title": b.Title, "author": b.Author, "settings": soundbox.Body{"cast_mode": b.Settings.Cast, "dialogue_only": b.Settings.Dialogue, "pacing": b.Settings.Pacing, "model_id": optionalID(b.Settings.Model), "narrator_voice_id": optionalID(b.Settings.Narrator)}}, nil)
	})
	if b.Settings.Model != b.savedModel {
		muted(l.SfxBookSaveModel())
	}
	soundButton(l.SfxBookVersion(), busy, func() { a.soundChange("POST", path+"/snapshots", soundbox.Body{"label": b.Title}, nil) })
	if len(b.versions) > 0 {
		var opts []option
		for _, v := range b.versions {
			opts = append(opts, option{v.ID, v.Created + " · " + v.Label})
		}
		idSelect(&b.version, opts, l.SfxBookVersion()).Label(l.SfxBookVersion())
		soundButton(l.SfxBookRestore(), busy || b.version == "", func() {
			a.bookTextChange(path, path+"/snapshots/"+url.PathEscape(b.version)+"/restore", nil)
		})
	}
	soundText(l.SfxBookFind(), &b.find, "", false)
	soundText(l.SfxBookReplace(), &b.replace, "", false)
	soundButton(l.SfxBookReplaceAll(), busy || b.find == "", func() { a.bookTextChange(path, path+"/replace", soundbox.Body{"find": b.find, "replace": b.replace}) })
	stepHeading(3, l.SfxChapter())
	if len(b.Chapters) > 0 {
		opts := []option{}
		for _, v := range b.Chapters {
			opts = append(opts, option{v.ID, v.Title})
		}
		idSelect(&d.Chapter, opts).Label(l.SfxChapter()).Disabled(busy).OnChange(viewAction(func() { d.Paragraph = ""; a.refreshSounds() }))
		var ids []string
		for _, ch := range b.Chapters {
			ids = append(ids, ch.ID)
		}
		a.bookOrder(path+"/chapters/reorder", ids, b.chapter)
		soundText(l.SfxChapter(), &b.chapterTitle, "", false)
		chapterPath := path + "/chapters/" + url.PathEscape(b.chapter)
		soundButton(l.SfxBookSave(), busy, func() { a.soundChange("PATCH", chapterPath, soundbox.Body{"title": b.chapterTitle}, nil) })
		soundText(l.SfxBookAddParagraph(), &b.added, "", true)
		soundButton(l.SfxBookAddParagraph(), busy || strings.TrimSpace(b.added) == "", func() {
			a.soundChange("POST", chapterPath+"/paragraphs", soundbox.Body{"text": b.added}, func(e soundbox.Entry) { d.Paragraph = e.ID })
		})
		for _, ch := range b.Chapters {
			if ch.ID == b.chapter && ch.StoryID != "" {
				soundButton(l.SfxInsertStudio(), busy, func() { a.insertBookStory(ch.StoryID) })
			}
		}
	}
	if len(b.lines) > 0 {
		var options []option
		index := 0
		for i, v := range b.lines {
			options = append(options, option{v.ID, fmt.Sprintf("%d · %s", i+1, v.Text)})
			if v.ID == d.Paragraph {
				index = i
			}
		}
		line := &b.lines[index]
		d.Paragraph = line.ID
		idSelect(&d.Paragraph, options).Label(l.SfxBookParagraph()).OnChange(viewAction(func() { b.split = 1 }))
		var ids []string
		for _, ln := range b.lines {
			ids = append(ids, ln.ID)
		}
		a.bookOrder(path+"/chapters/"+url.PathEscape(b.chapter)+"/paragraphs/reorder", ids, line.ID)
		soundText(l.SfxBookParagraph(), &line.Text, "", true)
		cast := []option{{"", l.SfxBookReader()}}
		for _, v := range b.Characters {
			cast = append(cast, option{v.ID, v.Name})
		}
		soundChoice(l.SfxBookCast(), &line.Character, cast)
		inlineSwitch(&line.Locked, l.SfxBookLock())
		target := path + "/paragraphs/" + url.PathEscape(line.ID)
		soundRow(func() {
			soundButton(l.SfxBookSave(), busy, func() {
				a.soundChange("PATCH", target, soundbox.Body{"text": line.Text, "character_id": optionalID(line.Character), "locked": line.Locked}, nil)
			})
			soundButton(l.SfxBookSpeak(), busy || line.Locked || !canRead, func() { a.soundJob(target+"/generate", nil) })
			if line.Sound != "" {
				soundButton(l.SfxPreview(), busy, func() { a.previewLibraryID(line.Sound) })
				soundButton(l.SfxBookTakes(), busy, func() {
					a.runSound(l.SfxBookTakes(), func(ctx context.Context, c soundbox.Client) (func(), error) {
						var takes []bookTake
						if err := c.Do(ctx, "GET", target+"/takes", nil, &takes); err != nil {
							return nil, err
						}
						return func() { b.takes = takes; b.takeLine = line.ID }, nil
					})
				})
				soundButton(l.SfxToBin(), busy, func() { a.acceptLibrarySound(line.Sound) })
			}
		})
		chars := []rune(line.Text)
		if len(chars) > 1 && !line.Locked {
			b.split = clampF(b.split, 1, float64(len(chars)-1))
			soundRow(func() {
				soundNumber(l.SfxBookAt(), &b.split, 1, float64(len(chars)-1), 1)
				soundButton(l.StudioSplit(), busy, func() {
					at := len(utf16.Encode(chars[:int(b.split)]))
					a.soundChange("POST", target+"/split", soundbox.Body{"at": at}, nil)
				})
			})
		}
		if index+1 < len(b.lines) {
			soundButton(l.SfxBookMerge(), busy || line.Locked || b.lines[index+1].Locked, func() { a.soundChange("POST", target+"/merge-next", soundbox.Body{}, nil) })
		}
		if b.takeLine == line.ID {
			for i, take := range b.takes {
				soundRow(func() {
					ui.Text(fmt.Sprintf("%s %d", l.SfxBookTakes(), i+1))
					soundButton(l.SfxPreview(), busy, func() { a.previewLibraryID(take.Sound) })
					soundButton(l.SfxUse(), busy || line.Locked || take.Selected, func() { a.soundChange("POST", target+"/takes/"+url.PathEscape(take.ID)+"/select", nil, nil) })
				})
			}
		}
	}
	if b.chapter != "" {
		a.bookBeds(d, path)
	}
	stepHeading(4, l.SfxBookCast())
	roles := []option{{"", l.SfxNew()}}
	for _, v := range b.Characters {
		roles = append(roles, option{v.ID, v.Name})
	}
	idSelect(&b.role, roles).Label(l.SfxBookCast()).OnChange(viewAction(func() {
		b.character, b.roleVoice = "", ""
		for _, v := range b.Characters {
			if v.ID == b.role {
				b.character, b.roleVoice = v.Name, v.VoiceID
			}
		}
	}))
	soundText(l.SfxBookCast(), &b.character, "", false)
	soundChoice(l.SfxVoice(), &b.roleVoice, p.voiceOptions("", false))
	soundButton(l.SfxBookSave(), busy || strings.TrimSpace(b.character) == "", func() {
		method, endpoint := "POST", path+"/characters"
		if b.role != "" {
			method, endpoint = "PATCH", endpoint+"/"+url.PathEscape(b.role)
		}
		a.soundChange(method, endpoint, soundbox.Body{"name": b.character, "voice_id": optionalID(b.roleVoice)}, nil)
	})
	rules := []option{{"", l.SfxNew()}}
	for _, v := range b.rules {
		rules = append(rules, option{v.ID, v.Term + " → " + v.Replacement})
	}
	idSelect(&b.rule, rules).Label(l.SfxBookRule()).OnChange(viewAction(func() {
		b.term, b.alias = "", ""
		for _, v := range b.rules {
			if b.rule == v.ID {
				b.term, b.alias = v.Term, v.Replacement
			}
		}
	}))
	soundRow(func() {
		soundText(l.SfxBookWord(), &b.term, "", false)
		soundText(l.SfxBookAlias(), &b.alias, "", false)
	})
	soundButton(l.SfxBookRule(), busy || b.term == "" || b.alias == "", func() {
		method, endpoint := "POST", path+"/pronunciations"
		if b.rule != "" {
			method, endpoint = "PATCH", endpoint+"/"+url.PathEscape(b.rule)
		}
		a.soundChange(method, endpoint, soundbox.Body{"term": b.term, "replacement": b.alias}, nil)
	})
	stepHeading(5, l.SfxRender())
	soundRow(func() {
		disabled := busy || !canRead
		soundButton(l.SfxBookChapter(), disabled || b.chapter == "", func() {
			a.soundChange("POST", path+"/render", soundbox.Body{"scope": soundbox.Body{"kind": "chapter", "chapter_id": b.chapter}}, nil)
		})
		soundButton(l.SfxBookRead(), disabled, func() {
			a.soundChange("POST", path+"/render", soundbox.Body{"scope": soundbox.Body{"kind": "book"}}, nil)
		})
	})
	for _, run := range b.runs {
		soundRow(func() {
			ui.Text(run.Status)
			if run.Status == "running" || run.Status == "paused" || run.Status == "queued" {
				action, label := "pause", l.SfxPause()
				if run.Status == "paused" {
					action, label = "resume", l.SfxContinue()
				}
				endpoint := path + "/renders/" + url.PathEscape(run.ID) + "/"
				soundButton(label, busy, func() { a.soundChange("POST", endpoint+action, nil, nil) })
				soundButton(l.SfxStop(), busy, func() { a.soundChange("POST", endpoint+"cancel", nil, nil) })
			}
		})
	}
	stepHeading(6, l.SfxBookExport())
	if b.format == "" {
		b.format = "wav"
		b.master = "none"
	}
	soundRow(func() {
		idSelect(&b.format, soundOptions("wav,mp3,flac,m4b", "WAV,MP3,FLAC,M4B")).Label(l.SfxBookExport())
		idSelect(&b.master, []option{{"none", l.SfxBlank()}, {"acx", "ACX"}, {"podcast", "Podcast"}}).Label(l.SfxMasterMode())
		inlineSwitch(&b.files, l.SfxBookFiles())
	})
	soundButton(l.SfxBookExport(), busy || len(b.Chapters) == 0, func() {
		layout := "single"
		if b.files && b.format != "m4b" {
			layout = "files"
		}
		a.soundChange("POST", path+"/exports", soundbox.Body{"format": b.format, "mastering": b.master, "layout": layout}, nil)
	})
	for _, out := range b.exports {
		elidedText(strings.TrimSpace(out.Status + " " + out.Error + " " + out.Path))
		if out.Status == "done" && out.Path != "" {
			soundButton(l.ProjectSaveAs(), busy, func() {
				a.saveSoundDocument(path+"/exports/"+url.PathEscape(out.ID)+"/download", filepath.Base(out.Path))
			})
			if !strings.EqualFold(filepath.Ext(out.Path), ".zip") {
				soundButton(l.SfxToBin(), busy, func() { a.copyBookExport(out.Path) })
			}
		}
	}
}
func (a *NativeApp) acceptLibrarySound(id string) {
	d := a.soundDraft()
	a.runSound(l.SfxToBin(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		var j soundbox.Job
		j.Result.SoundID = id
		return a.collectSounds(ctx, c, d, j, nil)
	})
}

func (a *NativeApp) previewLibraryID(id string) {
	a.useSoundAsset("preview", soundbox.Sound{ID: id}, false)
}

func (a *NativeApp) saveSoundDocument(endpoint, name string) {
	a.runSound(l.ProjectSaveAs(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		path, err := a.saveDialog(mygo.SaveDialogOptions{Parent: a.win, Title: l.ProjectSaveAs(), DefaultPath: name})
		if err != nil || path == "" {
			return nil, err
		}
		if err = c.SaveDocument(ctx, endpoint, path); err != nil {
			return nil, err
		}
		return func() { a.lastOutput = path; a.sound.message = path }, nil
	})
}

func (a *NativeApp) copyBookExport(path string) {
	d := a.soundDraft()
	a.runSound(l.SfxToBin(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		s, err := importSound(ctx, c, a.ffmpeg, a.dataRoot, path)
		if err != nil {
			return nil, err
		}
		var job soundbox.Job
		job.Result.SoundID = s.ID
		return a.collectSounds(ctx, c, d, job, nil)
	})
}

func (a *NativeApp) insertBookStory(id string) {
	a.runSound(l.SfxInsertStudio(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		st, err := c.Studio(ctx, id)
		if err != nil {
			return nil, err
		}
		return func() { a.insertStory(st) }, nil
	})
}

func (a *NativeApp) bookBeds(d *soundDraft, path string) {
	p, b := &a.sound, &a.sound.book
	busy := p.busy()
	chapter := path + "/chapters/" + url.PathEscape(b.chapter)
	studioHeading(l.SfxBookBeds(), "music")
	bed := &b.bed
	opts := []option{{"", l.SfxNew()}}
	for _, v := range b.beds {
		opts = append(opts, option{v.ID, v.Label})
	}
	reset := func() {
		*bed = bookBed{Kind: "music", Mode: "full", Gain: -18, FadeIn: 3, FadeOut: 5, Loop: true}
		b.duck, b.depth = true, 12
	}
	if bed.Kind == "" {
		reset()
	}
	idSelect(&bed.ID, opts).Label(l.SfxBookBeds()).OnChange(viewAction(func() {
		for _, v := range b.beds {
			if bed.ID == v.ID {
				*bed = v
				b.duck = v.Duck != nil
				if b.duck {
					b.depth = v.Duck.Depth
				}
				return
			}
		}
		reset()
	}))
	if bed.ID == "" {
		idSelect(&bed.Kind, soundOptions("music,ambience,sfx", l.SfxBedKinds())).Label(l.SfxBookBeds()).OnChange(viewAction(func() {
			switch bed.Kind {
			case "music":
				reset()
			case "ambience":
				bed.Gain, bed.FadeIn, bed.FadeOut, bed.Loop, b.duck, b.depth = -24, 4, 4, true, true, 6
			case "sfx":
				bed.Gain, bed.FadeIn, bed.FadeOut, bed.Loop, b.duck, bed.Mode = -6, 0, 0, false, false, "full"
			}
		}))
	}
	if bed.Kind != "sfx" {
		idSelect(&bed.Mode, soundOptions("full,intro,outro,intro_outro,scene", l.SfxBedModes())).Label(l.SfxAt())
	}
	soundRow(func() {
		soundNumber(l.SfxGain(), &bed.Gain, -40, 24, .5)
		soundNumber(l.SfxBedIn(), &bed.FadeIn, 0, 60, .1)
		soundNumber(l.SfxBedOut(), &bed.FadeOut, 0, 60, .1)
	})
	soundRow(func() { inlineSwitch(&bed.Loop, l.SfxLoop()); inlineSwitch(&b.duck, l.SfxBedDucking()) })
	if b.duck {
		soundNumber(l.SfxBedDepth(), &b.depth, 0, 40, .5)
	}
	apply := l.SfxBedAdd()
	if bed.ID != "" {
		apply = l.SfxBookSave()
	}
	anchor := bed.Mode == "scene" || bed.Kind == "sfx"
	soundRow(func() {
		soundButton(apply, busy || bed.ID == "" && d.Selected == "" || anchor && d.Paragraph == "", func() {
			body := soundbox.Body{"mode": bed.Mode, "gain_db": bed.Gain, "fade_in_s": bed.FadeIn, "fade_out_s": bed.FadeOut, "loop": bed.Loop, "duck": false}
			if anchor {
				body["anchor_segment_id"] = d.Paragraph
			}
			if b.duck {
				body["duck"] = soundbox.Body{"depth_db": b.depth}
			}
			if bed.ID == "" {
				body["kind"], body["sound_id"] = bed.Kind, d.Selected
				a.soundChange("POST", chapter+"/beds", body, nil)
			} else {
				a.soundChange("PATCH", path+"/beds/"+url.PathEscape(bed.ID), body, nil)
			}
		})
		soundButton(l.SfxBedFit(), busy || len(b.beds) == 0, func() { a.soundChange("POST", chapter+"/beds/layout", nil, nil) })
	})
}

func (a *NativeApp) bookOrder(path string, ids []string, id string) {
	if len(ids) < 2 {
		return
	}
	for i, key := range ids {
		if key != id {
			continue
		}
		soundRow(func() {
			for _, step := range []int{-1, 1} {
				label, icon := l.SfxPrevious(), "arrow-up"
				if step > 0 {
					label, icon = l.SfxNext(), "arrow-down"
				}
				j := i + step
				toolIcon(label, icon).Disabled(a.sound.busy() || j < 0 || j >= len(ids)).OnClick(viewAction(func() {
					ids[i], ids[j] = ids[j], ids[i]
					a.soundChange("POST", path, soundbox.Body{"ids": ids}, nil)
				}))
			}
		})
		return
	}
}

// Keep the current manuscript accessible before a book-wide replacement.
func (a *NativeApp) bookTextChange(book, target string, body soundbox.Body) {
	a.runSound(l.SfxUpdate(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		if err := c.Do(ctx, "POST", book+"/snapshots", soundbox.Body{}, nil); err != nil {
			return nil, err
		}
		if err := c.Do(ctx, "POST", target, body, nil); err != nil {
			return nil, err
		}
		return a.refreshSounds, nil
	})
}
