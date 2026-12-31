package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) soundEditView(d *soundDraft) {
	p := &a.sound
	s := p.selected
	if s.ID == "" {
		muted(l.SfxChoose())
		return
	}
	path := "sounds/" + url.PathEscape(s.ID)
	busy := p.busy()
	stepHeading(2, l.SfxInfo())
	if s.Prompt != "" {
		ui.Text(s.Prompt)
	}
	soundText(l.SfxName(), &p.name, "", false)
	soundText(l.SfxTags(), &p.tags, "", false)
	soundRow(func() {
		soundButton(l.SfxSave(), busy || strings.TrimSpace(p.name) == "", func() {
			a.soundChange("PATCH", path, soundbox.Body{"name": p.name, "tags": soundTags(p.tags)}, nil)
		})
		soundButton(l.SfxReuse(), s.Prompt == "", func() {
			m := p.model(s.Model)
			if m.Category != "music" && m.Category != "sfx" {
				p.failure = l.SfxReuseWarn()
				return
			}
			d.Mode = m.Category
			f := d.form()
			*f = soundForm{Prompt: s.Prompt, Name: s.Name, Model: s.Model, Duration: s.Duration, Variations: 1, Negative: s.Negative, Lyrics: s.Lyrics, Tags: strings.Join(s.Tags, ", "), Loop: s.Loop != nil}
			if s.Steps != nil {
				f.Steps = strconv.Itoa(*s.Steps)
			}
			if s.Seed != nil {
				f.Seed = strconv.Itoa(*s.Seed)
			}
			if s.CFG != nil {
				f.CFG = fmt.Sprint(*s.CFG)
			}
		})
		soundButton(l.SfxOpen(), false, func() { soundOpen("/sounds/" + url.PathEscape(s.ID)) })
	})
	soundRow(func() {
		soundNumber(l.SfxStart(), &p.start, 0, s.Duration, .01)
		soundNumber(l.SfxEnd(), &p.end, 0, s.Duration, .01)
	})
	soundRow(func() {
		soundButton(l.SfxLoopSet(), busy || p.end-p.start < .05, func() {
			a.soundChange("PATCH", path, soundbox.Body{"loop_points": soundbox.Body{"start_s": p.start, "end_s": p.end}}, nil)
		})
		soundButton(l.SfxLoopClear(), busy || s.Loop == nil, func() { a.soundChange("PATCH", path, soundbox.Body{"loop_points": nil}, nil) })
	})
	stepHeading(3, l.SfxOp())
	if p.op == "" {
		p.op = "trim"
	}
	idSelect(&p.op, soundOptions("trim,normalize,reverse,gain,highpass,lowpass,pitch,stretch,declip,declick,repair", l.SfxOps())).Label(l.SfxOp()).OnChange(viewAction(func() {
		p.value = map[string]float64{"normalize": -14, "highpass": 100, "lowpass": 10000, "stretch": 1}[p.op]
	}))
	key := ""
	switch p.op {
	case "normalize":
		key = "target_lufs"
		soundNumber("LUFS", &p.value, -40, 0, 1)
	case "gain":
		key = "gain_db"
		soundNumber(l.SfxGain(), &p.value, -40, 24, .5)
	case "highpass", "lowpass":
		key = "cutoff_hz"
		soundNumber(l.SfxCutoff(), &p.value, 1, 20000, 1)
	case "pitch":
		key = "semitones"
		soundNumber(l.SfxPitch(), &p.value, -24, 24, .5)
	case "stretch":
		key = "rate"
		soundNumber(l.SfxRate(), &p.value, .26, 4, .01)
	}
	primaryPillButton(l.SfxApply(), "scissors").Disabled(busy || p.op == "trim" && p.start >= p.end).OnClick(viewAction(func() {
		body := soundbox.Body{"op": p.op}
		if key != "" {
			body[key] = p.value
		}
		if p.op == "trim" {
			body["start_s"], body["end_s"] = p.start, p.end
		}
		a.soundChange("POST", path+"/edit", body, func(e soundbox.Entry) { d.Selected = e.ID; p.offset = 0 })
	}))
	stepHeading(4, l.SfxMasterMode())
	if p.character == "" {
		p.character, p.loudness = "balanced", "medium"
	}
	soundChoice(l.SfxTone(), &p.character, soundOptions("warm,balanced,bright", l.SfxTones()))
	soundChoice(l.SfxLevel(), &p.loudness, soundOptions("low,medium,high", l.SfxLevels()))
	soundButton(l.SfxMaster(), busy, func() { a.soundJob(path+"/master", soundbox.Body{"character": p.character, "loudness": p.loudness}) })
}

