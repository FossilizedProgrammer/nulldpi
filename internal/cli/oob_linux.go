//go:build linux

package cli

// oobSupported reports whether the platform can put a byte into the TCP urgent
// pointer. Linux can; a platform without that path would have to fall back to a
// plain split (see Strategy.Chunks).
func oobSupported() bool { return true }
