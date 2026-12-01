package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// External service-list catalogs («Мои списки» and the Tachyon slot).
//
// A catalog is a lists.json document served over HTTP: either a JSON array
// of entries or an object with a "lists" array. One entry names a service
// and points at plain-text domain (and optionally subnet) lists — the same
// shape the built-in itdoginfo catalog has in code. Parsed entries are
// cached in state/routing_lists.json and behave exactly like built-in
// services everywhere (sections, Steer, Mixomo presets, route explain).

func catalogItemsPath() string { return app.P("state", "routing_lists.json") }

func loadCatalogItems() []ListItem {
	var items []ListItem
	b, _ := os.ReadFile(catalogItemsPath())
	_ = json.Unmarshal(b, &items)
	return items
}

func saveCatalogItems(items []ListItem) error {
	b, _ := json.MarshalIndent(items, "", " ")
	return app.WriteFileAtomic(catalogItemsPath(), b)
}

func catalogTitle(id string) string {
	if id == TachyonCatalogID {
		return "Tachyon Lists"
	}
	for _, cat := range Load().Catalogs {
		if cat.ID == id {
			return cat.Title
		}
	}
	return id
}

var slugRx = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = slugRx.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "_")
	return strings.Trim(s, "_")
}

// itemID namespaces a catalog entry so it can never shadow a built-in
// service id (itdoginfo ids are bare words; catalog ids carry a prefix).
func itemID(source, raw string) string {
	raw = slug(raw)
	if raw == "" {
		raw = "list"
	}
	switch source {
	case TachyonCatalogID:
		return "tach_" + raw
	default:
		return "u_" + slug(source) + "_" + raw
	}
}

type listsJSONEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Domains string `json:"domains"`
	Link    string `json:"link"`
	Subnets string `json:"subnets"`
	IP      string `json:"ip"`
	IPURL   string `json:"ip_url"`
}

func (e listsJSONEntry) title() string {
	if strings.TrimSpace(e.Title) != "" {
		return strings.TrimSpace(e.Title)
	}
	return strings.TrimSpace(e.Name)
}

func (e listsJSONEntry) domainsURL() string {
	for _, u := range []string{e.URL, e.Domains, e.Link} {
		if strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	return ""
}

func (e listsJSONEntry) subnetsURL() string {
	for _, u := range []string{e.Subnets, e.IP, e.IPURL} {
		if strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	return ""
}

// parseListsJSON accepts both shapes of a lists.json catalog.
func parseListsJSON(data []byte, source string) ([]ListItem, error) {
	var entries []listsJSONEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		var wrap struct {
			Lists    []listsJSONEntry `json:"lists"`
			Items    []listsJSONEntry `json:"items"`
			Services []listsJSONEntry `json:"services"`
		}
		if err2 := json.Unmarshal(data, &wrap); err2 != nil {
			return nil, fmt.Errorf("каталог не похож на lists.json: %v", err)
		}
		entries = wrap.Lists
		if len(entries) == 0 {
			entries = wrap.Items
		}
		if len(entries) == 0 {
			entries = wrap.Services
		}
	}
	var out []ListItem
	seen := map[string]bool{}
	for _, e := range entries {
		du := e.domainsURL()
		if du == "" || e.title() == "" {
			continue
		}
		raw := e.ID
		if raw == "" {
			raw = e.title()
		}
		id := itemID(source, raw)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ListItem{ID: id, Title: e.title(), Domains: du, Subnets: e.subnetsURL(), Source: source})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("в каталоге не нашлось ни одного списка (нужны записи с названием и ссылкой)")
	}
	return out, nil
}

