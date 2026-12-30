//go:build cgo

package onepassword

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

// credrun_verify returns 0 if the file at path has a valid signature that meets the
// requirement.
static OSStatus credrun_verify(const char *path, const char *requirement) {
	CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, strlen(path), false);
	CFStringRef text = CFStringCreateWithCString(NULL, requirement, kCFStringEncodingUTF8);
	SecStaticCodeRef code = NULL;
	SecRequirementRef rule = NULL;
	OSStatus status = errSecParam;

	if (url != NULL && text != NULL) {
		status = SecRequirementCreateWithString(text, kSecCSDefaultFlags, &rule);
	}
	if (status == errSecSuccess) {
		status = SecStaticCodeCreateWithPath(url, kSecCSDefaultFlags, &code);
	}
	if (status == errSecSuccess) {
		status = SecStaticCodeCheckValidity(code, kSecCSStrictValidate | kSecCSCheckAllArchitectures, rule);
	}

	if (code != NULL) CFRelease(code);
	if (rule != NULL) CFRelease(rule);
	if (text != NULL) CFRelease(text);
	if (url != NULL) CFRelease(url);

	return status;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// requirement describes a Developer ID signature, which Apple issues, for 1Password's
// team and this library. 2BUA8C4S2C is the team ID of AgileBits, who make 1Password.
const requirement = `anchor apple generic and identifier "libop_sdk_ipc_client"` +
	` and certificate 1[field.1.2.840.113635.100.6.2.6] exists` +
	` and certificate leaf[field.1.2.840.113635.100.6.1.13] exists` +
	` and certificate leaf[subject.OU] = "2BUA8C4S2C"`

// verify checks that the library is unchanged since 1Password signed it.
func verify(path string) error {
	cPath, cRequirement := C.CString(path), C.CString(requirement)

	defer C.free(unsafe.Pointer(cPath))
	defer C.free(unsafe.Pointer(cRequirement))

	if status := C.credrun_verify(cPath, cRequirement); status != 0 {
		return fmt.Errorf("%w: %s (macOS error %d)", ErrSignature, path, int(status))
	}

	return nil
}
