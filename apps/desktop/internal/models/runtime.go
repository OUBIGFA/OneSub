package models

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

type readOnlyLink struct {
	src  string
	dst  string
	mode os.FileMode
}

// RuntimeRoot exposes selected directories under OneAsr's documented catalog
// layout, without copying multi-GB weights or changing users' model folders.
// The original CLI/core remains the loader. Links are removed before the owned
// empty layout, so cleanup never recursively visits external model directories.
func RuntimeRoot(ctx context.Context, scratch string, paths map[string]string) (string, func() error, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	root, err := os.MkdirTemp(scratch, "oneasr-models-")
	if err != nil {
		return "", nil, err
	}
	dirLinks := []string{}
	readOnlyLinks := []readOnlyLink{}
	cleanup := func() error {
		for _, link := range dirLinks {
			if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if err := removeReadOnlyLinks(readOnlyLinks); err != nil {
			return err
		}
		return os.RemoveAll(root)
	}
	if err = os.Mkdir(filepath.Join(root, "models"), 0700); err != nil {
		cleanup()
		return "", nil, err
	}
	for id, path := range paths {
		if err = ctx.Err(); err != nil {
			cleanup()
			return "", nil, err
		}
		if _, err = ByID(id); err != nil {
			cleanup()
			return "", nil, err
		}
		target, err := filepath.Abs(path)
		if err != nil {
			cleanup()
			return "", nil, err
		}
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			cleanup()
			return "", nil, errors.New(locales.ErrModelFolder(id))
		}
		link := filepath.Join(root, "models", id)
		isDirLink, roItems, err := mountModelDirectory(target, link, info, id)
		if err != nil {
			cleanup()
			return "", nil, err
		}
		if isDirLink {
			dirLinks = append(dirLinks, link)
		}
		readOnlyLinks = append(readOnlyLinks, roItems...)
	}
	return root, cleanup, nil
}

func removeReadOnlyLinks(items []readOnlyLink) error {
	for _, item := range items {
		err := os.Remove(item.dst)
		_ = os.Chmod(item.src, item.mode)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func wrapModelLinkCheckError(id string, cause error) error {
	if cause == nil {
		return errors.New(locales.ErrModelLinkCheck(id))
	}
	return apperr.Wrap(fmt.Sprintf("%s (%v)", locales.ErrModelLinkCheck(id), cause), cause)
}
