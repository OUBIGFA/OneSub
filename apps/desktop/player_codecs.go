package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Only official Store product pages are used. HEVC's OEM listing is free
// for eligible devices/accounts; the ordinary listing may require payment.
type playbackCodec struct {
	name string
	url  string
}

const hevcOEMURL = "https://apps.microsoft.com/detail/9n4wgh0z6vhq"

// Check the first real video stream, as native playback does. A probe or
// capability-query failure must never be interpreted as a missing extension.
func missingPlaybackCodec(info media.Info, platform string, available func(string) (bool, error)) (*playbackCodec, error) {
	if platform != "windows" {
		return nil, nil
	}
	for _, stream := range info.Streams {
		if stream.CodecType != "video" || stream.Disposition.AttachedPic != 0 {
			continue
		}
		var extension playbackCodec
		switch stream.CodecName {
		case "hevc":
			extension = playbackCodec{"HEVC", "https://apps.microsoft.com/detail/9nmzlz57r3t7"}
		case "av1":
			extension = playbackCodec{"AV1", "https://apps.microsoft.com/detail/9mvzqvxjbq9v"}
		case "vp9":
			extension = playbackCodec{"VP9", "https://apps.microsoft.com/detail/9n4d0msmp0pt"}
		default:
			return nil, nil
		}
		present, err := available(stream.CodecName)
		if err != nil || present {
			return nil, err
		}
		return &extension, nil
	}
	return nil, nil
}

func (a *NativeApp) playerCodecView() {
	c := ui.Current()
	extension := a.playerCodec
	// The monitor stays black in either theme. Native text/buttons use an
	// explicit readable foreground here, just like the empty import target.
	ui.Column().Style(s.Width(s.Percent(100)), s.MaxWidth(em(640)), s.MinWidth(0), s.Padding(em(16)), s.Gap(em(12)), s.Align(s.Center)).Children(func() {
		ui.Text(locales.PlayerCodecMissing(extension.name)).Style(s.FontSize(em(bodySize)), s.TextColor(s.Hex("#F0F2F5")), s.Width(s.Percent(100)))
		if extension.name == "HEVC" {
			ui.Text(locales.PlayerCodecHevcNote()).Style(s.FontSize(em(captionSize)), s.TextColor(s.Hex("#949BA8")), s.Width(s.Percent(100)))
		}
		ui.Row().Style(s.Wrap(true), s.Gap(em(8)), s.Justify(s.Center)).Children(func() {
			if extension.name == "HEVC" {
				iconButton(locales.PlayerCodecHevcFree(), "download").OnClick(viewAction(func() { c.OpenURL(hevcOEMURL) }))
			}
			iconButton(locales.PlayerCodecDownload(extension.name), "download").OnClick(viewAction(func() { c.OpenURL(extension.url) }))
		})
		iconButton(locales.PlayerCodecRetry(), "rotate-cw").Disabled(a.busy).OnClick(viewAction(a.loadVideo))
	})
}
