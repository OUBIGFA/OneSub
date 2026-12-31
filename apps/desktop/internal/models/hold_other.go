//go:build !windows

package models

import (
	"errors"
	"os"
)

func holdStemDownload(dir, id string) (func(), error) {
	return nil, errors.New("Stem Fission requires Windows x64")
}

// A regular open cannot prevent concurrent writes on these platforms.
func holdReadOnly(string) *os.File { return nil }
