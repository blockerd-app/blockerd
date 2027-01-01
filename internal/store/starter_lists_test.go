package store

import (
	"testing"
)

func TestStarterListsSeededDisabledAndDeletable(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	lists, err := s.UserLists()
	if err != nil {
		t.Fatalf("UserLists: %v", err)
	}
	if len(lists) != 1+len(StarterLists) {
		t.Fatalf("got %d user lists, want %d", len(lists), 1+len(StarterLists))
	}

	byURL := map[string]List{}
	for _, l := range lists {
		byURL[l.URL] = l
	}

	def, ok := byURL[DefaultList]
	if !ok || !def.Enabled {
		t.Fatalf("expected DefaultList (%s) to be enabled by default, got %+v", DefaultList, def)
	}

	for _, u := range StarterLists {
		l, ok := byURL[u]
		if !ok {
			t.Fatalf("expected starter list %s to be seeded", u)
		}
		if l.Enabled {
			t.Fatalf("expected starter list %s to be disabled by default", u)
		}
	}

	// Delete the first starter list and reopen — it must NOT be re-added.
	deletedURL := StarterLists[0]
	if err := s.DeleteList(byURL[deletedURL].ID); err != nil {
		t.Fatalf("DeleteList: %v", err)
	}
	_ = s.Close()

	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer s2.Close()

	lists2, err := s2.UserLists()
	if err != nil {
		t.Fatalf("UserLists after reopen: %v", err)
	}
	if len(lists2) != len(StarterLists) {
		t.Fatalf("after deleting 1 starter list and reopening, got %d lists, want %d", len(lists2), len(StarterLists))
	}
	for _, l := range lists2 {
		if l.URL == deletedURL {
			t.Fatalf("deleted starter list %s was unexpectedly re-seeded on reopen", deletedURL)
		}
	}
}
