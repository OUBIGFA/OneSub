package media

import (
	"os"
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
