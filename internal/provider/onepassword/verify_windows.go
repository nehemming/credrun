package onepassword

import (
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

// identity is what Microsoft puts in every certificate that it issues to 1Password. The
// certificates themselves last only days. 1Password publishes it at
// https://support.1password.com/verify-download/.
var identity = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 97, 661420558, 769123285, 207353056, 500447802}

var errSigner = errors.New("cannot read who signed it")

// The parts of wintrust.dll that say who made the signature that Windows has checked.
var (
	wintrust     = windows.NewLazySystemDLL("wintrust.dll")
	providerData = wintrust.NewProc("WTHelperProvDataFromStateData")
	signerOf     = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	certOf       = wintrust.NewProc("WTHelperGetProvCertFromChain")
)

// providerCert is the start of the Windows type CRYPT_PROVIDER_CERT.
type providerCert struct {
	_           uint32 // the size
	certificate *windows.CertContext
}

// verify checks that the library is unchanged since 1Password signed it.
func verify(path string) error {
	return verifySigner(path, identity)
}

func verifySigner(path string, signer asn1.ObjectIdentifier) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSignature, err)
	}

	// Nobody can change or replace the file while this is open. It stays open until the
	// helper ends, so that the SDK loads the file that was checked.
	file, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return fmt.Errorf("%w: open %s: %w", ErrSignature, path, err)
	}

	certificate, err := signedBy(name, file)
	if err == nil && !slices.ContainsFunc(certificate.UnknownExtKeyUsage, signer.Equal) {
		err = fmt.Errorf("%w: it is signed by %s", ErrSignature, certificate.Subject)
	}

	if err != nil {
		_ = windows.CloseHandle(file)

		return fmt.Errorf("%s: %w", path, err)
	}

	return nil
}

// signedBy has Windows check the signature, and returns the certificate that made it.
func signedBy(name *uint16, file windows.Handle) (*x509.Certificate, error) {
	target := &windows.WinTrustFileInfo{
		Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: name, File: file,
	}
	data := &windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(target), //nolint:gosec // the Windows type is a union
	}

	checked := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)

	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	}()

	if checked != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignature, checked)
	}

	state, _, _ := providerData.Call(uintptr(data.StateData))
	if state == 0 {
		return nil, fmt.Errorf("%w: %w", ErrSignature, errSigner)
	}

	chain, _, _ := signerOf.Call(state, 0, 0, 0)
	if chain == 0 {
		return nil, fmt.Errorf("%w: %w", ErrSignature, errSigner)
	}

	first, _, _ := certOf.Call(chain, 0)
	if first == 0 {
		return nil, fmt.Errorf("%w: %w", ErrSignature, errSigner)
	}

	// Windows owns this memory until the state is closed. Go through a pointer to the
	// address, because it is not one of Go's.
	context := (*(**providerCert)(unsafe.Pointer(&first))).certificate //nolint:gosec // see above

	encoded := unsafe.Slice(context.EncodedCert, context.Length) //nolint:gosec // see above

	certificate, err := x509.ParseCertificate(slices.Clone(encoded))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignature, err)
	}

	return certificate, nil
}
