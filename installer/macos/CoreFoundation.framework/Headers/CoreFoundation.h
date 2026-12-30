// The few parts of Apple's framework that credrun uses, so that Linux can compile it for macOS.
#pragma once
#include <stdbool.h>

typedef unsigned char Boolean;
typedef unsigned char UInt8;
typedef int OSStatus;
typedef long CFIndex;
typedef unsigned int CFStringEncoding;
typedef const void *CFTypeRef;
typedef const struct __CFAllocator *CFAllocatorRef;
typedef const struct __CFString *CFStringRef;
typedef const struct __CFURL *CFURLRef;

enum { kCFStringEncodingUTF8 = 0x08000100 };

CFURLRef CFURLCreateFromFileSystemRepresentation(CFAllocatorRef, const UInt8 *, CFIndex, Boolean);
CFStringRef CFStringCreateWithCString(CFAllocatorRef, const char *, CFStringEncoding);
void CFRelease(CFTypeRef);
