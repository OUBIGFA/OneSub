package models

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	Demucs       = "htdemucs_ft"
	StemSmall    = "stem-fission-v1-Small"
	StemLarge    = "stem-fission-v1-Large"
	StemDereverb = "stem-fission-dereverb-v1-Large"
)

//go:embed catalog_stem.json
var stemJSON []byte

//go:embed stem_runtime.json
var stemRuntimeJSON []byte

// Large has independent heads. Accompaniment needs only the mixture and vocals.
func StemWeights(id string, four bool) (Model, error) {
	switch id {
	case StemSmall, StemLarge, StemDereverb:
	default:
		return Model{}, fmt.Errorf("invalid Stem Fission model %q", id)
	}
	m, err := ByID(id)
	if id == StemLarge && !four {
		m.Files = slices.DeleteFunc(m.Files, func(f File) bool { return strings.Contains(f.Name, "-drums-") || strings.Contains(f.Name, "-bass-") })
	}
	return m, err
}

// Only the selected device's wheels are installed. The embedded Python
// distribution's ._pth isolates imports from system and user packages.
func StemRuntime(ctx context.Context, client *http.Client, root, device string, progress func(Progress)) (string, error) {
	var catalog map[string][]File
	if err := json.Unmarshal(stemRuntimeJSON, &catalog); err != nil {
		return "", err
	}
	backend := map[string]string{"cpu": "cpu", "cuda": "cu128"}[device]
	if backend == "" {
		return "", fmt.Errorf("invalid Stem Fission device %q", device)
	}
	files := append(catalog["common"], catalog[backend]...)
	base := filepath.Join(root, "runtimes", "stem-fission")
	digest := sha256.Sum256(stemRuntimeJSON)
	target := filepath.Join(base, fmt.Sprintf("%s-%x", backend, digest[:6]))
	exe := filepath.Join(target, "python.exe")
	if info, err := os.Stat(exe); err == nil && info.Mode().IsRegular() {
		return exe, nil
	}
	cache := filepath.Join(base, "packages")
	if err := Download(ctx, client, Model{ID: "stem-fission-runtime", Files: files}, cache, progress); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(base, "install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	for i, f := range files {
		if progress != nil {
			progress(Progress{Stage: "install", Done: int64(i), Total: int64(len(files)), File: f.Name})
		}
		if err := unpackStem(ctx, filepath.Join(cache, f.Name), stage); err != nil {
			return "", fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = os.Rename(stage, target); err != nil {
		if _, other := os.Stat(exe); other != nil {
			return "", err
		}
	}
	return exe, nil
}

// The archives are pinned by length and SHA-256 before extraction. Flatten
// only the single GitHub revision directory. Keep both upstream licenses.
func unpackStem(ctx context.Context, archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, entry := range z.File {
		if err = ctx.Err(); err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		name := entry.Name
		if filepath.Base(archive) == "stem.zip" {
			_, name, _ = strings.Cut(name, "/")
			if !strings.HasPrefix(name, "stem_fission/") && name != "LICENSE" && name != "LICENSE_PupuM2D" {
				continue
			}
		}
		local, err := filepath.Localize(name)
		if err != nil || !entry.Mode().IsRegular() {
			return fmt.Errorf("invalid Stem Fission package entry %q", name)
		}
		dst := filepath.Join(dir, local)
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		if err = copyStemMember(ctx, entry, dst); err != nil {
			return err
		}
	}
	return nil
}

func copyStemMember(ctx context.Context, entry *zip.File, dst string) error {
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	for ctx.Err() == nil {
		_, err = io.CopyN(f, src, 4<<20)
		if err != nil {
			break
		}
	}
	closeErr := f.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != io.EOF {
		return err
	}
	return closeErr
}
