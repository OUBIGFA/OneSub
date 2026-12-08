package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/egoist/mygo/ui"
)

// A codec name alone must never suggest buying an extension: an installed
// decoder, audio-only file, cover image or failed capability query is not missing.
func TestPlayerCodecDetection(t *testing.T) {
	for _, tc := range []struct{ codec, name, product string }{
		{"hevc", "HEVC", "9nmzlz57r3t7"},
		{"av1", "AV1", "9mvzqvxjbq9v"},
		{"vp9", "VP9", "9n4d0msmp0pt"},
	} {
		info := media.Info{Streams: []media.Stream{{CodecType: "video", CodecName: tc.codec}}}
		for _, installed := range []bool{false, true} {
			calls := 0
			missing, err := missingPlaybackCodec(info, "windows", func(codec string) (bool, error) {
				calls++
				if codec != tc.codec {
					t.Fatalf("queried %q for %q", codec, tc.codec)
				}
				return installed, nil
			})
			if err != nil || calls != 1 {
				t.Fatal(calls, err)
			}
			if installed {
				if missing != nil {
					t.Fatal("installed decoder offered an extension", missing)
				}
			} else if missing == nil || missing.name != tc.name || missing.url != "https://apps.microsoft.com/detail/"+tc.product {
				t.Fatal("wrong official extension", missing)
			}
		}
		failure := errors.New("capability query failed")
		if missing, err := missingPlaybackCodec(info, "windows", func(string) (bool, error) { return false, failure }); missing != nil || !errors.Is(err, failure) {
			t.Fatal("unknown capability reported as missing", missing, err)
		}
	}
	cover := media.Stream{CodecType: "video", CodecName: "hevc"}
	cover.Disposition.AttachedPic = 1
	for _, tc := range []struct {
		platform string
		streams  []media.Stream
	}{
		{"windows", []media.Stream{{CodecType: "audio", CodecName: "av1"}, cover}},
		{"windows", []media.Stream{{CodecType: "video", CodecName: "h264"}, {CodecType: "video", CodecName: "hevc"}}},
		{"linux", []media.Stream{{CodecType: "video", CodecName: "hevc"}}},
	} {
		missing, err := missingPlaybackCodec(media.Info{Streams: tc.streams}, tc.platform, func(string) (bool, error) {
			t.Fatal("queried an unrelated decoder")
			return false, nil
		})
		if missing != nil || err != nil {
			t.Fatal(missing, err)
		}
	}
}

// Use the real player overlay and URL action; no Store app or browser opens.
// A retry clears only playback state, leaving edited subtitles and settings intact.
func TestPlayerCodecRecovery(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, codec := range []string{"hevc", "av1", "vp9"} {
				for _, width := range []int{360, 720} {
					a := storeApp(t, subtitle.Cue{ID: "edited", Text: "Keep this edit", EndMs: 1200})
					a.mediaPath = "video.mp4"
					a.unsaved[0] = true
					a.settings.Volume = 37
					a.playerCodec, _ = missingPlaybackCodec(media.Info{Streams: []media.Stream{{CodecType: "video", CodecName: codec}}}, "windows", func(string) (bool, error) { return false, nil })
					a.playerError = "missing decoder"
					tt := settled(func(c *ui.Context) {
						applyStudioTheme(c)
						a.playerView(c)
					}, width, 500)
					for _, dark := range []bool{false, true} {
						tt.SetDark(dark)
						tt.SetPreferences(ui.Preferences{TextScale: 1.25})
						tt.Frame()
						insideRedesign(t, tt, locales.A11yPlayerSurface(), locales.PlayerCodecMissing(a.playerCodec.name), locales.PlayerCodecDownload(a.playerCodec.name), locales.PlayerCodecRetry())
						if a.playbackAvailable() {
							t.Fatal("missing decoder enabled playback")
						}
						if codec == "hevc" {
							if err := tt.Click(locales.PlayerCodecHevcFree()); err != nil {
								t.Fatal(err)
							}
							opened := tt.OpenedURLs()
							if len(opened) == 0 || opened[len(opened)-1] != "https://apps.microsoft.com/detail/9n4wgh0z6vhq" {
								t.Fatal("wrong free HEVC target", opened)
							}
						} else if tt.HasText(locales.PlayerCodecHevcFree()) {
							t.Fatal("HEVC link shown for another codec")
						}
						if err := tt.Click(locales.PlayerCodecDownload(a.playerCodec.name)); err != nil {
							t.Fatal(err)
						}
						opened := tt.OpenedURLs()
						if len(opened) == 0 || opened[len(opened)-1] != a.playerCodec.url {
							t.Fatal("wrong download target", opened)
						}
						captureRedesign(t, tt, fmt.Sprintf("codec-%s-%s-%d-%t", language, codec, width, dark))
					}
					a.showError("save", "keep unrelated error")
					if err := tt.Click(locales.PlayerCodecRetry()); err != nil {
						t.Fatal(err)
					}
					if a.playerCodec != nil || a.playerError != "" || !a.unsaved[0] || a.snapshot.Document.Cues[0].Text != "Keep this edit" || a.settings.Volume != 37 || a.errorText != "keep unrelated error" {
						t.Fatal("retry changed user work or retained missing-codec state")
					}
					tt.Frame()
					if tt.HasText(locales.PlayerCodecRetry()) {
						t.Fatal("stale download panel survived retry")
					}
				}
			}
		})
	}
}

// The actual split workbench gives the monitor less height than a standalone
// player; all recovery actions must remain reachable at the minimum window.
func TestPlayerCodecWorkbench(t *testing.T) {
	for _, language := range []string{"zh-Hans", "en"} {
		inLocale(t, language, func() {
			for _, width := range []int{900, 1360} {
				a := nativeForTest(t)
				a.mediaPath, a.playerError = "video.mp4", "missing decoder"
				a.playerCodec = &playbackCodec{name: "HEVC", url: "https://apps.microsoft.com/detail/9nmzlz57r3t7"}
				tt := settled(a.view, width, 640)
				insideRedesign(t, tt, locales.A11yPlayerSurface(), locales.PlayerCodecMissing("HEVC"), locales.PlayerCodecHevcFree(), locales.PlayerCodecDownload("HEVC"), locales.PlayerCodecRetry())
				captureRedesign(t, tt, fmt.Sprintf("codec-workbench-%s-%d", language, width))
			}
		})
	}
}
