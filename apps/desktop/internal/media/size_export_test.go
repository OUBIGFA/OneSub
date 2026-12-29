package media

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
)

func TestSizeExportParsesExactDecimalLimit(t *testing.T) {
	for _, tc := range []struct {
		value, unit string
		want        int64
	}{{"20", "MB", 20000000}, {"0.5", "MB", 500000}, {"1.25", "GB", 1250000000}, {"1.001", "KB", 1001}} {
		got, err := ParseSizeLimit(tc.value, tc.unit)
		if err != nil || got != tc.want {
			t.Fatalf("%s %s: %d %v", tc.value, tc.unit, got, err)
		}
	}
	for _, value := range []string{"", "-1", "0", "NaN", "Inf", "1e20", "1.0001", "999999999999999999999999"} {
		if _, err := ParseSizeLimit(value, "KB"); err == nil {
			t.Fatalf("accepted invalid size %q", value)
		}
	}
}

func TestSizeExportRealMediaAndFailurePublication(t *testing.T) {
	ffmpeg, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ffmpeg == "" || probe == "" {
		t.Fatal("run through build/test.ps1 -CoreOnly")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	root := t.TempDir()
	source, subs := filepath.Join(root, "source.mkv"), filepath.Join(root, "sub.srt")
	if err := os.WriteFile(subs, []byte("1\n00:00:00,100 --> 00:00:02,000\nKeep this subtitle\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=12:duration=3", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-i", subs, "-map", "0:v", "-map", "1:a", "-map", "1:a", "-map", "2:s"}, H264EncodeArgs(ctx, ffmpeg, 12, true)...)
	args = append(args, "-c:a", "aac", "-c:s", "srt", source)
	if output, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, output)
	}
	for _, tc := range []struct {
		name, codec, audio, subs, ext string
		limit                         int64
		quality                       string
		fail                          bool
	}{
		{"h264-copy", "h264", "copy", "copy", ".mkv", 350000, "compact", false},
		{"h265-aac", "h265", "aac", "copy", ".mkv", 350000, "compact", false},
		{"h264-strip", "h264", "none", "none", ".mp4", 350000, "compact", false},
		{"impossible-budget", "h264", "copy", "copy", ".mkv", 1000, "compact", true},
		{"quality-floor", "h264", "none", "none", ".mkv", 40000, "near-lossless", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := filepath.Join(root, tc.name+tc.ext)
			opts := ComposeOptions{Source: source, Destination: dest, Mode: "size", Size: &SizeExportOptions{TargetBytes: tc.limit, Codec: tc.codec, Audio: tc.audio, Subtitles: tc.subs, Quality: tc.quality}}
			report, err := Compose(ctx, ffmpeg, probe, root, opts, styles.Document{}, func(p ComposeProgress) {
				if p.Stage == "" || p.Fraction < -1 || p.Fraction > 1 {
					t.Error(p)
				}
			})
			if tc.fail {
				if err == nil {
					t.Fatal("invalid budget or quality was published", report)
				}
				if _, err := os.Stat(dest); !os.IsNotExist(err) {
					t.Fatal("failed export left final file", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if report.Width != 320 || report.Height != 180 {
				t.Fatalf("export lost picture area: %dx%d", report.Width, report.Height)
			}
			st, err := os.Stat(dest)
			if err != nil || st.Size() > tc.limit || report.SizeExport.OutputBytes != st.Size() || report.SizeExport.MeasuredXPSNR < report.SizeExport.TargetXPSNR {
				t.Fatal(st, report, err)
			}
			wantAudio, wantSubs := 2, 1
			if tc.audio == "none" {
				wantAudio = 0
			}
			if tc.subs == "none" {
				wantSubs = 0
			}
			if report.Streams["audio"] != wantAudio || report.Streams["subtitle"] != wantSubs {
				t.Fatal("track policy mismatch", report.Streams)
			}
			t.Logf("bytes=%d cap=%d attempts=%d XPSNR=%.2f floor=%.2f", st.Size(), tc.limit, report.SizeExport.Attempts, report.SizeExport.MeasuredXPSNR, report.SizeExport.TargetXPSNR)
			if _, err := Compose(ctx, ffmpeg, probe, root, opts, styles.Document{}, func(ComposeProgress) {}); err == nil {
				t.Fatal("overwrote existing output")
			}
		})
	}
	for _, name := range []string{"cancelled"} {
		cancelCtx, stop := context.WithCancel(ctx)
		dest := filepath.Join(root, name+".mkv")
		opts := ComposeOptions{Source: source, Destination: dest, Mode: "size", Size: &SizeExportOptions{TargetBytes: 350000, Codec: "h264", Audio: "copy", Subtitles: "copy", Quality: "compact"}}
		_, err := Compose(cancelCtx, ffmpeg, probe, root, opts, styles.Document{}, func(p ComposeProgress) {
			if p.Stage == StageSizePass1 || p.Stage == StageSizePass2 {
				stop()
			}
		})
		stop()
		if err == nil {
			t.Fatal("cancel succeeded")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("cancel published output")
		}
	}
	leftovers, err := filepath.Glob(filepath.Join(root, ".onesub-*"))
	if err != nil || len(leftovers) > 0 {
		t.Fatal("partial file leak", leftovers, err)
	}
}

func sizeTestInfo() Info {
	var info Info
	info.Format.Duration = "60"
	info.Streams = []Stream{{Index: 0, CodecType: "video", CodecName: "h264", Width: 1920, Height: 1080}, {Index: 1, CodecType: "audio", CodecName: "aac", Channels: 2}, {Index: 2, CodecType: "audio", CodecName: "aac", Channels: 1}, {Index: 3, CodecType: "subtitle", CodecName: "ass"}}
	return info
}

func TestSizeExportKeepsTracksUnlessExplicitlyRemoved(t *testing.T) {
	opts := ComposeOptions{Source: "input.mkv", Destination: "out.mkv", Mode: "size", Size: &SizeExportOptions{TargetBytes: 20000000, Codec: "h264", Audio: "copy", Subtitles: "copy", Quality: "compact"}}
	kept, err := sizeExportInfo(opts, sizeTestInfo())
	if err != nil || len(kept.Streams) != 4 {
		t.Fatal(kept, err)
	}
	opts.Size.Audio, opts.Size.Subtitles = "none", "none"
	removed, err := sizeExportInfo(opts, sizeTestInfo())
	if err != nil || len(removed.Streams) != 1 {
		t.Fatal(removed, err)
	}
	opts.Size.Subtitles = "copy"
	opts.Destination = "out.mp4"
	if _, err := sizeExportInfo(opts, sizeTestInfo()); err == nil {
		t.Fatal("MP4 silently converts ASS subtitles")
	}
}

func TestSizeExportBudgetAndStrictRetry(t *testing.T) {
	bitrate, err := sizeVideoBitrate(500000, 8000, 100000)
	if err != nil || bitrate <= 0 || int64(bitrate)*1000+100000 >= 500000 {
		t.Fatal(bitrate, err)
	}
	if _, err := sizeVideoBitrate(50000, 60000, 48000); err == nil {
		t.Fatal("accepted impossible fixed-stream budget")
	}
	if next := tighterSizeBitrate(397, 502470, 500000, 100000); next <= 0 || next >= 397 {
		t.Fatal("did not correct even a 0.494 percent overshoot", next)
	}
	if next := tighterSizeBitrate(40, 502470, 500000, 100000); next != 0 {
		t.Fatal("must fail at bitrate floor", next)
	}
}

func TestSizeExportArgsPreserveTimingAndSelectCodec(t *testing.T) {
	for _, codec := range []string{"h264", "h265"} {
		opts := ComposeOptions{Source: "input.mkv", Destination: "out.mkv", Mode: "size", Size: &SizeExportOptions{TargetBytes: 20000000, Codec: codec, Audio: "copy", Subtitles: "copy", Quality: "compact"}}
		enc := VideoEncoder{Name: "libopenh264", Codec: "h264", Kind: "openh264"}
		if codec == "h265" {
			enc = VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
		}
		args, err := sizeEncodeArgs(opts, sizeTestInfo(), "partial.mkv", "passlog", 1, 2000, enc, 1920, 1080)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(args, " ")
		for _, want := range []string{"-map 0:1", "-map 0:2", "-map 0:3", "-c copy", "-b:v:0 2000k", "-fps_mode:v:0 passthrough"} {
			if !strings.Contains(joined, want) {
				t.Errorf("missing %s: %s", want, joined)
			}
		}
		if strings.Contains(joined, "-crf") || strings.Contains(joined, "fps=") || strings.Contains(joined, "-ac ") {
			t.Fatal("implicit quality or timing/audio change", joined)
		}
	}
}

func TestSizeExportRejectsHDRAndKeepsPortraitScaleBounded(t *testing.T) {
	opts := ComposeOptions{Source: "portrait.mkv", Destination: "out.mkv", Mode: "size", Size: &SizeExportOptions{TargetBytes: 20000000, Codec: "h264", Audio: "copy", Subtitles: "copy", Quality: "compact", MaxHeight: 720}}
	info := sizeTestInfo()
	info.Streams[0].ColorTransfer = "smpte2084"
	if _, err := sizeExportInfo(opts, info); err == nil {
		t.Fatal("silently tone-mapped HDR")
	}
	info.Streams[0].ColorTransfer = ""
	info.Streams[0].Width, info.Streams[0].Height = 1080, 1920
	args, err := sizeEncodeArgs(opts, info, "out.mkv", "pass", 1, 2000, VideoEncoder{Name: "libopenh264", Codec: "h264", Kind: "openh264"}, 720, 1280)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(args, " "), "force_original_aspect_ratio=decrease") {
		t.Fatal("portrait scale must preserve aspect and never upscale", args)
	}
}

func TestSizeExportPreservesChaptersAttachmentsAndOffsets(t *testing.T) {
	ffmpeg, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ffmpeg == "" || probe == "" {
		t.Fatal("run through build/test.ps1 -CoreOnly")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root := t.TempDir()
	source := chapterMediaFixture(t, ffmpeg, root)
	dest := filepath.Join(root, "chapters.mp4")
	opts := ComposeOptions{Source: source, Destination: dest, Mode: "size", Size: &SizeExportOptions{TargetBytes: 600000, Codec: "h264", Audio: "copy", Subtitles: "copy", Quality: "compact"}}
	if _, err := Compose(ctx, ffmpeg, probe, root, opts, styles.Document{}, func(ComposeProgress) {}); err != nil {
		t.Fatal(err)
	}
	assertChapterOutput(t, probe, dest, false)
	attachment := filepath.Join(root, "note.txt")
	if err := os.WriteFile(attachment, []byte("test attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	source = filepath.Join(root, "offset-portrait.mkv")
	args := append([]string{"-v", "error", "-f", "lavfi", "-i", "color=red:size=640x960:rate=12:duration=3", "-itsoffset", "0.4", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-map", "0:v", "-map", "1:a"}, H264EncodeArgs(ctx, ffmpeg, 20, true)...)
	args = append(args, "-c:a", "aac", "-output_ts_offset", "2", "-avoid_negative_ts", "disabled", "-attach", attachment, "-metadata:s:t", "mimetype=text/plain", source)
	if output, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, output)
	}
	before, err := Probe(ctx, probe, source)
	if err != nil {
		t.Fatal(err)
	}
	opts.Source, opts.Destination, opts.Size.MaxHeight = source, filepath.Join(root, "portrait.mkv"), 480
	report, err := Compose(ctx, ffmpeg, probe, root, opts, styles.Document{}, func(ComposeProgress) {})
	if err != nil {
		t.Fatal(err)
	}
	after, err := Probe(ctx, probe, opts.Destination)
	if err != nil {
		t.Fatal(err)
	}
	// The 480p portrait box is 480x852, keeping this 2:3 input at 480x720.
	if after.Streams[0].Width != 480 || after.Streams[0].Height != 720 || report.Streams["attachment"] != 1 {
		t.Fatal("scale or attachment lost", after, report)
	}
	origin, _ := strconv.ParseFloat(before.Format.StartTime, 64)
	for i := 0; i < 2; i++ {
		start, _ := strconv.ParseFloat(before.Streams[i].StartTime, 64)
		end, _ := strconv.ParseFloat(after.Streams[i].StartTime, 64)
		if math.Abs(end-(start-origin)) > .034 {
			t.Fatal("stream shifted", i, start, origin, end)
		}
	}
	// Removing a delayed, longer audio track must validate the retained video
	// duration, not the original container's audio tail.
	opts.Destination, opts.Size.Audio = filepath.Join(root, "portrait-no-audio.mkv"), "none"
	if _, err := Compose(ctx, ffmpeg, probe, root, opts, styles.Document{}, func(ComposeProgress) {}); err != nil {
		t.Fatal("removed audio tail invalidated video export", err)
	}
}

func TestSizeExportSoftwareHEVCKeepsVisibleFrame(t *testing.T) {
	ffmpeg, probe := os.Getenv("ONESUB_FFMPEG"), os.Getenv("ONESUB_FFPROBE")
	if ffmpeg == "" || probe == "" {
		t.Fatal("run through build/test.ps1 -CoreOnly")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		size, ext string
		w, h      int
	}{
		{"320x180", ".mkv", 320, 180}, {"854x478", ".mp4", 854, 478},
	} {
		root := t.TempDir()
		src := filepath.Join(root, "input.mkv")
		cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+tc.size+":rate=12:duration=1", "-c:v", "ffv1", src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		info, err := Probe(ctx, probe, src)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(root, "out"+tc.ext)
		opts := ComposeOptions{Source: src, Destination: dest, Mode: "size", Size: &SizeExportOptions{Codec: "h265", Audio: "none", Subtitles: "none"}}
		enc := VideoEncoder{Name: "libkvazaar", Codec: "hevc", Kind: "kvazaar"}
		w, h, err := sizeFrameDimensions(ctx, ffmpeg, src, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		args, err := sizeEncodeArgs(opts, info, dest, "", 1, 1200, enc, w, h)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		out, err := Probe(ctx, probe, dest)
		if err != nil {
			t.Fatal(err)
		}
		if v := out.Streams[0]; v.CodecName != "hevc" || v.Width != tc.w || v.Height != tc.h {
			t.Fatalf("expected %s, got %+v", tc.size, v)
		}
	}
}
