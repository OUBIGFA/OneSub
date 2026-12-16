package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// attachConsole lets the windowed executable print to the console that
// started it. Redirected output keeps its pipe or file.
func attachConsole() {
	const attachParent = ^uint32(0)
	attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := attach.Call(uintptr(attachParent)); r == 0 {
		return
	}
	for _, std := range []struct {
		handle uint32
		file   **os.File
	}{{windows.STD_OUTPUT_HANDLE, &os.Stdout}, {windows.STD_ERROR_HANDLE, &os.Stderr}} {
		if h, err := windows.GetStdHandle(std.handle); err == nil && h != 0 && h != windows.InvalidHandle {
			if t, _ := windows.GetFileType(h); t != windows.FILE_TYPE_UNKNOWN {
				continue
			}
		}
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			*std.file = f
		}
	}
}
