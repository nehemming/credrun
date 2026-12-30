package config_test

import "testing"

// makePipe does nothing, because Windows does not keep pipes among files.
func makePipe(*testing.T, string) {}
