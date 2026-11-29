package main

import (
	"errors"
	"strconv"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// This independent form does not change the user's ordinary compression mode.
func (a *NativeApp) sizeExportView(c *ui.Context) {
	fixedDialog(c, &a.sizeExportOpen, locales.SizeExportTitle(), 740, 0, func() {
		s := &a.settings.SizeExport
		ui.Grid(c).Columns(2).GapX(em(c, 20)).GapY(em(c, fieldGap)).Children(func() {
			ui.Field(c, locales.SizeExportLimit(), func() {
				ui.Row(c).Gap(em(c, 8)).Children(func() {
					lobeTextInput(c, &s.Value).Grow(1).MinWidth(0).Label(locales.SizeExportLimit()).OnChange(a.saveSettings)
					idSelect(c, &s.Unit, []option{{"KB", "KB"}, {"MB", "MB"}, {"GB", "GB"}}).MinWidth(em(c, 84)).Label(locales.SizeExportUnit()).OnChange(a.saveSettings)
				})
			})
			ui.Field(c, locales.CompressFormat(), func() {
				idSelect(c, &s.Format, []option{{"mkv", "MKV"}, {"mp4", "MP4"}}).Label(locales.CompressFormat()).OnChange(a.saveSettings)
			})
			ui.Field(c, locales.SizeExportCodec(), func() {
				idSelect(c, &s.Codec, []option{{"h264", "H.264"}, {"h265", "H.265"}}).Label(locales.SizeExportCodec()).OnChange(a.saveSettings)
			})
			ui.Field(c, locales.SizeExportQuality(), func() {
				idSelect(c, &s.Quality, composeQualities("cpu")).Label(locales.SizeExportQuality()).OnChange(a.saveSettings)
			})
			ui.Field(c, locales.SizeExportResolution(), func() {
				idSelect(c, &s.Resolution, []option{{"original", locales.SizeExportOriginal()}, {"1080", "1080p"}, {"720", "720p"}, {"480", "480p"}}).Label(locales.SizeExportResolution()).OnChange(a.saveSettings)
			})
			ui.Field(c, locales.SizeExportAudio(), func() {
				idSelect(c, &s.Audio, []option{{"copy", locales.SizeExportAudioCopy()}, {"aac", locales.SizeExportAudioAAC()}, {"none", locales.SizeExportAudioNone()}}).Label(locales.SizeExportAudio()).OnChange(a.saveSettings)
			})
			ui.Field(c, locales.SizeExportSubtitles(), func() {
				idSelect(c, &s.Subtitles, []option{{"copy", locales.SizeExportSubtitlesCopy()}, {"none", locales.SizeExportSubtitlesNone()}}).Label(locales.SizeExportSubtitles()).OnChange(a.saveSettings)
			})
		})
		note, warning := locales.SizeExportNote(), false
		if _, err := media.ParseSizeLimit(s.Value, s.Unit); err != nil {
			note, warning = err.Error(), true
		}
		stableDialogNote(c, note, warning, locales.SizeExportNote(), locales.ErrSizeValue())
		a.outputDestination(c)
	}, func() {
		lobeButton(c, locales.ActionCancel()).OnClick(func() { a.sizeExportOpen = false })
		_, valueErr := media.ParseSizeLimit(a.settings.SizeExport.Value, a.settings.SizeExport.Unit)
		lobePrimaryButton(c, locales.SizeExportStart()).Disabled(valueErr != nil).OnClick(func() {
			options, err := a.sizeExportOptions()
			if err != nil {
				a.showError(locales.SizeExportTitle(), err.Error())
				return
			}
			a.sizeExportOpen = false
			a.startVideoExport(false, true, options)
		})
	})
}

func (a *NativeApp) sizeExportOptions() (*media.SizeExportOptions, error) {
	s := a.settings.SizeExport
	bytes, err := media.ParseSizeLimit(s.Value, s.Unit)
	if err != nil {
		return nil, err
	}
	resolution := 0
	if s.Resolution != "original" {
		resolution, err = strconv.Atoi(s.Resolution)
		if err != nil || (resolution != 1080 && resolution != 720 && resolution != 480) {
			return nil, errors.New(locales.ErrSizeOptions())
		}
	}
	if s.Format != "mp4" && s.Format != "mkv" {
		return nil, errors.New(locales.ErrSizeOptions())
	}
	return &media.SizeExportOptions{TargetBytes: bytes, Codec: s.Codec, MaxHeight: resolution, Audio: s.Audio, Subtitles: s.Subtitles, Quality: s.Quality}, nil
}
