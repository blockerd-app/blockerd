package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// HelperClient talks to the optional root relay helper (blockerd -relay): only
// needed when routing a *remote* server's DNS through this machine. Port of
// Net.swift's HelperClient enum.
type HelperClient struct {
	Dir string // data dir the relay helper writes relay.info/relay.token into
}

// NewHelperClient builds a HelperClient pointed at the OS-appropriate data dir
// (mirrors cmd/blockerd/main.go's defaultDataDir()).
func NewHelperClient() HelperClient {
	return HelperClient{Dir: defaultDataDir()}
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("ProgramData"), "BlockerD")
	}
	return "/var/lib/blockerd"
}

func (h HelperClient) base() (string, bool) {
	data, err := os.ReadFile(filepath.Join(h.Dir, "relay.info"))
	if err != nil {
		return "", false
	}
	var info struct {
		Control string `json:"control"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.Control == "" {
		return "", false
	}
	return "http://" + info.Control, true
}

func (h HelperClient) token() (string, bool) {
	data, err := os.ReadFile(filepath.Join(h.Dir, "relay.token"))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// Installed reports whether the relay helper has ever announced itself.
func (h HelperClient) Installed() bool {
	_, err := os.Stat(filepath.Join(h.Dir, "relay.info"))
	return err == nil
}

// Request calls one endpoint on the relay helper's local control API.
func (h HelperClient) Request(ctx context.Context, path, method string, body any) ([]byte, error) {
	base, ok := h.base()
	tok, okTok := h.token()
	if !ok || !okTok {
		return nil, &APIError{Status: 0, Message: "the helper has not announced itself"}
	}
	data, status, err := checkedDo(ctx, method, base+path, body, tok, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, &APIError{Status: status, Message: strings.TrimSpace(string(data))}
	}
	return data, nil
}

// Status calls GET /relay/status.
func (h HelperClient) Status(ctx context.Context) (HelperStatus, error) {
	data, err := h.Request(ctx, "/relay/status", http.MethodGet, nil)
	if err != nil {
		return HelperStatus{}, err
	}
	var out HelperStatus
	err = json.Unmarshal(data, &out)
	return out, err
}
