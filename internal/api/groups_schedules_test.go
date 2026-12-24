package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/blockerd-app/blockerd/internal/blocklist"
	"github.com/blockerd-app/blockerd/internal/dns"
	"github.com/blockerd-app/blockerd/internal/store"
)

func TestScheduleIsActiveAt_OvernightAndSameDay(t *testing.T) {
	loc := time.UTC
	bedtime := store.Schedule{
		Name:      "School Night Bedtime",
		Enabled:   true,
		Days:      []int{0, 1, 2, 3, 4}, // Sun..Thu
		StartTime: "21:00",
		EndTime:   "07:00",
		Action:    "block_all",
		Global:    true,
	}

	// 2026-12-21 is Monday
	cases := []struct {
		name string
		ts   time.Time
		want bool
	}{
		{"Monday 20:59 (before start)", time.Date(2026, 12, 21, 20, 59, 0, 0, loc), false},
		{"Monday 21:00 (exact start)", time.Date(2026, 12, 21, 21, 0, 0, 0, loc), true},
		{"Monday 23:30 (late night)", time.Date(2026, 12, 21, 23, 30, 0, 0, loc), true},
		{"Friday 06:30 (Thu night wrap)", time.Date(2026, 12, 25, 6, 30, 0, 0, loc), true},
		{"Friday 07:00 (exact end)", time.Date(2026, 12, 25, 7, 0, 0, 0, loc), false},
		{"Friday 22:00 (Fri not in days)", time.Date(2026, 12, 25, 22, 0, 0, 0, loc), false},
		{"Saturday 06:30 (Fri not in days)", time.Date(2026, 12, 26, 6, 30, 0, 0, loc), false},
		{"Sunday 21:30 (Sun in days)", time.Date(2026, 12, 27, 21, 30, 0, 0, loc), true},
	}
	for _, tc := range cases {
		if got := bedtime.IsActiveAt(tc.ts); got != tc.want {
			t.Errorf("%s: IsActiveAt(%v) = %v, want %v", tc.name, tc.ts, got, tc.want)
		}
	}

	focus := store.Schedule{
		Name:      "Work Focus",
		Enabled:   true,
		Days:      []int{1, 2, 3, 4, 5}, // Mon..Fri
		StartTime: "09:00",
		EndTime:   "17:00",
		Action:    "block_domains",
		Global:    true,
	}
	if !focus.IsActiveAt(time.Date(2026, 12, 21, 14, 0, 0, 0, loc)) {
		t.Fatal("Monday 14:00 should be active for Focus Mode")
	}
	if focus.IsActiveAt(time.Date(2026, 12, 21, 17, 0, 0, 0, loc)) {
		t.Fatal("Monday 17:00 should be inactive for Focus Mode")
	}
	if focus.IsActiveAt(time.Date(2026, 12, 26, 14, 0, 0, 0, loc)) {
		t.Fatal("Saturday 14:00 should be inactive for Focus Mode")
	}
}

