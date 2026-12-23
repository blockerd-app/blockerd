package blocklist

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

//go:embed catalog.json
var embeddedCatalogJSON []byte

// CategoryFeed describes one upstream feed belonging to a category, along with
// optional mirror URLs tried in order if the primary URL fails.
type CategoryFeed struct {
	URL     string   `json:"url"`
	Mirrors []string `json:"mirrors,omitempty"`
}

// CategoryDef is a curated blocking category (e.g. gambling, adult, malware).
type CategoryDef struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Group       string         `json:"group"`
	Icon        string         `json:"icon"`
	Feeds       []CategoryFeed `json:"feeds"`
}

// FeedURLs returns the canonical primary URLs for this category.
func (c CategoryDef) FeedURLs() []string {
	out := make([]string, 0, len(c.Feeds))
	for _, f := range c.Feeds {
		if f.URL != "" {
			out = append(out, f.URL)
		}
	}
	return out
}

// Catalog holds the ordered category definitions and fast lookup indices.
type Catalog struct {
	Categories []CategoryDef
	byID       map[string]CategoryDef
	mirrors    map[string][]string // primary URL -> fallback mirror URLs
}

// NewCatalog validates and indexes a slice of category definitions.
func NewCatalog(defs []CategoryDef) (*Catalog, error) {
	if err := ValidateCatalog(defs); err != nil {
		return nil, err
	}
	c := &Catalog{
		Categories: append([]CategoryDef(nil), defs...),
		byID:       make(map[string]CategoryDef, len(defs)),
		mirrors:    make(map[string][]string, len(defs)),
	}
	for _, d := range defs {
		c.byID[d.ID] = d
		for _, f := range d.Feeds {
			if len(f.Mirrors) > 0 {
				c.mirrors[f.URL] = append([]string(nil), f.Mirrors...)
			}
		}
	}
	return c, nil
}

// DefaultCatalog returns the built-in category catalog embedded in the binary.
func DefaultCatalog() *Catalog {
	var defs []CategoryDef
	if err := json.Unmarshal(embeddedCatalogJSON, &defs); err != nil {
		panic("blocklist: invalid embedded catalog.json: " + err.Error())
	}
	cat, err := NewCatalog(defs)
	if err != nil {
		panic("blocklist: invalid embedded catalog: " + err.Error())
	}
	return cat
}

// Get looks up a category by slug.
func (c *Catalog) Get(id string) (CategoryDef, bool) {
	if c == nil {
		return CategoryDef{}, false
	}
	d, ok := c.byID[id]
	return d, ok
}

// Mirrors returns any fallback mirror URLs configured for a feed's primary URL.
func (c *Catalog) Mirrors(primaryURL string) []string {
	if c == nil {
		return nil
	}
	return c.mirrors[primaryURL]
}

// LoadRemoteCatalog fetches and validates a remote catalog.json manifest,
// returning an error without altering the caller's existing catalog on failure.
func LoadRemoteCatalog(ctx context.Context, client *http.Client, rawURL string) (*Catalog, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid catalog URL %q", rawURL)
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var defs []CategoryDef
	if err := json.Unmarshal(body, &defs); err != nil {
		return nil, fmt.Errorf("parse catalog: %w", err)
	}
	return NewCatalog(defs)
}

// ValidateCatalog checks that every category has a unique valid slug, name,
// and at least one valid http(s) feed URL.
func ValidateCatalog(defs []CategoryDef) error {
	if len(defs) == 0 {
		return errors.New("catalog is empty")
	}
	seen := make(map[string]bool, len(defs))
	for _, d := range defs {
		if d.ID == "" || !validCategoryID(d.ID) {
			return fmt.Errorf("invalid category id %q", d.ID)
		}
		if seen[d.ID] {
			return fmt.Errorf("duplicate category id %q", d.ID)
		}
		seen[d.ID] = true
		if strings.TrimSpace(d.Name) == "" {
			return fmt.Errorf("category %q missing name", d.ID)
		}
		if len(d.Feeds) == 0 {
			return fmt.Errorf("category %q has no feeds", d.ID)
		}
		for _, f := range d.Feeds {
			if err := validateFeedURL(f.URL); err != nil {
				return fmt.Errorf("category %q feed: %w", d.ID, err)
			}
			for _, m := range f.Mirrors {
				if err := validateFeedURL(m); err != nil {
					return fmt.Errorf("category %q mirror: %w", d.ID, err)
				}
			}
		}
	}
	return nil
}

func validCategoryID(id string) bool {
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func validateFeedURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid URL %q", raw)
	}
	return nil
}
