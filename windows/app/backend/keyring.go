package backend

import "github.com/zalando/go-keyring"

// Secret storage: Windows Credential Manager / Linux Secret Service, selected
// automatically by go-keyring per OS. Port of Net.swift's Keychain enum.
const keyringService = "app.blockerd.client"

// GetToken returns the stored admin token for a server id, or "" if none.
func GetToken(account string) string {
	v, err := keyring.Get(keyringService, account)
	if err != nil {
		return ""
	}
	return v
}

// SetToken stores (or, if value is empty, deletes) the admin token for a server id.
func SetToken(account, value string) {
	if value == "" {
		_ = keyring.Delete(keyringService, account)
		return
	}
	_ = keyring.Set(keyringService, account, value)
}