func (a *NativeApp) soundVoiceView(d *soundDraft) {
	p := &a.sound
	stepHeading(2, l.SfxVoices())
	soundChoice(l.SfxVoice(), &d.Voice, p.voiceOptions("", false))
	soundButton(l.SfxOpen(), false, func() { soundOpen("/voice/lab") })
	stepHeading(3, l.StudioVoiceClone())
	if d.Selected == "" {
		muted(l.SfxChoose())
	}
	soundText(l.SfxVoiceName(), &d.VoiceName, "", false)
	soundText(l.SfxReference(), &d.Reference, "", true)
	soundRow(func() {
		disabled := p.busy() || d.Selected == ""
		soundButton(l.StudioVoiceClone(), disabled || strings.TrimSpace(d.VoiceName) == "", func() { a.soundClone(false) })
		clone := false
		for _, v := range p.voices {
			if v.ID == d.Voice && v.Kind == "clone" {
				clone = true
			}
		}
		soundButton(l.SfxSample(), disabled || !clone, func() { a.soundClone(true) })
	})
}
func (a *NativeApp) soundStudioView(d *soundDraft) {
	p := &a.sound
	options := []option{}
	books := d.Mode == "books"
	list, id, label, path := p.stories, &d.Story, l.SfxStory(), "stories"
	if books {
		list, id, label, path = p.books, &d.Book, l.SfxBook(), "audiobooks"
	}
	builder, found := "", false
	for _, entry := range list {
		options = append(options, option{entry.ID, entry.Title})
		if entry.ID == *id {
			builder = entry.Builder
			found = true
		}
	}
	stepHeading(2, label)
	soundText(l.SfxName(), &d.Title, "", false)
	if !books {
		idSelect(&d.Builder, []option{{"script", l.SfxScriptBuilder()}, {"music", l.SfxClipBuilder()}}).Label(l.SfxStudio())
	}
	soundButton(l.SfxNew(), p.busy(), func() {
		b := soundbox.Body{}
		if d.Title != "" {
			b["title"] = d.Title
		}
		if !books {
			b["builder"] = d.Builder
		}
		a.soundChange("POST", path, b, func(e soundbox.Entry) { *id = e.ID; d.Title = "" })
	})
	if len(options) == 0 {
		return
	}
	idSelect(id, options, label).Label(label).Disabled(p.busy()).OnChange(viewAction(func() {
		if !books {
			d.readTrack(p.studio)
			a.soundConnect(false)
		}
	}))
	if !found {
		return
	}
	path += "/" + url.PathEscape(*id)
	if books {
		soundButton(l.SfxOpenBook(), false, func() { soundOpen("/" + path) })
		stepHeading(3, l.SfxAddChapter())
		soundText(l.SfxChapter(), &d.ChapterTitle, "", false)
		soundText(l.SfxParagraphs(), &d.ChapterText, "", true)
		primaryPillButton(l.SfxAddChapter(), "plus").Disabled(p.busy() || strings.TrimSpace(d.ChapterTitle) == "").OnClick(viewAction(func() {
			title, text := d.ChapterTitle, d.ChapterText
			body := soundbox.Body{"title": strings.TrimSpace(title), "paragraphs": soundLines(text)}
			a.soundChange("POST", path+"/chapters", body, func(soundbox.Entry) {
				if d.ChapterTitle == title && d.ChapterText == text {
					d.ChapterTitle, d.ChapterText = "", ""
				}
			})
		}))
		return
	}
	soundButton(l.SfxMixStudio(), false, func() { soundOpen("/studio/" + builder + "/" + url.PathEscape(d.Story)) })
	stepHeading(3, l.SfxStudio())
	soundRow(func() {
		soundNumber(l.SfxTrack(), &d.Track, -16, 16, 1, func() { d.readTrack(p.studio) })
		soundNumber(l.SfxAt(), &d.Offset, 0, 86400, .1)
	})
	soundButton(l.SfxPlace(), p.busy() || d.Selected == "", func() {
		a.soundChange("POST", path+"/segments", soundbox.Body{"sound_id": d.Selected, "start_s": d.Offset, "track_index": int(d.Track)}, nil)
	})
	soundChoice(l.SfxVoice(), &d.Voice, p.voiceOptions("", false))
	soundText(l.SfxScript(), &d.Script, "", true)
	soundButton(l.SfxLine(), p.busy() || strings.TrimSpace(d.Script) == "", func() {
		b := soundbox.Body{"text": d.Script, "start_s": d.Offset, "track_index": int(d.Track)}
		if d.Voice != "" {
			b["voice_id"] = d.Voice
		}
		a.soundChange("POST", path+"/segments", b, nil)
	})
	soundNumber(l.SfxGain(), &d.Gain, -40, 24, .5)
	soundRow(func() { inlineSwitch(&d.Muted, l.SfxMute()); inlineSwitch(&d.Solo, l.SfxSolo()) })
	soundButton(l.SfxSaveMix(), p.busy() || p.studio.ID != d.Story, func() {
		a.soundChange("PATCH", path+"/tracks/"+strconv.Itoa(int(d.Track)), soundbox.Body{"gain_db": d.Gain, "muted": d.Muted, "soloed": d.Solo}, nil)
	})
	primaryPillButton(l.SfxMix(), "music").Style(style.Width(style.Fill)).Disabled(p.busy()).OnClick(viewAction(func() { a.soundJob(path+"/export", nil) }))
	if p.studio.ID == d.Story {
		shown := false
		for _, clip := range p.studio.Segments {
			if clip.Track != int(d.Track) {
				continue
			}
			if !shown {
				studioHeading(l.SfxClips(), "audio-lines")
				shown = true
			}
			name := clip.Sound.Name
			if name == "" {
				name = clip.Text
			}
			soundRow(func() {
				ui.Text(fmt.Sprintf("%.2f – %.2f s", clip.Start, clip.Start+clip.Duration)).Style(style.FontFeatures("tnum"))
				elidedText(name).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
				if clip.Sound.ID != "" {
					toolIcon(l.SfxUse(), "music").Disabled(p.busy()).OnClick(viewAction(func() {
						a.production.closeMonitor()
						a.soundResult(d, clip.Sound.ID)()
					}))
				}
			})
		}
	}
}
