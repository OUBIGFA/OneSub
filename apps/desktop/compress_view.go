package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/videoencoding"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Media tools share the native destination controls and verified export job.
// Each operation retains its own encoding choices when the user switches modes.
func (a *NativeApp) compressView() {
	fixedDialog(&a.compressOpen, locales.ActionCompress(), 620, 0, func() {
		audio := a.settings.MediaProcessMode == "audio"
		mode := 0
		if audio {
			mode = 1
		} else if a.settings.MediaProcessMode == "stems" {
			mode = 2
		}
		encoders := composeEncoders()
		qualities := composeQualities(a.settings.CompressionEncoder)
		note := locales.CompressAv1Note()
		if a.settings.CompressionEncoder == videoencoding.EncoderGPU {
			note = locales.CompressGpuNote()
		} else if a.settings.CompressionEncoder == videoencoding.EncoderCPUH264 {
			note = locales.CompressH264Note()
		}
		if a.settings.MediaProcessMode == "audio" {
			note = locales.AudioExtractNote()
		} else if mode == 2 {
			note = locales.StemNote()
		}
		dialogSection(locales.MediaOutputGroup(), func() { infoHint(note) }, func() {
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20)), s.GapY(em(12))).Children(func() {
				designField(locales.MediaProcessMode(), func() ui.Element {
					return idSelect(&a.settings.MediaProcessMode, []option{{"compress", locales.MediaCompressVideo()}, {"audio", locales.MediaExtractAudio()}, {"stems", locales.StemTitle()}}).Label(locales.MediaProcessMode()).OnChange(viewAction(a.saveSettings))
				})
				format := locales.CompressFormat()
				if mode == 2 {
					format = locales.StemTracks()
				}
				designField(format, func() ui.Element {
					return stableVariants(mode, func() {
						idSelect(&a.settings.CompressionFormat, []option{{"mp4", "MP4"}, {"mkv", "MKV"}}).Label(locales.CompressFormat()).OnChange(viewAction(a.saveSettings))
					}, func() {
						idSelect(&a.settings.AudioFormat, []option{{"mp3", "MP3"}, {"m4a", "M4A (AAC)"}, {"aac", "AAC"}, {"wav", "WAV"}, {"flac", "FLAC"}, {"ogg", "OGG (Vorbis)"}, {"opus", "Opus"}}).Label(locales.CompressFormat()).OnChange(viewAction(a.saveSettings))
					}, func() {
						idSelect(&a.settings.StemOutput, []option{{"vocals", locales.StemVocals()}, {"pair", locales.StemPair()}, {"four", locales.StemFour()}}).Label(locales.StemTracks()).OnChange(viewAction(a.saveSettings))
					})
				})
			})
			encodingMode := 0
			if mode == 2 {
				encodingMode = 1
			}
			stableVariants(encodingMode, func() {
				encoding := ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(em(20)), s.GapY(em(12))).Children(func() {
					designField(locales.ComposeEncoder(), func() ui.Element {
						return idSelect(&a.settings.CompressionEncoder, encoders).Label(locales.ComposeEncoder()).OnChange(viewAction(a.saveSettings))
					})
					designField(locales.ComposeQuality(), func() ui.Element {
						return idSelect(a.settings.VideoQuality(true), qualities).Label(locales.ComposeQuality()).OnChange(viewAction(a.saveSettings))
					})
				})
				if audio {
					encoding.Style(s.Invisible(true))
				}
			}, a.stemExportFields)
		})
		a.outputDestination()
	}, func() {
		lobeButton(locales.ActionCancel()).OnClick(viewAction(func() { a.compressOpen = false }))
		audio := a.settings.MediaProcessMode == "audio"
		mode := 0
		if audio {
			mode = 1
		} else if a.settings.MediaProcessMode == "stems" {
			mode = 2
		}
		if mode == 0 {
			lobeButton(locales.ComposeSample()).OnClick(viewAction(func() { a.compressOpen = false; a.startVideoExport(true, true) }))
		}
		// Keep the primary slot aligned, but only lay out visible actions:
		// audio extraction must not leave a blank preview-button slot.
		stableVariants(mode, func() {
			lobePrimaryButton(locales.CompressStart()).OnClick(viewAction(func() { a.compressOpen = false; a.startVideoExport(false, true) }))
		}, func() {
			lobePrimaryButton(locales.AudioExtractStart()).OnClick(viewAction(func() { a.compressOpen = false; a.startVideoExport(false, true) }))
		}, func() {
			lobePrimaryButton(locales.StemExport()).Disabled(a.composeSlotBusy() || a.snapshot == nil || a.snapshot.Manifest.MediaPath == "").OnClick(viewAction(a.startStemExport))
		})
	})
}
