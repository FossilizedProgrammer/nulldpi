//go:build !windows

package cli

// oobSupported reports whether the platform can put a byte into the TCP urgent
// pointer. Unix can; Windows cannot (see oob_windows.go), and strategies that
// depend on it have to fall back to a plain split there.
func oobSupported() bool { return true }
