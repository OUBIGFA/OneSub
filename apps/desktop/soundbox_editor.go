package main

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/soundbox"
	l "github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *NativeApp) soundEditView(d *soundDraft) {
	p := &a.sound
	s := a.selectedSound()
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
	})
	soundRow(func() {
		soundNumber(l.SfxStart(), &p.start, 0, s.Duration, .01)
		soundNumber(l.SfxEnd(), &p.end, 0, s.Duration, .01)
	})
	soundRow(func() {
		soundButton(l.SfxLoopSet(), busy || p.end-p.start < .05, func() {
			a.setSoundLoop(d, &soundbox.LoopPoints{Start: p.start, End: p.end})
		})
		soundButton(l.SfxLoopClear(), busy || s.Loop == nil, func() { a.setSoundLoop(d, nil) })
		soundButton(l.SfxLoopCopy(), busy || p.end-p.start < .05, func() {
			take := s
			take.Loop = &soundbox.LoopPoints{Start: p.start, End: p.end}
			a.processSound(take, "loop", "", "")
		})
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
		if p.op == "declip" || p.op == "declick" || p.op == "repair" {
			a.processSound(s, p.op, "", "")
			return
		}
		body := soundbox.Body{"op": p.op}
		if key != "" {
			body[key] = p.value
		}
		if p.op == "trim" {
			body["start_s"], body["end_s"] = p.start, p.end
		}
		a.soundDerive(path+"/edit", body)
	}))
	stepHeading(4, l.SfxMasterMode())
	if p.character == "" {
		p.character, p.loudness = "balanced", "medium"
	}
	soundChoice(l.SfxTone(), &p.character, soundOptions("warm,balanced,bright", l.SfxTones()))
	soundChoice(l.SfxLevel(), &p.loudness, soundOptions("low,medium,high", l.SfxLevels()))
	soundButton(l.SfxMaster(), busy, func() { a.processSound(s, "master", p.character, p.loudness) })
}

