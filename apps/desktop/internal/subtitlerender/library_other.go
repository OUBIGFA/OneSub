//go:build !windows

package subtitlerender

import "errors"

// OneSub distributes the locked Windows media runtime only.
func loadLibrary(string) (*library, error) {
	return nil, errors.New("native subtitles require the packaged Windows libass runtime")
}