// FetchCatalogs downloads every enabled catalog and replaces its cached
// entries. A failed catalog keeps its previous entries.
func FetchCatalogs(ctx context.Context, say func(string, ...any)) error {
	c := Load()
	items := loadCatalogItems()
	var failed []string
	changed := false
	for _, cat := range c.Catalogs {
		if !cat.Enabled {
			continue
		}
		if strings.TrimSpace(cat.URL) == "" {
			failed = append(failed, cat.Title+" (не задан адрес каталога)")
			continue
		}
		if say != nil {
			say("   · каталог %s", cat.Title)
		}
		t, err := app.FetchText(ctx, cat.URL, 40*time.Second)
		if err != nil {
			failed = append(failed, cat.Title)
			continue
		}
		parsed, err := parseListsJSON([]byte(t), cat.ID)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", cat.Title, err))
			continue
		}
		var kept []ListItem
		for _, it := range items {
			if it.Source != cat.ID {
				kept = append(kept, it)
			}
		}
		items = append(kept, parsed...)
		changed = true
	}
	// drop entries of catalogs that were removed or disabled
	alive := map[string]bool{}
	for _, cat := range c.Catalogs {
		if cat.Enabled {
			alive[cat.ID] = true
		}
	}
	var pruned []ListItem
	for _, it := range items {
		if alive[it.Source] {
			pruned = append(pruned, it)
		}
	}
	if changed || len(pruned) != len(items) {
		items = pruned
		if err := saveCatalogItems(items); err != nil {
			return err
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("не удалось обновить каталоги: %s", strings.Join(failed, ", "))
	}
	return nil
}

// CatalogsInfo is what the panel shows about list sources.
type CatalogsInfo struct {
	Catalogs []CatalogInfo `json:"catalogs"`
	Total    int           `json:"total"`
}

type CatalogInfo struct {
	Catalog
	Loaded int `json:"loaded"`
}

func CatalogsInfoGet() CatalogsInfo {
	c := Load()
	items := loadCatalogItems()
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Source]++
	}
	info := CatalogsInfo{Total: len(Services) + len(items)}
	info.Catalogs = append(info.Catalogs, CatalogInfo{
		Catalog: Catalog{ID: "itdoginfo", Title: "itdoginfo (встроенный)", Enabled: true},
		Loaded:  len(Services),
	})
	for _, cat := range c.Catalogs {
		info.Catalogs = append(info.Catalogs, CatalogInfo{Catalog: cat, Loaded: counts[cat.ID]})
	}
	return info
}

// SetCatalogs replaces the user catalog list (the Tachyon slot keeps its ID),
// refreshes catalog contents and reapplies the engine.
func SetCatalogs(ctx context.Context, cats []Catalog, say func(string, ...any)) error {
	var out []Catalog
	usedIDs := map[string]bool{TachyonCatalogID: true, "itdoginfo": true}
	next := 1
	for _, cat := range cats {
		cat.Title = strings.TrimSpace(cat.Title)
		cat.URL = strings.TrimSpace(cat.URL)
		if cat.ID == TachyonCatalogID {
			if cat.Title == "" {
				cat.Title = "Tachyon Lists"
			}
			out = append(out, cat)
			continue
		}
		if cat.Title == "" && cat.URL == "" {
			continue
		}
		if cat.URL != "" && !regexp.MustCompile(`^https?://[^ \t/]+`).MatchString(cat.URL) {
			return fmt.Errorf("каталог «%s»: адрес должен начинаться с http(s)://", cat.Title)
		}
		if cat.ID == "" || usedIDs[cat.ID] {
			for {
				id := fmt.Sprintf("c%d", next)
				next++
				if !usedIDs[id] {
					cat.ID = id
					break
				}
			}
		}
		usedIDs[cat.ID] = true
		if cat.Title == "" {
			cat.Title = cat.ID
		}
		out = append(out, cat)
	}
	hasTach := false
	for _, cat := range out {
		if cat.ID == TachyonCatalogID {
			hasTach = true
		}
	}
	if !hasTach {
		out = append([]Catalog{{ID: TachyonCatalogID, Title: "Tachyon Lists", Enabled: false}}, out...)
	}
	mu.Lock()
	c := Load()
	c.Catalogs = out
	err := save(c)
	mu.Unlock()
	if err != nil {
		return err
	}
	if ferr := FetchCatalogs(ctx, say); ferr != nil && say != nil {
		say("!! %v", ferr)
	}
	return apply(ctx, Load(), say)
}

// RebuildLists is the panel's «Пересобрать списки»: catalogs first, then
// every list file, then a restart (router: do_fk_lists rebuild, 5.087).
// UpdateLists(force) already refreshes the catalogs before the lists.
func RebuildLists(ctx context.Context, say func(string, ...any)) error {
	if err := UpdateLists(ctx, say, true); err != nil {
		return err
	}
	return Restart()
}
