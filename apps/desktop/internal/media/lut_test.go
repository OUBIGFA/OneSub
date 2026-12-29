package media

import (
	"context"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCubeLUTValidAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "identity.cube")
	valid := strings.Join([]string{
		`TITLE "Identity 2x2x2"`,
		"LUT_3D_SIZE 2",
		"DOMAIN_MIN 0.0 0.0 0.0",
		"DOMAIN_MAX 1.0 1.0 1.0",
		"0.0 0.0 0.0",
		"1.0 0.0 0.0",
		"0.0 1.0 0.0",
		"1.0 1.0 0.0",
		"0.0 0.0 1.0",
		"1.0 0.0 1.0",
		"0.0 1.0 1.0",
		"1.0 1.0 1.0",
	}, "\n")
	if err := os.WriteFile(validPath, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := ValidateCubeLUT(validPath)
	if err != nil {
		t.Fatalf("valid LUT rejected: %v", err)
	}
	if info.Size != 2 || info.Entries != 8 || info.Title != "Identity 2x2x2" {
		t.Fatalf("unexpected LUTInfo: %+v", info)
	}
	if flt := CubeLUTFilter(validPath, 1.0); !strings.Contains(flt, "lut3d=file=") {
		t.Fatalf("unexpected CubeLUTFilter: %s", flt)
	}
	if flt := CubeLUTFilterTagged(validPath, 0.4, "v_2"); !strings.Contains(flt, "split[lo_v_2][lg_v_2]") || !strings.Contains(flt, "blend=all_expr='A*0.6000+B*0.4000'") {
		t.Fatalf("partial-intensity CubeLUTFilterTagged did not emit unique blend pads: %s", flt)
	}

	// Swapped R/B 2x2x2 LUT verifies ApplyCubeLUTRGBA interpolation and intensity blending.
	swapPath := filepath.Join(dir, "swap_rb.cube")
	swap := strings.Join([]string{
		"LUT_3D_SIZE 2",
		"0.0 0.0 0.0",
		"0.0 0.0 1.0",
		"0.0 1.0 0.0",
		"0.0 1.0 1.0",
		"1.0 0.0 0.0",
		"1.0 0.0 1.0",
		"1.0 1.0 0.0",
		"1.0 1.0 1.0",
	}, "\n")
	if err := os.WriteFile(swapPath, []byte(swap), 0600); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 200, G: 40, B: 20, A: 255})
	ApplyCubeLUTRGBA(img, swapPath, 0.5)
	got := img.RGBAAt(0, 0)
	// 50% blend between (200,40,20) and (20,40,200) -> (110,40,110).
	if got.R < 108 || got.R > 112 || got.G != 40 || got.B < 108 || got.B > 112 {
		t.Fatalf("ApplyCubeLUTRGBA 50%% blend mismatch: got %+v", got)
	}

	// If FFmpeg is configured in the test environment, verify the partial-intensity
	// tagged filtergraph runs cleanly end-to-end with two distinct clips.
	if ff := os.Getenv("ONESUB_FFMPEG"); ff != "" {
		if _, err := os.Stat(ff); err == nil {
			f1 := CubeLUTFilterTagged(swapPath, 0.5, "v1_0")
			f2 := CubeLUTFilterTagged(swapPath, 0.25, "adj_1")
			graph := "[0:v]" + f1 + ",lutyuv=y='clip(val+13,0,255)',format=yuv420p[s0];[s0]" + f2 + ",format=yuv420p[out]"
			cmd := exec.CommandContext(context.Background(), ff, "-nostdin", "-hide_banner", "-v", "error",
				"-f", "lavfi", "-i", "color=c=red:s=32x32:d=0.1",
				"-filter_complex", graph, "-map", "[out]", "-f", "null", "-")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("FFmpeg rejected blended CubeLUTFilterTagged graph: %v\n%s\ngraph=%s", err, string(out), graph)
			}
		}
	}

	// Corrupt truncated LUT must fail cleanly.
	corruptPath := filepath.Join(dir, "broken.cube")
	if err := os.WriteFile(corruptPath, []byte("LUT_3D_SIZE 2\n0.0 0.0 0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateCubeLUT(corruptPath); err == nil {
		t.Fatal("expected corrupt LUT to fail validation")
	}

	// Non-.cube extension rejected.
	other := filepath.Join(dir, "foo.txt")
	_ = os.WriteFile(other, []byte(valid), 0600)
	if _, err := ValidateCubeLUT(other); err == nil {
		t.Fatal("expected non-.cube file to fail")
	}
}
