//go:build !windows

package cli

// enableSystemProxy has no portable equivalent on Unix: there is no single
// machine-wide proxy setting that every browser honours.
func enableSystemProxy(string) error { return errSystemProxyUnsupported }

func disableSystemProxy() error { return errSystemProxyUnsupported }

func systemProxyStatus() string { return "" }
