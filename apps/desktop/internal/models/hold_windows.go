package models

import (
	"os"

	"golang.org/x/sys/windows"
)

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
