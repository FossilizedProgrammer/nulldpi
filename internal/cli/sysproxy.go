package cli

import (
	"encoding/json"
	"errors"
	"os"
)

// errSystemProxyUnsupported means this platform has no automatic way to point
// the machine's browsers at the local proxy.
var errSystemProxyUnsupported = errors.New("automatic system proxy switching is not available on this platform")

const (
	proxyValueMissing = "missing"
	proxyValueString  = "string"
	proxyValueDword   = "dword"
)

// proxyValue is one system proxy setting exactly as it was before nulldpi
// changed it, so "stop" can put the machine back the way it found it.
type proxyValue struct {
	Kind string `json:"kind"`
	Str  string `json:"str,omitempty"`
	Num  uint32 `json:"num,omitempty"`
}

func missingProxyValue() proxyValue { return proxyValue{Kind: proxyValueMissing} }

// proxyBackup stores the pre-nulldpi state of the settings we touch. It lives on
// disk because "stop" is usually a different process from "start".
type proxyBackup struct {
	Addr   string                `json:"addr"`
	Values map[string]proxyValue `json:"values"`
}

func sysProxyBackupPath() string {
	p, err := stateFile("sysproxy-backup.json")
	if err != nil {
		return ""
	}
	return p
}

func loadProxyBackup() (*proxyBackup, bool) {
	path := sysProxyBackupPath()
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var b proxyBackup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, false
	}
	if b.Values == nil {
		return nil, false
	}
	return &b, true
}

func saveProxyBackup(b *proxyBackup) error {
	path := sysProxyBackupPath()
	if path == "" {
		return errors.New("no state directory for the system proxy backup")
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func clearProxyBackup() {
	if path := sysProxyBackupPath(); path != "" {
		_ = os.Remove(path)
	}
}