func TestGroupsAndSchedules_MatcherAPIAndDebugger(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := store.OpenGravity(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { time.Sleep(50 * time.Millisecond); g.Close(); st.Close() })

	ls, _ := st.Lists()
	for _, l := range ls {
		_ = st.DeleteList(l.ID)
	}

	// Deterministic clock: Monday 2026-12-21 15:00 UTC
	clock := time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
	fakeClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := "gaming-site.example\n"
		if strings.Contains(r.URL.String(), "social") {
			body = "social-app.example\n"
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	m := blocklist.NewMatcher(g)
	mgr := &blocklist.Manager{
		Store:   st,
		Gravity: g,
		Matcher: m,
		Dir:     dir,
		Client:  fakeClient,
		Now:     func() time.Time { return clock },
		Catalog: &blocklist.Catalog{
			Categories: []blocklist.CategoryDef{
				{ID: "gaming", Name: "Gaming", Feeds: []blocklist.CategoryFeed{{URL: "https://cat.example/gaming.txt"}}},
				{ID: "social", Name: "Social Media", Feeds: []blocklist.CategoryFeed{{URL: "https://cat.example/social.txt"}}},
			},
		},
	}
	cache := dns.NewCache(100)
	flushes := 0
	mgr.OnRefresh = func() {
		flushes++
		cache.Flush()
	}

	s := &Server{
		Store:      st,
		Matcher:    m,
		Mgr:        mgr,
		Cache:      cache,
		Hub:        NewHub(),
		UI:         fstest.MapFS{"index.html": {Data: []byte("x")}},
		Token:      adminTok,
		Name:       "policy-test",
		Mode:       "server",
		DNSPort:    53,
		EnrollMode: "auto",
	}
	h := s.Handler()

	// Create two clients: kid (in Kids group) and adult (not in Kids group).
	kid, err := st.CreateClient("Kids iPad", []string{"10.0.2.50"})
	if err != nil {
		t.Fatal(err)
	}
	adult, err := st.CreateClient("Parents Mac", []string{"10.0.2.51"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Create "Kids" group with always-on "gaming" category via POST /api/groups.
	grpPayload, _ := json.Marshal(store.ClientGroup{
		Name:        "Kids",
		Color:       "amber",
		Description: "Kids tablets & consoles",
		Clients:     []string{kid.ID},
		Categories:  []string{"gaming"},
	})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8553/api/groups", bytes.NewReader(grpPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/groups = %d: %s", rec.Code, rec.Body.String())
	}
	var kidsGroup store.ClientGroup
	if err := json.Unmarshal(rec.Body.Bytes(), &kidsGroup); err != nil {
		t.Fatal(err)
	}

	// Wait synchronously via Refresh so gravity & matcher reflect the new group immediately.
	if err := mgr.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	if !m.Check("gaming-site.example", "10.0.2.50") {
		t.Fatal("Kids iPad should be blocked on gaming-site.example via Kids group")
	}
	if m.Check("gaming-site.example", "10.0.2.51") {
		t.Fatal("Parents Mac should NOT be blocked on gaming-site.example")
	}

	// Domain Debugger should attribute the block to Group: Kids.
	dbgGrp := callDebug(t, h, "domain=gaming-site.example&client="+url.QueryEscape(kid.ID))
	if dbgGrp.Verdict != "blocked" || dbgGrp.DecidedBy != "category" {
		t.Fatalf("debug group verdict=%q decided_by=%q, want blocked/category", dbgGrp.Verdict, dbgGrp.DecidedBy)
	}

	// 2. Create Kids Bedtime schedule (block_all 21:00 -> 07:00 Sun-Thu) via POST /api/schedules.
	schedPayload, _ := json.Marshal(store.Schedule{
		Name:      "Kids Bedtime",
		Enabled:   true,
		Days:      []int{0, 1, 2, 3, 4},
		StartTime: "21:00",
		EndTime:   "07:00",
		GroupIDs:  []string{kidsGroup.ID},
		Action:    "block_all",
	})
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8553/api/schedules", bytes.NewReader(schedPayload))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/schedules = %d: %s", rec.Code, rec.Body.String())
	}
	if err := mgr.Refresh(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	// At 15:00 (outside bedtime), apple.com is allowed for Kids iPad.
	if m.Check("apple.com", "10.0.2.50") {
		t.Fatal("apple.com should be allowed at 15:00 before bedtime")
	}

	// Add an allow rule for school.example so we verify Allow rules still win during bedtime.
	if _, err := st.UpsertRule("school.example", "allow", false, []string{kid.ID}); err != nil {
		t.Fatal(err)
	}

	// Advance clock to 21:30 Monday -> TickSchedules should detect transition & flush cache!
	prevFlushes := flushes
	clock = time.Date(2026, 12, 21, 21, 30, 0, 0, time.UTC)
	if !mgr.TickSchedules(context.Background()) {
		t.Fatal("TickSchedules should return true when Bedtime activates")
	}
	if flushes <= prevFlushes {
		t.Fatal("expected OnRefresh/cache flush on schedule activation")
	}

	if !m.Check("apple.com", "10.0.2.50") {
		t.Fatal("apple.com should be blocked for Kids iPad during Bedtime (block_all)")
	}
	if m.Check("apple.com", "10.0.2.51") {
		t.Fatal("Parents Mac should NOT be affected by Kids Bedtime")
	}
	if m.Check("school.example", "10.0.2.50") {
		t.Fatal("custom Allow rule should still override Bedtime block_all")
	}

	// Domain Debugger should report blocked by active schedule.
	dbgBed := callDebug(t, h, "domain=apple.com&client="+url.QueryEscape(kid.ID))
	if dbgBed.Verdict != "blocked" || dbgBed.DecidedBy != "schedule" {
		t.Fatalf("debug bedtime verdict=%q decided_by=%q, want blocked/schedule", dbgBed.Verdict, dbgBed.DecidedBy)
	}

	// Advance clock to Tuesday 07:05 -> Bedtime ends automatically!
	clock = time.Date(2026, 12, 22, 7, 5, 0, 0, time.UTC)
	if !mgr.TickSchedules(context.Background()) {
		t.Fatal("TickSchedules should return true when Bedtime deactivates")
	}
	if m.Check("apple.com", "10.0.2.50") {
		t.Fatal("apple.com should be allowed again after 07:00")
	}
	_ = adult
}
