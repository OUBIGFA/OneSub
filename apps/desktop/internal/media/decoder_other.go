//go:build !windows

package media

import "fmt"

// Windows Store guidance is never offered on other platforms.
func SystemVideoDecoderAvailable(codec string) (bool, error) {
	return false, fmt.Errorf("Windows decoder query is unavailable for %s", codec)
}
