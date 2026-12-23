package store

import "testing"

func TestClientsAndScopedRules(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	auto, err := s.ClientForIP("10.0.0.2") // created from DNS traffic
	if err != nil || auto == "" {
		t.Fatal(err)
	}
	if again, _ := s.ClientForIP("10.0.0.2"); again != auto {
		t.Error("client for an IP must be stable")
	}

	id, err := s.UpsertRule("ads.example.com", "deny", false, []string{auto})
	if err != nil {
		t.Fatal(err)
	}
	// The Mac relay now registers with a stable id from the same IP: the placeholder merges into it.
	real, changed, err := s.TouchClient("abcdef0123456789", "macbook", "10.0.0.2")
	if err != nil || real != "abcdef0123456789" || !changed {
		t.Fatalf("touch: %v %v %v", real, changed, err)
	}
	rules, _ := s.Rules()
	if len(rules) != 1 || rules[0].ID != id || len(rules[0].Clients) != 1 || rules[0].Clients[0] != real {
		t.Fatalf("rule not merged: %+v", rules)
	}
	if cl, _ := s.Clients(); len(cl) != 1 || cl[0].ID != real {
		t.Fatalf("placeholder should be gone: %+v", cl)
	}

	// Admin adds another client to the rule and removes the first.
	other, _ := s.ClientForIP("10.0.0.3")
	if err := s.PatchRule(id, nil, []string{other}, []string{real}); err != nil {
		t.Fatal(err)
	}
	rules, _ = s.Rules()
	if len(rules[0].Clients) != 1 || rules[0].Clients[0] != other {
		t.Errorf("clients=%v", rules[0].Clients)
	}
	if err := s.PatchRule(id, nil, []string{"nope"}, nil); err != ErrUnknownClient {
		t.Errorf("want ErrUnknownClient, got %v", err)
	}

	// Same pattern from a second client widens the same rule.
	if id2, _ := s.UpsertRule("ads.example.com", "deny", false, []string{real}); id2 != id {
		t.Error("same pattern+action must reuse the rule")
	}
	if err := s.DeleteClient(other); err != nil {
		t.Fatal(err)
	}
	rules, _ = s.Rules()
	if len(rules[0].Clients) != 1 || rules[0].Clients[0] != real {
		t.Errorf("deleted client must leave rules: %v", rules[0].Clients)
	}
}

func TestTokens(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, _, err := s.TouchClient("abcdef0123456789", "mac", "10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.IssueToken(id)
	if err != nil || len(tok) < 20 {
		t.Fatalf("issue: %q %v", tok, err)
	}
	if got, err := s.ClientByToken(tok); err != nil || got != id {
		t.Errorf("lookup: %q %v", got, err)
	}
	if _, err := s.ClientByToken("bc_wrong"); err == nil {
		t.Error("wrong token must not resolve")
	}
	tok2, _ := s.IssueToken(id) // a new token replaces the old one
	if _, err := s.ClientByToken(tok); err == nil {
		t.Error("old token must stop working")
	}
	if err := s.SetRevoked(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClientByToken(tok2); err == nil {
		t.Error("revoking must delete the token")
	}
	if rv, _ := s.IsRevoked(id); !rv {
		t.Error("revoked flag missing")
	}
	if _, err := s.IssueToken(id); err != nil {
		t.Fatal(err)
	}
	if rv, _ := s.IsRevoked(id); rv {
		t.Error("issuing a token must clear the revocation")
	}
	cl, _ := s.Clients()
	if len(cl) != 1 || !cl[0].Enrolled || cl[0].Revoked {
		t.Errorf("client flags: %+v", cl)
	}
}
