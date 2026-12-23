package store

import "testing"

func TestGravityHasIn(t *testing.T) {
	g, err := OpenGravity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	if err := g.Replace(1, map[string]struct{}{"ads.example.com": {}}); err != nil {
		t.Fatal(err)
	}
	if err := g.Replace(2, map[string]struct{}{"casino.example.com": {}}); err != nil {
		t.Fatal(err)
	}

	if !g.HasIn([]string{"sub.ads.example.com", "ads.example.com"}, []int64{1}) {
		t.Error("expected list 1 to match ads.example.com")
	}
	if g.HasIn([]string{"casino.example.com"}, []int64{1}) {
		t.Error("list 1 must not match list 2 domains")
	}
	if !g.HasIn([]string{"casino.example.com"}, []int64{1, 2}) {
		t.Error("lists [1,2] should match casino.example.com")
	}
	if g.HasIn([]string{"ads.example.com"}, nil) {
		t.Error("empty listIDs must return false")
	}
}

func TestCategoryStoreLifecycleAndExport(t *testing.T) {
	a, b := openStore(t), openStore(t)

	kids, err := a.ClientForIP("10.0.0.50")
	if err != nil {
		t.Fatal(err)
	}
	_ = a.RenameClient(kids, "kids-ipad")

	feeds := []string{"https://example.com/gambling.txt"}
	if err := a.SetCategory("gambling", feeds, true, false, []string{kids}); err != nil {
		t.Fatal(err)
	}

	// Category feeds must be excluded from UserLists() but present in Lists().
	userLists, err := a.UserLists()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range userLists {
		if l.Category != "" {
			t.Errorf("UserLists leaked category list: %+v", l)
		}
	}
	allLists, err := a.Lists()
	if err != nil {
		t.Fatal(err)
	}
	var catListID int64
	for _, l := range allLists {
		if l.Category == "gambling" {
			catListID = l.ID
		}
	}
	if catListID == 0 {
		t.Fatal("expected gambling feed row in Lists()")
	}

	// Update feed metadata and verify CategoryStates aggregates it.
	if err := a.UpdateListResultWithMeta(catListID, 420, "", `"etag-1"`, "Mon, 01 Jan 2026 00:00:00 GMT"); err != nil {
		t.Fatal(err)
	}
	states, err := a.CategoryStates()
	if err != nil {
		t.Fatal(err)
	}
	st := states["gambling"]
	if st == nil || !st.Enabled || st.Global || len(st.Clients) != 1 || st.Clients[0] != kids || st.Count != 420 {
		t.Fatalf("unexpected category state: %+v", st)
	}

	// Export from A and import into B preserves category + referenced client.
	ex, err := a.Export(true, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ex.Categories) != 1 || ex.Categories[0].ID != "gambling" || ex.Categories[0].Global {
		t.Fatalf("unexpected exported categories: %+v", ex.Categories)
	}
	if len(ex.Clients) != 1 || ex.Clients[0].Name != "kids-ipad" {
		t.Fatalf("expected referenced client in export: %+v", ex.Clients)
	}
	if _, err := b.Import(ex, false, norm); err != nil {
		t.Fatal(err)
	}
	bStates, err := b.CategoryStates()
	if err != nil {
		t.Fatal(err)
	}
	bst := bStates["gambling"]
	if bst == nil || !bst.Enabled || bst.Global || len(bst.Clients) != 1 {
		t.Fatalf("imported category state wrong: %+v", bst)
	}

	// Deleting a client cleans up category_clients.
	if err := a.DeleteClient(kids); err != nil {
		t.Fatal(err)
	}
	statesAfterDel, _ := a.CategoryStates()
	if len(statesAfterDel["gambling"].Clients) != 0 {
		t.Errorf("expected client removed from category_clients, got %v", statesAfterDel["gambling"].Clients)
	}
}
