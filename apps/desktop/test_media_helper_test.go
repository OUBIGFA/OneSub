package main

import (
	"context"
	"os/exec"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
)

func testH264Args(ctx context.Context, ffmpeg string, w, h int) []string {
	return media.H264EncodeArgsForSize(ctx, ffmpeg, w, h, 20, true, "")
}

func testFFmpegH264(ctx context.Context, ffmpeg string, w, h int, before, after []string) *exec.Cmd {
	args := make([]string, 0, len(before)+len(after)+10)
	args = append(args, before...)
	args = append(args, testH264Args(ctx, ffmpeg, w, h)...)
	args = append(args, after...)
	return jobs.CommandContext(ctx, ffmpeg, args...)
}
