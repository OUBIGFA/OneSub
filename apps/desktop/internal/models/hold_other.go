//go:build !windows

package models

import "os"

// A regular open cannot prevent concurrent writes on these platforms.
func holdReadOnly(string) *os.File { return nil }
