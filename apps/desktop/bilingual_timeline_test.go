package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

// Bilingual timeline captions draw each language layer in its own style, in
// the monitor and in the export, through one ASS script. The layer marks
// survive the subtitle file the export reads.
func TestBilingualTimelineCaptionsUseBothLayerStyles(t *testing.T) {
	a := storeApp(t, subtitle.Cue{ID: "a", Text: "Hello there", OriginalText: "Hello there", StartMs: 0, EndMs: 1000})
	a.snapshot.Document.Cues[0].Text, a.snapshot.Document.Cues[0].Translated, a.snapshot.Document.Cues[0].TranslationSource = "你好", true, "Hello there"
	a.currentStyle = defaultCaptionStyle()
	a.secondaryStyle = defaultCaptionStyle()
	a.secondaryStyle.FontSize, a.secondaryStyle.PrimaryColor = 9, "#FFD60A"
	a.settings.SubtitleOutput = subtitle.OutputOptions{Mode: "bilingual", Primary: "translation"}
	doc := a.captionLayerDocument()
	if len(doc.Cues) != 1 || doc.Cues[0].Text != captionPrimaryMark+"你好\n"+captionSecondaryMark+"Hello there" {
		t.Fatalf("layered caption %q", doc.Cues[0].Text)
	}
	if clean := a.captionDocument().Cues[0].Text; strings.ContainsAny(clean, captionPrimaryMark+captionSecondaryMark) {
		t.Fatal("the plain caption text carries layer marks", clean)
	}
	ass := timelineASS(nil, doc.Cues, a.currentStyle, a.captionSecondaryStyle(), 1920, 1080)
	if !strings.Contains(ass, "Style: Caption2,Microsoft YaHei,9,&H000AD6FF") || !strings.Contains(ass, `{\rCaption}你好\N{\rCaption2}Hello there`) {
		t.Fatal("the second layer has no style of its own", ass)
	}
	if one := timelineASS(nil, doc.Cues, a.currentStyle, nil, 1920, 1080); strings.Contains(one, "Caption2") || strings.ContainsAny(one, captionPrimaryMark+captionSecondaryMark) {
		t.Fatal("a single style script kept layer marks", one)
	}
	worker := subtitle.Client{Executable: os.Getenv("ONESUB_SUBTITLE_WORKER"), Scratch: t.TempDir()}
	path := filepath.Join(t.TempDir(), "captions.srt")
	if err := projectLines(path, doc.Cues, []flowSpan{{End: 1 << 62}}); err != nil {
		t.Fatal(err)
	}
	read, err := worker.Read(context.Background(), path)
	if err != nil || len(read.Cues) != 1 || read.Cues[0].Text != doc.Cues[0].Text {
		t.Fatal("the layer marks did not survive the export file", err, read.Cues)
	}
}
