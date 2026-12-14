package models

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
)

// ExtractMembers copies the wanted members of a zip or tar.gz archive, keyed
// by member name, to dir. Archive names never select destinations. Only
// checksum-pinned regular files are copied, with a bounded size and a hash
// check before the final rename.
func ExtractMembers(ctx context.Context, path string, wanted map[string]File, dir string) error {
	wanted = maps.Clone(wanted)
	if filepath.Ext(path) == ".zip" {
		archive, err := zip.OpenReader(path)
		if err != nil {
			return err
		}
		defer archive.Close()
		for _, entry := range archive.File {
			if err := ctx.Err(); err != nil {
				return err
			}
			spec, found := wanted[entry.Name]
			if !found {
				continue
			}
			if !entry.Mode().IsRegular() || entry.UncompressedSize64 != uint64(spec.Size) {
				return fmt.Errorf("invalid runtime member: %s", entry.Name)
			}
			in, err := entry.Open()
			if err != nil {
				return err
			}
			err = WriteVerified(ctx, in, spec, dir)
			in.Close()
			if err != nil {
				return err
			}
			delete(wanted, entry.Name)
		}
	} else {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		gz, err := gzip.NewReader(file)
		if err != nil {
			return err
		}
		defer gz.Close()
		archive := tar.NewReader(gz)
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			entry, err := archive.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			spec, found := wanted[entry.Name]
			if !found {
				continue
			}
			if !entry.FileInfo().Mode().IsRegular() || entry.Size != spec.Size {
				return fmt.Errorf("invalid runtime member: %s", entry.Name)
			}
			if err = WriteVerified(ctx, archive, spec, dir); err != nil {
				return err
			}
			delete(wanted, entry.Name)
		}
	}
	if len(wanted) != 0 {
		return errors.New("missing runtime archive members")
	}
	return nil
}

type contextReader struct {
	context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

// WriteVerified writes in to dir as spec, renaming it only after its size
// and SHA-256 match.
func WriteVerified(ctx context.Context, in io.Reader, spec File, dir string) error {
	final := filepath.Join(dir, spec.Name)
	if err := os.MkdirAll(filepath.Dir(final), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(final+".partial", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(contextReader{ctx, in}, spec.Size+1))
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	partial := spec
	partial.Name += ".partial"
	if err = Verify(ctx, Model{Files: []File{partial}}, dir); err != nil {
		return err
	}
	return os.Rename(final+".partial", final)
}
