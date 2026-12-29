package styles

import (
	"context"
	"strings"
	"testing"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
)

func TestStyleClientInProcessCatalogBuildAndResolve(t *testing.T) {
	client := Client{Scratch: t.TempDir()}
	cat, err := client.Catalog(context.Background())
	if err != nil {
		t.Fatalf("Catalog failed: %v", err)
	}
	if len(cat.Presets) == 0 || cat.DefaultStyle.FontName == "" {
		t.Fatalf("Catalog missing presets or default font: %+v", cat)
	}
	doc, err := client.Build(context.Background(), []subtitle.Cue{{ID: "c1", StartMs: 1000, EndMs: 3000, Text: "字幕测试"}}, cat.DefaultStyle, 16.0/9.0)
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if !strings.Contains(doc.ASS, "PlayResX: 384") || len(doc.Fonts) == 0 {
		t.Fatalf("Build returned invalid ASS or empty fonts: %d", len(doc.Fonts))
	}
	resolved, err := client.Resolve(context.Background(), doc.ASS, doc.Style)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if resolved.ASS != doc.ASS {
		t.Fatalf("Resolve mutated already-resolved ASS")
	}
	if _, err := client.Resolve(context.Background(), "   ", cat.DefaultStyle); err == nil {
		t.Fatalf("expected error on empty ASS")
	}
}
