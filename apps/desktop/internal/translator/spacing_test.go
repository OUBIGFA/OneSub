package translator

import (
	"context"
	"reflect"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestTranslationAutoSpacingIsLocalOptionalAndIdempotent(t *testing.T) {
	for _, optimize := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "workflow"}[optimize], func(t *testing.T) {
			f, config := serve(t, func(_ seen, _ int) (string, string, int) {
				return `{"1":"使用OneSub处理1080p视频，中文+English=结果","2":"保留 12.5% 增长"}`, "stop", 0
			})
			config.TargetLanguage, config.OptimizeTimeline = "zh-CN", optimize
			config.Punctuation = &subtitle.PunctuationOptions{}
			doc := testDocument(3)
			doc.Format = "vtt" // Exercise the full translation rules without changing timing.
			doc.Cues[0].Text, doc.Cues[0].OriginalText = "Use OneSub for 1080p video", "Use OneSub for 1080p video"
			doc.Cues[1].Text, doc.Cues[1].OriginalText = "Keep the 12.5% increase", "Keep the 12.5% increase"
			doc.Cues[2].Text, doc.Cues[2].TextLocked = "人工AI锁定", true
			before := marshal(doc)
			plain, err := Translate(context.Background(), config, doc)
			if err != nil {
				t.Fatal(err)
			}
			config.AutoSpacing = true
			spaced, err := Translate(context.Background(), config, doc)
			if err != nil {
				t.Fatal(err)
			}
			wantDisabled := "使用OneSub处理1080p视频，中文+English=结果"
			if optimize {
				wantDisabled = "使用 OneSub 处理 1080p 视频，中文+English=结果"
			}
			if len(f.seen()) != 1 || plain.Document.Cues[0].Text != wantDisabled || spaced.Document.Cues[0].Text != "使用 OneSub 处理 1080p 视频，中文 + English = 结果" || spaced.Document.Cues[1].Text != "保留 12.5% 增长" {
				t.Fatal("spacing changed requests or correctly spaced content", len(f.seen()), spaced.Document.Cues)
			}
			if marshal(doc) != before || spaced.Document.Cues[0].StartMs != doc.Cues[0].StartMs || spaced.Document.Cues[0].EndMs != doc.Cues[0].EndMs || !reflect.DeepEqual(spaced.Document.Cues[2], doc.Cues[2]) {
				t.Fatal("spacing changed source, timing or a manually locked subtitle")
			}
			// A fresh request has the same provider payload; local typography is free.
			config.CacheDir = t.TempDir()
			_, err = Translate(context.Background(), config, doc)
			requests := f.seen()
			if err != nil || len(requests) != 2 || !reflect.DeepEqual(requests[0], requests[1]) {
				t.Fatal("spacing option leaked into the provider request", err)
			}
		})
	}
}
