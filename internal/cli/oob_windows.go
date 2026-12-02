//go:build windows

package cli

// oobSupported reports whether the platform can put a byte into the TCP urgent
// pointer. Go has no portable urgent-data call on Windows, so an oob step there
// degrades to a delayed split instead of silently writing plain data.
func oobSupported() bool { return false }
