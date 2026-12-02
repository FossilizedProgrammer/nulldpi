//go:build windows

package cli

import (
	"fmt"
	"net"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// Windows browsers read the machine proxy from HKCU Internet Settings; without
// flipping these values a started proxy changes nothing and the browser keeps
// talking to the filtered DNS answers on its own.
const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

var (
	modWininet             = syscall.NewLazyDLL("wininet.dll")
	procInternetSetOptionW = modWininet.NewProc("InternetSetOptionW")
)

// proxySettingNames are the values nulldpi backs up and restores.
var proxySettingNames = []string{"ProxyEnable", "ProxyServer", "ProxyOverride", "AutoConfigURL"}

// defaultProxyBypass keeps loopback and LAN traffic off the proxy, so printing,
// file sharing and local servers keep working while it is on.
const defaultProxyBypass = "<local>;localhost;127.*;10.*;192.168.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;169.254.*"

// refreshProxySettings tells running WinINet consumers (Edge, Chrome, Firefox
// and the WinHTTP stack) that the settings changed.
func refreshProxySettings() {
	const (
		internetOptionRefresh         = 37
		internetOptionSettingsChanged = 39
	)
	_, _, _ = procInternetSetOptionW.Call(0, internetOptionSettingsChanged, 0, 0)
	_, _, _ = procInternetSetOptionW.Call(0, internetOptionRefresh, 0, 0)
}

func readProxyValue(k registry.Key, name string) proxyValue {
	if v, _, err := k.GetIntegerValue(name); err == nil {
		return proxyValue{Kind: proxyValueDword, Num: uint32(v)}
	}
	if v, _, err := k.GetStringValue(name); err == nil {
		return proxyValue{Kind: proxyValueString, Str: v}
	}
	return missingProxyValue()
}

func writeProxyValue(k registry.Key, name string, v proxyValue) error {
	switch v.Kind {
	case proxyValueDword:
		return k.SetDWordValue(name, v.Num)
	case proxyValueString:
		return k.SetStringValue(name, v.Str)
	default:
		if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
}

// enableSystemProxy routes every browser through addr and remembers what it
// replaced. A backup left by an earlier run is kept, so the original values are
// never overwritten by our own settings.
func enableSystemProxy(addr string) error {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("invalid proxy address %q: %w", addr, err)
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	b, had := loadProxyBackup()
	if !had {
		b = &proxyBackup{Values: map[string]proxyValue{}}
		for _, name := range proxySettingNames {
			b.Values[name] = readProxyValue(k, name)
		}
	}
	b.Addr = addr
	if err := saveProxyBackup(b); err != nil {
		return err
	}

	if err := k.SetStringValue("ProxyServer", addr); err != nil {
		return err
	}
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	// A PAC script outranks the manual proxy in WinINet; drop it for the
	// duration of the session (the backup puts it back on "stop").
	if err := k.DeleteValue("AutoConfigURL"); err != nil && err != registry.ErrNotExist {
		return err
	}
	if cur := readProxyValue(k, "ProxyOverride"); cur.Kind != proxyValueString || cur.Str == "" {
		if err := k.SetStringValue("ProxyOverride", defaultProxyBypass); err != nil {
			return err
		}
	}
	refreshProxySettings()
	return nil
}

// disableSystemProxy restores the settings saved by enableSystemProxy.
func disableSystemProxy() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	b, ok := loadProxyBackup()
	if !ok {
		// No backup: only step aside if the setting looks like ours, so a
		// user's own corporate proxy is never cleared by accident.
		ours := fmt.Sprintf("127.0.0.1:%d", loadConfig().Port)
		enable := readProxyValue(k, "ProxyEnable")
		server := readProxyValue(k, "ProxyServer")
		if enable.Kind == proxyValueDword && enable.Num == 1 &&
			server.Kind == proxyValueString && server.Str == ours {
			if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
				return err
			}
			refreshProxySettings()
		}
		return nil
	}

	var firstErr error
	for _, name := range proxySettingNames {
		v, ok := b.Values[name]
		if !ok {
			continue
		}
		if err := writeProxyValue(k, name, v); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("restoring %s: %w", name, err)
		}
	}
	refreshProxySettings()
	if firstErr != nil {
		return firstErr
	}
	clearProxyBackup()
	return nil
}

// systemProxyStatus describes the current Windows proxy for "nulldpi status".
func systemProxyStatus() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	enable := readProxyValue(k, "ProxyEnable")
	server := readProxyValue(k, "ProxyServer")
	if enable.Kind != proxyValueDword || enable.Num == 0 || server.Kind != proxyValueString || server.Str == "" {
		return "off"
	}
	status := "on (" + server.Str + ")"
	if _, ok := loadProxyBackup(); ok {
		status += ", restored by \"nulldpi stop\""
	}
	if pac := readProxyValue(k, "AutoConfigURL"); pac.Kind == proxyValueString && pac.Str != "" {
		status += ", PAC active: " + pac.Str
	}
	return status
}
