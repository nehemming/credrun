package onepassword

// libraries returns where the library can be, in the order that the SDK looks.
func libraries() ([]string, error) {
	return []string{
		"/usr/bin/1password/libop_sdk_ipc_client.so",
		"/opt/1Password/libop_sdk_ipc_client.so",
		"/snap/bin/1password/libop_sdk_ipc_client.so",
	}, nil
}
