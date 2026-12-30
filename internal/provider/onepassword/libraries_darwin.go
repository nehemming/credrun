package onepassword

// libraries returns where the library can be. The SDK looks here first, and then in the
// user's own Applications directory. That one is not supported, because another program
// could replace the library after credrun has checked it.
func libraries() ([]string, error) {
	return []string{"/Applications/1Password.app/Contents/Frameworks/libop_sdk_ipc_client.dylib"}, nil
}
