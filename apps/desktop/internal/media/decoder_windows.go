package media

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SystemVideoDecoderAvailable enumerates Media Foundation decoders, including
// hardware and Store extensions. Package names alone miss built-in/vendor
// decoders. A registered decoder does not guarantee support for every profile.
// Call off the UI thread; initialization and enumeration stay on one COM thread.
func SystemVideoDecoderAvailable(codec string) (bool, error) {
	subtype, ok := map[string]uint32{"hevc": 0x43564548, "av1": 0x31305641, "vp9": 0x30395056, "h264": 0x34363248}[codec]
	if !ok {
		return false, fmt.Errorf("unsupported decoder query: %s", codec)
	}
	return systemVideoDecoderAvailable(subtype)
}

func systemVideoDecoderAvailable(subtype uint32) (bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE still owns a CoInitializeEx reference; RPC_E_CHANGED_MODE
	// means the caller already chose an apartment, so do not uninitialize it.
	err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	if err == nil || err == syscall.Errno(1) {
		defer windows.CoUninitialize()
	} else if err != syscall.Errno(0x80010106) {
		return false, err
	}
	mf := windows.NewLazySystemDLL("mfplat.dll")
	startup, shutdown, enumerate := mf.NewProc("MFStartup"), mf.NewProc("MFShutdown"), mf.NewProc("MFTEnumEx")
	for _, proc := range []*windows.LazyProc{startup, shutdown, enumerate} {
		if err := proc.Find(); err != nil {
			return false, err
		}
	}
	if hr, _, _ := startup.Call(0x00020070, 0); int32(hr) < 0 {
		return false, fmt.Errorf("MFStartup: %#x", uint32(hr))
	}
	defer shutdown.Call()
	category := windows.GUID{Data1: 0xd6c02d4b, Data2: 0x6833, Data3: 0x45b4, Data4: [8]byte{0x97, 0x1a, 0x05, 0xa4, 0xb0, 0x4b, 0xab, 0x91}}
	videoType := windows.GUID{Data1: 0x73646976, Data2: 0, Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}}
	input := struct{ Major, Subtype windows.GUID }{videoType, videoType}
	input.Subtype.Data1 = subtype
	var activates *uintptr
	var count uint32
	// Sync, async, hardware and local decoders with system sorting/filtering;
	// exclude transforms restricted to transcoding or requiring an unlock.
	const flags = 0x1 | 0x2 | 0x4 | 0x10 | 0x40
	// Windows x64/ARM64 pass this 16-byte GUID value indirectly.
	hr, _, _ := enumerate.Call(uintptr(unsafe.Pointer(&category)), flags, uintptr(unsafe.Pointer(&input)), 0, uintptr(unsafe.Pointer(&activates)), uintptr(unsafe.Pointer(&count)))
	if int32(hr) < 0 {
		return false, fmt.Errorf("MFTEnumEx: %#x", uint32(hr))
	}
	if activates != nil {
		defer windows.CoTaskMemFree(unsafe.Pointer(activates))
		for _, activate := range unsafe.Slice(activates, count) {
			vtable := *(*[3]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(activate))))
			syscall.SyscallN(vtable[2], activate) // IUnknown.Release
		}
	}
	return count > 0, nil
}
