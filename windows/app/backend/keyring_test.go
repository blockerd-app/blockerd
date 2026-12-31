package backend

import (
	"bytes"
	"testing"
)

func TestEncryptedTokenMapRoundTripAndMachineBinding(t *testing.T) {
	keyA := deriveMachineKey("machine-uuid-alpha", 1000)
	keyB := deriveMachineKey("machine-uuid-beta", 1000)
	keyOtherUID := deriveMachineKey("machine-uuid-alpha", 1001)

	tokens := map[string]string{
		"srv-home":   "bc_secret_home_token_123",
		"srv-office": "bc_secret_office_token_456",
	}

	raw, err := encryptTokenMap(tokens, keyA)
	if err != nil {
		t.Fatalf("encryptTokenMap: %v", err)
	}
	if bytes.Contains(raw, []byte("bc_secret_home_token_123")) {
		t.Fatal("plaintext token leaked into encrypted envelope")
	}

	got, err := decryptTokenMap(raw, keyA)
	if err != nil {
		t.Fatalf("decryptTokenMap on same machine: %v", err)
	}
	if got["srv-home"] != tokens["srv-home"] || got["srv-office"] != tokens["srv-office"] {
		t.Fatalf("decrypted map mismatch: got %+v", got)
	}

	if _, err := decryptTokenMap(raw, keyB); err == nil {
		t.Fatal("expected decryption on different machine fingerprint to fail")
	}
	if _, err := decryptTokenMap(raw, keyOtherUID); err == nil {
		t.Fatal("expected decryption under different UID to fail")
	}
}
