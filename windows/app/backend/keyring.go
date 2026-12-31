package backend

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

// Secret storage:
//   - Windows: Windows Credential Manager (DPAPI machine+user encrypted) via go-keyring.
//   - Linux:   Secret Service (GNOME Keyring / KWallet) via go-keyring, with an automatic
//              machine-bound AES-256-GCM fallback file (~/.config/BlockerD/tokens.enc, 0600)
//              for Wayland / Hyprland / minimal sessions where no D-Bus keyring daemon is active.
const keyringService = "app.blockerd.client"

var fallbackStoreMu sync.Mutex

type encryptedTokenEnvelope struct {
	V  int    `json:"v"`
	CT string `json:"ct"`
}

// GetToken returns the stored token for a server id, or "" if none.
func GetToken(account string) string {
	if account == "" {
		return ""
	}
	if v, err := keyring.Get(keyringService, account); err == nil && v != "" {
		return v
	}
	return readFallbackToken(account)
}

// SetToken stores (or, if value is empty, deletes) the token for a server id.
func SetToken(account, value string) {
	if account == "" {
		return
	}
	if value == "" {
		_ = keyring.Delete(keyringService, account)
		writeFallbackToken(account, "")
		return
	}
	if err := keyring.Set(keyringService, account, value); err == nil {
		// Stored in OS keyring; remove any stale fallback entry for this account.
		writeFallbackToken(account, "")
		return
	}
	// OS keyring unavailable (e.g. Linux Wayland/Hyprland without Secret Service):
	// store encrypted & bound to this machine's hardware/OS machine-id.
	writeFallbackToken(account, value)
}

func fallbackStorePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil || home == "" {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "BlockerD", "tokens.enc")
}

func machineFingerprint() string {
	switch runtime.GOOS {
	case "linux":
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id", "/sys/class/dmi/id/product_uuid"} {
			if raw, err := os.ReadFile(p); err == nil {
				if s := strings.TrimSpace(string(raw)); s != "" {
					return s
				}
			}
		}
	}
	host, _ := os.Hostname()
	return host
}

func deriveMachineKey(fingerprint string, uid int) []byte {
	sum := sha256.Sum256([]byte("app.blockerd.client.tokenstore.v1|" + runtime.GOOS + "|" + fingerprint + "|uid=" + strconv.Itoa(uid)))
	return sum[:]
}

func encryptTokenMap(m map[string]string, key []byte) ([]byte, error) {
	plain, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	combined := gcm.Seal(nonce, nonce, plain, []byte("app.blockerd.client.tokenstore.v1"))
	return json.Marshal(encryptedTokenEnvelope{
		V:  1,
		CT: base64.StdEncoding.EncodeToString(combined),
	})
}

func decryptTokenMap(raw []byte, key []byte) (map[string]string, error) {
	var env encryptedTokenEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.V != 1 || env.CT == "" {
		return nil, os.ErrInvalid
	}
	combined, err := base64.StdEncoding.DecodeString(env.CT)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(combined) < ns+gcm.Overhead() {
		return nil, os.ErrInvalid
	}
	plain, err := gcm.Open(nil, combined[:ns], combined[ns:], []byte("app.blockerd.client.tokenstore.v1"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(plain, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func readFallbackToken(account string) string {
	fallbackStoreMu.Lock()
	defer fallbackStoreMu.Unlock()
	p := fallbackStorePath()
	if p == "" {
		return ""
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	key := deriveMachineKey(machineFingerprint(), os.Getuid())
	m, err := decryptTokenMap(raw, key)
	if err != nil {
		return ""
	}
	return m[account]
}

func writeFallbackToken(account, value string) {
	fallbackStoreMu.Lock()
	defer fallbackStoreMu.Unlock()
	p := fallbackStorePath()
	if p == "" {
		return
	}
	key := deriveMachineKey(machineFingerprint(), os.Getuid())
	m := map[string]string{}
	if raw, err := os.ReadFile(p); err == nil {
		if existing, derr := decryptTokenMap(raw, key); derr == nil {
			m = existing
		}
	}
	if value == "" {
		if _, exists := m[account]; !exists {
			return
		}
		delete(m, account)
	} else {
		m[account] = value
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	encoded, err := encryptTokenMap(m, key)
	if err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return
	}
	_ = os.Chmod(tmp, 0o600)
	_ = os.Rename(tmp, p)
	_ = os.Chmod(p, 0o600)
}