func (a *NativeApp) soundVoiceView(d *soundDraft) {
	p := &a.sound
	stepHeading(2, l.SfxVoice())
	soundChoice(l.SfxVoice(), &d.Voice, p.voiceOptions("", false))
	a.soundVoiceDetails(d)
	stepHeading(3, l.StudioVoiceClone())
	if d.Selected == "" {
		muted(l.SfxChoose())
	}
	soundText(l.SfxVoiceName(), &d.VoiceName, "", false)
	soundText(l.SfxReference(), &d.Reference, "", true)
	inlineSwitch(&p.tidy, l.SfxTidy())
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
	books := a.voiceTools() && d.VoiceMode == "books"
	dialogue := a.voiceTools() && d.VoiceMode == "dialogue"
	list, id, label, path := p.stories, &d.Story, l.SfxStory(), "stories"
	if books {
		list, id, label, path = p.books, &d.Book, l.SfxBook(), "audiobooks"
	}
	found := false
	title := ""
	for _, entry := range list {
		if !books && (entry.Builder == "script") != dialogue {
			continue
		}
		options = append(options, option{entry.ID, entry.Title})
		if entry.ID == *id {
			found = true
			title = entry.Title
		}
	}
	stepHeading(2, label)
	if books {
		a.bookImportView(d)
	}
	soundText(l.SfxName(), &d.Title, "", false)
	if dialogue {
		d.Builder = "script"
	} else if !books {
		d.Builder = "music"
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
		} else {
			d.Chapter = ""
			d.Paragraph = ""
		}
		a.refreshSounds()
	}))
	if !found {
		return
	}
	path += "/" + url.PathEscape(*id)
	if books {
		a.bookEditView(d, path)
		studioHeading(l.SfxAddChapter(), "plus")
		soundText(l.SfxChapter(), &d.ChapterTitle, "", false)
		soundText(l.SfxParagraphs(), &d.ChapterText, "", true)
		primaryPillButton(l.SfxAddChapter(), "plus").Disabled(p.busy() || strings.TrimSpace(d.ChapterTitle) == "").OnClick(viewAction(func() {
			title, text := d.ChapterTitle, d.ChapterText
			body := soundbox.Body{"title": strings.TrimSpace(title), "paragraphs": soundLines(text)}
			a.soundChange("POST", path+"/chapters", body, func(ch soundbox.Entry) {
				d.Chapter = ch.ID
				d.Paragraph = ""
				if d.ChapterTitle == title && d.ChapterText == text {
					d.ChapterTitle, d.ChapterText = "", ""
				}
			})
		}))
		return
	}
	soundRow(func() {
		soundButton(l.SfxRenameStory(), p.busy() || strings.TrimSpace(d.Title) == "", func() {
			a.soundChange("PATCH", path, soundbox.Body{"title": strings.TrimSpace(d.Title)}, nil)
		})
		soundButton(l.SfxDeleteStory(), p.busy(), func() {
			a.confirmSoundRemoval(path, l.SfxDeleteStory(), title, func() { d.Story = ""; p.clipID = "" })
		})
	})
	soundButton(l.SfxInsertStudio(), p.busy() || p.studio.ID != d.Story || len(p.studio.Segments) == 0, func() { a.insertStory(p.studio) })
	stepHeading(3, l.SfxStudio())
	soundButton(l.SfxUsePlayhead(), false, func() { d.Offset = a.production.playhead.Seconds() })
	soundRow(func() {
		soundNumber(l.SfxTrack(), &d.Track, -16, 16, 1, func() { d.readTrack(p.studio) })
		soundNumber(l.SfxAt(), &d.Offset, 0, 86400, .1)
	})
	soundButton(l.SfxPlace(), p.busy() || d.Selected == "", func() {
		a.soundChange("POST", path+"/segments", soundbox.Body{"sound_id": d.Selected, "start_s": d.Offset, "track_index": int(d.Track)}, nil)
	})
	if dialogue {
		if p.pause <= 0 {
			p.pause = .5
		}
		soundRow(func() {
			soundNumber(l.SfxPauseLength(), &p.pause, .01, 600, .05)
			soundButton(l.SfxPauseAdd(), p.busy(), func() {
				a.soundChange("POST", path+"/segments", soundbox.Body{"kind": "pause", "duration_s": p.pause, "track_index": int(d.Track), "start_s": d.Offset}, nil)
			})
		})
		soundRow(func() {
			for _, format := range []string{"srt", "vtt"} {
				soundButton(l.MenuExportSubtitles()+" · "+strings.ToUpper(format), p.busy() || p.studio.ID != d.Story, func() { a.saveDialogue(p.studio.Segments, format) })
			}
		})
		soundChoice(l.SfxVoice(), &d.Voice, p.voiceOptions("", false))
		soundText(l.SfxScript(), &d.Script, "", true)
		soundChoice(l.SfxModel(), &d.Speech.Model, p.modelOptions("tts"))
		soundButton(l.SfxLine(), p.busy() || strings.TrimSpace(d.Script) == "", func() {
			b := soundbox.Body{"text": d.Script, "start_s": d.Offset, "track_index": int(d.Track)}
			if d.Voice != "" {
				b["voice_id"] = d.Voice
			}
			a.soundChange("POST", path+"/segments", b, nil)
		})
	}
	if p.clipID != "" && p.studio.ID == d.Story {
		for _, seg := range p.studio.Segments {
			if seg.ID == p.clipID {
				elidedText(seg.Text + " " + seg.Sound.Name)
				target := path + "/segments/" + url.PathEscape(seg.ID)
				edit := &p.segment
				if dialogue && seg.Kind != "pause" {
					soundText(l.SfxSpeaker(), &edit.Speaker, "", false)
					soundText(l.SfxLanguage(), &edit.Language, "", false)
				}
				if seg.Duration > 0 {
					soundRow(func() {
						soundNumber(l.SfxDuration(), &edit.Duration, .01, 600, .01)
						if seg.Sound.ID != "" {
							soundNumber(l.SfxTrimStart(), &edit.Trim, 0, seg.Trim+seg.Duration, .01)
							soundNumber(l.SfxGain(), &edit.Gain, -40, 24, .5)
						}
					})
				}
				if seg.Sound.ID != "" {
					soundRow(func() {
						soundNumber(l.SfxFadeIn(), &edit.FadeIn, 0, 60, .01)
						soundNumber(l.SfxFadeOut(), &edit.FadeOut, 0, 60, .01)
						inlineSwitch(&edit.Muted, l.SfxMute())
					})
					soundRow(func() {
						soundNumber(l.SfxCutAt(), &p.cutAt, 0, seg.Duration, .01)
						soundButton(l.SfxSplitClip(), p.busy() || p.cutAt <= 0 || p.cutAt >= seg.Duration, func() {
							a.soundChange("POST", target+"/split", soundbox.Body{"at_s": p.cutAt}, nil)
						})
					})
				}
				soundButton(l.SfxChangeLine(), p.busy(), func() {
					body := soundbox.Body{"track_index": int(d.Track), "start_s": d.Offset}
					if seg.Duration > 0 {
						body["duration_s"] = edit.Duration
					}
					if seg.Sound.ID != "" {
						body["trim_start_s"], body["gain_db"], body["muted"] = edit.Trim, edit.Gain, edit.Muted
						body["fade_in_s"], body["fade_out_s"] = edit.FadeIn, edit.FadeOut
					}
					if dialogue && seg.Text != "" {
						body["text"] = d.Script
						body["voice_id"] = optionalID(d.Voice)
						body["speaker"], body["language"] = optionalID(edit.Speaker), optionalID(edit.Language)
					}
					a.soundChange("PATCH", target, body, func(soundbox.Entry) { p.clipID = "" })
				})
				soundButton(l.StudioRemove(), p.busy(), func() {
					a.confirmSoundRemoval(target, l.SfxRemoveClip(), seg.Text+" "+seg.Sound.Name, func() { p.clipID = "" })
				})
			}
		}
	}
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
			if clip.Kind == "pause" {
				name = l.SfxPauseLength()
			}
			if name == "" {
				name = clip.Text
			}
			soundRow(func() {
				ui.Text(fmt.Sprintf("%.2f – %.2f s", clip.Start, clip.Start+clip.Duration)).Style(style.FontFeatures("tnum"))
				elidedText(name).Style(style.Grow(1), style.Basis(0), style.MinWidth(0))
				toolIcon(l.SfxEdit(), "sliders-horizontal").Disabled(p.busy()).OnClick(viewAction(func() {
					p.clipID = clip.ID
					p.segment = clip
					p.cutAt = clip.Duration / 2
					d.Script = clip.Text
					d.Voice = clip.Voice
					d.Offset = clip.Start
				}))
				if dialogue && clip.Text != "" {
					toolIcon(l.SfxSpeakLine(), "play").Disabled(p.busy() || !localMirliVoice(p.model(d.Speech.Model))).OnClick(viewAction(func() {
						a.soundJob(path+"/segments/"+url.PathEscape(clip.ID)+"/generate", soundbox.Body{"model": d.Speech.Model})
					}))
				}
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

func (a *NativeApp) confirmSoundRemoval(path, label, detail string, apply func()) {
	a.runSound(label, func(ctx context.Context, c soundbox.Client) (func(), error) {
		reply, err := mygo.Dialog.Message(mygo.MessageOptions{Parent: a.win, Type: mygo.MessageWarning, Title: label, Message: label, Detail: detail, Buttons: []string{l.StudioRemove(), l.ActionCancel()}, CancelButton: 1})
		if err != nil || reply.Button != 0 {
			return nil, err
		}
		if err = c.Do(ctx, "DELETE", path, nil, nil); err != nil {
			return nil, err
		}
		return func() {
			if apply != nil {
				apply()
			}
			a.refreshSounds()
		}, nil
	})
}

// Start the loop at the middle of the source, crossing its two ends inside
// the file. The wrap then joins two adjacent samples of the original sound.
func renderLoop(ctx context.Context, ff, source, target string, points soundbox.LoopPoints, crossfade bool) error {
	length := points.End - points.Start
	if points.Start < 0 || length < .05 {
		return fmt.Errorf("%s: %g – %g", l.SfxLoopSet(), points.Start, points.End)
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".loop-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "loop.wav")
	filter := fmt.Sprintf("atrim=start=%f:end=%f,asetpts=PTS-STARTPTS", points.Start, points.End)
	if crossfade {
		filter += fmt.Sprintf(",asplit=2[a][b];[a]atrim=start=%f,asetpts=PTS-STARTPTS[tail];[b]atrim=end=%f[head];[tail][head]acrossfade=d=%f", length/2, length/2, math.Min(.05, length/4))
	}
	if err := jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-i", source, "-filter_complex", filter, "-c:a", "pcm_s16le", tmp), nil); err != nil {
		return err
	}
	return os.Link(tmp, target)
}

func processLibraryAudio(ctx context.Context, c soundbox.Client, ff, root string, s soundbox.Sound, op, tone, level string) (soundbox.Sound, error) {
	filters := map[string]string{"declick": "adeclick", "declip": "adeclip", "repair": "adeclip,adeclick"}[op]
	if op == "master" {
		eq := map[string]string{"warm": "bass=g=2:f=180,treble=g=-1:f=6000,", "bright": "bass=g=-1:f=180,treble=g=2:f=6000,"}[tone]
		target := map[string]int{"low": -18, "medium": -14, "high": -10}[level]
		filters = eq + fmt.Sprintf("loudnorm=I=%d:TP=-1.5:LRA=11", target)
	}
	dir, err := os.MkdirTemp(root, "sound-edit-")
	if err != nil {
		return soundbox.Sound{}, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.wav"), filepath.Join(dir, "out.wav")
	if err = c.Export(ctx, s.ID, in); err != nil {
		return soundbox.Sound{}, err
	}
	if op == "loop" {
		points := soundbox.LoopPoints{End: s.Duration}
		if s.Loop != nil {
			points = *s.Loop
		}
		err = renderLoop(ctx, ff, in, out, points, true)
	} else {
		err = jobs.Run(ctx, jobs.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-i", in, "-af", filters, "-ar", "48000", "-c:a", "pcm_s16le", out), nil)
	}
	if err != nil {
		return soundbox.Sound{}, err
	}
	return c.UploadRendered(ctx, out, s.Name+" · "+op)
}
func (a *NativeApp) processSound(s soundbox.Sound, op, tone, level string) {
	d := a.soundDraft()
	a.runSound(l.SfxApply(), func(ctx context.Context, c soundbox.Client) (func(), error) {
		out, err := processLibraryAudio(ctx, c, a.ffmpeg, a.dataRoot, s, op, tone, level)
		if err != nil {
			return nil, err
		}
		var j soundbox.Job
		j.Result.SoundID = out.ID
		return a.collectSounds(ctx, c, d, j, nil)
	})
}
