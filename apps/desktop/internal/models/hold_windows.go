package models

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"golang.org/x/sys/windows"
)

// The model manager, recognition, export and MCP may all request the same
// resumable file. Only one process can write that set of partials at a time.
func holdStemDownload(dir, id string) (func(), error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(strings.ToLower(filepath.Join(path, id))))
	name, err := windows.UTF16PtrFromString(fmt.Sprintf("Local\\OneSub.StemDownload.%x", key))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(h)
		return nil, errors.New(locales.ModelDownloadConflict())
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// Allow a replacement at the same path. The queue checks file identity before
// each reuse. If another writer is present, fall back to a fresh hash per use.
func holdReadOnly(path string) *os.File {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil
	}
	return os.NewFile(uintptr(h), path)
}
