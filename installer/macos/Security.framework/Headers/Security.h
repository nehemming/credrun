// The few parts of Apple's framework that credrun uses, so that Linux can compile it for macOS.
#pragma once
#include <stdbool.h>

#include <CoreFoundation/CoreFoundation.h>

typedef const struct __SecCode *SecStaticCodeRef;
typedef struct __SecRequirement *SecRequirementRef;
typedef unsigned int SecCSFlags;

enum { errSecSuccess = 0, errSecParam = -50 };
enum { kSecCSDefaultFlags = 0, kSecCSCheckAllArchitectures = 1 << 0, kSecCSStrictValidate = 1 << 4 };

OSStatus SecRequirementCreateWithString(CFStringRef, SecCSFlags, SecRequirementRef *);
OSStatus SecStaticCodeCreateWithPath(CFURLRef, SecCSFlags, SecStaticCodeRef *);
OSStatus SecStaticCodeCheckValidity(SecStaticCodeRef, SecCSFlags, SecRequirementRef);
