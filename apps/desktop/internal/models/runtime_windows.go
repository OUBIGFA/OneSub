//go:build windows

package models

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"golang.org/x/sys/windows"
)

const (
	reparseTagMountPoint   = 0xA0000003
	reparseHeaderSize      = 8
	mountPointHeaderSize   = 8
	maxReparseBufferLength = 16384
)

var errHardLinkUnsupported = errors.New("hard link tree unsupported for directory")

// mountModelDirectory prefers NTFS hard links so Windows 11 RedirectionGuard
// (ProcessRedirectionTrustPolicy) never blocks traversing user-created mount
// points. Cross-volume selections fall back to a native Win32 junction.
func mountModelDirectory(target, link string, targetInfo os.FileInfo, id string) (bool, []readOnlyLink, error) {
	roItems, err := mirrorDirectoryWithHardLinks(target, link)
	if err == nil {
		return false, roItems, nil
	}
	_ = removeReadOnlyLinks(roItems)
	_ = os.RemoveAll(link)
	if junctionErr := createDirectoryJunction(link, target); junctionErr != nil {
		return false, nil, apperr.Wrap(locales.ErrModelLink(junctionErr.Error()), junctionErr)
	}
	actual, statErr := os.Stat(link)
	if statErr != nil {
		_ = os.Remove(link)
		return false, nil, wrapModelLinkCheckError(id, statErr)
	}
	if !os.SameFile(targetInfo, actual) {
		_ = os.Remove(link)
		return false, nil, wrapModelLinkCheckError(id, nil)
	}
	return true, nil, nil
}

func mirrorDirectoryWithHardLinks(srcDir, dstDir string) ([]readOnlyLink, error) {
	if err := os.Mkdir(dstDir, 0700); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, err
	}
	roItems := []readOnlyLink{}
	for _, entry := range entries {
		srcPath := filepath.Join(srcDir, entry.Name())
		dstPath := filepath.Join(dstDir, entry.Name())
		entryType := entry.Type()
		if entryType&(os.ModeSymlink|os.ModeIrregular) != 0 {
			resolvedInfo, statErr := os.Stat(srcPath)
			if statErr != nil || resolvedInfo.IsDir() {
				return roItems, errHardLinkUnsupported
			}
			if linkErr := linkAndVerifyFile(srcPath, dstPath, resolvedInfo, &roItems); linkErr != nil {
				return roItems, linkErr
			}
			continue
		}
		if entry.IsDir() {
			nested, subErr := mirrorDirectoryWithHardLinks(srcPath, dstPath)
			roItems = append(roItems, nested...)
			if subErr != nil {
				return roItems, subErr
			}
			continue
		}
		srcInfo, statErr := os.Stat(srcPath)
		if statErr != nil {
			return roItems, statErr
		}
		if linkErr := linkAndVerifyFile(srcPath, dstPath, srcInfo, &roItems); linkErr != nil {
			return roItems, linkErr
		}
	}
	return roItems, nil
}

func linkAndVerifyFile(srcPath, dstPath string, srcInfo os.FileInfo, roItems *[]readOnlyLink) error {
	if err := os.Link(srcPath, dstPath); err != nil {
		return err
	}
	dstInfo, err := os.Stat(dstPath)
	if err != nil {
		return err
	}
	if !os.SameFile(srcInfo, dstInfo) {
		return errors.New("hard link target mismatch")
	}
	if srcInfo.Mode()&0200 == 0 {
		*roItems = append(*roItems, readOnlyLink{src: srcPath, dst: dstPath, mode: srcInfo.Mode()})
	}
	return nil
}

func createDirectoryJunction(link, target string) error {
	cleaned := filepath.Clean(target)
	printName := strings.TrimPrefix(cleaned, `\\?\`)
	substituteName := `\??\` + printName
	subUnits := utf16.Encode([]rune(substituteName))
	printUnits := utf16.Encode([]rune(printName))
	subByteLen := len(subUnits) * 2
	printByteLen := len(printUnits) * 2
	dataLen := mountPointHeaderSize + subByteLen + 2 + printByteLen + 2
	totalLen := reparseHeaderSize + dataLen
	if totalLen > maxReparseBufferLength {
		return errors.New("junction target path exceeds Windows reparse buffer limit")
	}

	buffer := make([]byte, totalLen)
	binary.LittleEndian.PutUint32(buffer[0:4], reparseTagMountPoint)
	binary.LittleEndian.PutUint16(buffer[4:6], uint16(dataLen))
	binary.LittleEndian.PutUint16(buffer[6:8], 0)
	binary.LittleEndian.PutUint16(buffer[8:10], 0)
	binary.LittleEndian.PutUint16(buffer[10:12], uint16(subByteLen))
	binary.LittleEndian.PutUint16(buffer[12:14], uint16(subByteLen+2))
	binary.LittleEndian.PutUint16(buffer[14:16], uint16(printByteLen))

	offset := reparseHeaderSize + mountPointHeaderSize
	for _, unit := range subUnits {
		binary.LittleEndian.PutUint16(buffer[offset:offset+2], unit)
		offset += 2
	}
	offset += 2
	for _, unit := range printUnits {
		binary.LittleEndian.PutUint16(buffer[offset:offset+2], unit)
		offset += 2
	}

	if err := os.Mkdir(link, 0700); err != nil {
		return err
	}
	linkPtr, err := windows.UTF16PtrFromString(link)
	if err != nil {
		_ = os.Remove(link)
		return err
	}
	handle, err := windows.CreateFile(
		linkPtr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		_ = os.Remove(link)
		return err
	}
	var bytesReturned uint32
	ioctlErr := windows.DeviceIoControl(
		handle,
		windows.FSCTL_SET_REPARSE_POINT,
		&buffer[0],
		uint32(len(buffer)),
		nil,
		0,
		&bytesReturned,
		nil,
	)
	closeErr := windows.CloseHandle(handle)
	if ioctlErr != nil {
		_ = os.Remove(link)
		return ioctlErr
	}
	if closeErr != nil {
		_ = os.Remove(link)
		return closeErr
	}
	return nil
}
