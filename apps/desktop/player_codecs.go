package main

import (
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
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

func (a *NativeApp) playerCodecView(c *ui.Context) {
	extension := a.playerCodec
	// The monitor stays black in either theme. Native text/buttons use an
	// explicit readable foreground here, just like the empty import target.
	ui.Column(c).WidthPercent(100).MaxWidth(em(c, 640)).MinWidth(0).Padding(em(c, 16)).Gap(em(c, 12)).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.PlayerCodecMissing(extension.name)).FontSize(em(c, bodySize)).TextColor(ui.Hex("#F2F2F2")).WidthPercent(100)
		if extension.name == "HEVC" {
			ui.Text(c, locales.PlayerCodecHevcNote()).FontSize(em(c, captionSize)).TextColor(ui.Hex("#C5C6CC")).WidthPercent(100)
		}
		ui.Row(c).Wrap().Gap(em(c, 8)).Justify(ui.Center).Children(func() {
			if extension.name == "HEVC" {
				iconButton(c, locales.PlayerCodecHevcFree(), "download").OnClick(func() { c.OpenURL(hevcOEMURL) })
			}
			iconButton(c, locales.PlayerCodecDownload(extension.name), "download").OnClick(func() { c.OpenURL(extension.url) })
		})
		iconButton(c, locales.PlayerCodecRetry(), "rotate-cw").Disabled(a.busy).OnClick(a.loadVideo)
	})
}
