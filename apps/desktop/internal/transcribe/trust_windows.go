package transcribe

import (
	"context"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Official NVIDIA redistributables may be unsigned. Accept their pinned bytes
// or another NVIDIA-signed build, never just a familiar filename on PATH.
func TrustedCUDAFile(ctx context.Context, path string) bool {
	_, ok := trustedCUDAIdentity(ctx, path)
	return ok
}

func trustedCUDAIdentity(ctx context.Context, path string) (string, bool) {
	if path == "" || !filepath.IsAbs(path) || ctx.Err() != nil {
		return "", false
	}
	if hash := nvidiaDLLs.digest(ctx, path); hash != "" {
		return hash, true
	}
	return "", ctx.Err() == nil && nvidiaSigned(path)
}

var wintrust = windows.NewLazySystemDLL("wintrust.dll")
var providerData = wintrust.NewProc("WTHelperProvDataFromStateData")
var providerSigner = wintrust.NewProc("WTHelperGetProvSignerFromChain")
var providerCert = wintrust.NewProc("WTHelperGetProvCertFromChain")

func nvidiaSigned(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	info := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: name}
	data := windows.WinTrustData{Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE, StateAction: windows.WTD_STATEACTION_VERIFY, ProvFlags: windows.WTD_CACHE_ONLY_URL_RETRIEVAL, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info)}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	}()
	if err != nil {
		return false
	}
	// Use the first certificate of the signer Windows actually validated, not
	// a version-resource company name or an unrelated certificate in the file.
	provider, _, _ := providerData.Call(uintptr(data.StateData))
	if provider == 0 {
		return false
	}
	signer, _, _ := providerSigner.Call(provider, 0, 0, 0)
	if signer == 0 {
		return false
	}
	leaf, _, _ := providerCert.Call(signer, 0)
	if leaf == 0 {
		return false
	}
	cert := (*struct {
		Size uint32
		Cert *windows.CertContext
	})(unsafe.Pointer(leaf)).Cert
	if cert == nil {
		return false
	}
	var subject [256]uint16
	n := windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &subject[0], uint32(len(subject)))
	return n > 1 && strings.EqualFold(windows.UTF16ToString(subject[:]), "NVIDIA Corporation")
}
