//go:build !windows

package models

import (
	"os"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

func mountModelDirectory(target, link string, targetInfo os.FileInfo, id string) (bool, []readOnlyLink, error) {
	if err := os.Symlink(target, link); err != nil {
		return false, nil, apperr.Wrap(locales.ErrModelLink(err.Error()), err)
	}
	actual, err := os.Stat(link)
	if err != nil {
		_ = os.Remove(link)
		return false, nil, wrapModelLinkCheckError(id, err)
	}
	if !os.SameFile(targetInfo, actual) {
		_ = os.Remove(link)
		return false, nil, wrapModelLinkCheckError(id, nil)
	}
	return true, nil, nil
}
