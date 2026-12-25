package main

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// resource is one bookable entry of the resource_type content type.
type resource struct {
	Slug      string   `json:"slug"`
	EntryID   string   `json:"entry_id"`
	Name      string   `json:"name"`
	URL       string   `json:"url"`
	Capacity  int      `json:"capacity"`
	Exclusive bool     `json:"exclusive"`
	Covers    []string `json:"covers"`
}

// resourcesMaxAge is how old resources_cache may get before maintain refreshes it.
const resourcesMaxAge = time.Hour

// listResourceEntries reads the published entries of resource_type. Capacity
// and the exclusive tick come from the attributes the settings name; covers
// are not resolved yet (see resolveCovers). Entries with an unusable slug are skipped.
func listResourceEntries(s settings) ([]resource, error) {
	var out []resource
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < maxAreaPages; page++ {
		args := map[string]any{"schema_slug": s.Dates.ResourceType, "status": "published", "limit": areaPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items []struct {
				ID         string                     `json:"id"`
				Slug       string                     `json:"slug"`
				Name       string                     `json:"name"`
				Status     string                     `json:"status"`
				Path       string                     `json:"path"`
				Attributes map[string]json.RawMessage `json:"attributes"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, it := range res.Items {
			if it.Status != "published" || !resourceSlugRe.MatchString(it.Slug) || seen[it.Slug] {
				continue
			}
			seen[it.Slug] = true
			r := resource{Slug: it.Slug, EntryID: it.ID, Name: capRunes(it.Name, 200), URL: it.Path, Covers: []string{}}
			if r.Name == "" {
				r.Name = it.Slug
			}
			var capacity float64
			if json.Unmarshal(it.Attributes[s.Dates.CapacityField], &capacity) == nil && capacity >= 1 && capacity <= 1000000 {
				r.Capacity = int(capacity)
			}
			var exclusive bool
			if json.Unmarshal(it.Attributes[s.Dates.ExclusiveField], &exclusive) == nil {
				r.Exclusive = exclusive
			}
			out = append(out, r)
		}
		cursor = res.NextCursor
		if cursor == "" {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

// matchResource finds the resource whose slug or name equals text, case-insensitive.
func matchResource(rs []resource, text string) (resource, bool) {
	text = strings.TrimSpace(text)
	for _, r := range rs {
		if strings.EqualFold(r.Slug, text) || strings.EqualFold(r.Name, text) {
			return r, true
		}
	}
	return resource{}, false
}

// resourcesToMatch returns the resources to match typed space text against,
// or nil when dates are off or any read fails (fail open: the admin then
// shows the text as typed).
func resourcesToMatch() []resource {
	s, err := loadSettings()
	if err != nil || !datesOn(s) {
		return nil
	}
	rs, err := ensureResources(s)
	if err != nil {
		return nil
	}
	return rs
}

// resolveCovers sets what each resource takes with it on a date. A slug in the
// covers setting uses that list; otherwise an exclusive resource covers every
// other resource and the rest cover nothing. Unknown slugs are dropped and a
// resource never covers itself.
func resolveCovers(rs []resource, covers map[string][]string) []resource {
	known := map[string]bool{}
	for _, r := range rs {
		known[r.Slug] = true
	}
	out := make([]resource, len(rs))
	for i, r := range rs {
		r.Covers = []string{}
		if list, ok := covers[r.Slug]; ok {
			seen := map[string]bool{r.Slug: true}
			for _, c := range list {
				if known[c] && !seen[c] {
					seen[c] = true
					r.Covers = append(r.Covers, c)
				}
			}
		} else if r.Exclusive {
			for _, o := range rs {
				if o.Slug != r.Slug {
					r.Covers = append(r.Covers, o.Slug)
				}
			}
		}
		sort.Strings(r.Covers)
		out[i] = r
	}
	return out
}

const refreshResourcesSQL = `WITH src AS (
  SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(slug text, entry_id text, name text, url text, capacity int, exclusive boolean, covers jsonb)),
del AS (DELETE FROM resources_cache WHERE slug NOT IN (SELECT slug FROM src))
INSERT INTO resources_cache (slug, entry_id, name, url, capacity, exclusive, covers, refreshed_at)
SELECT slug, entry_id, name, url, capacity, exclusive, covers, $2::timestamptz FROM src
ON CONFLICT (slug) DO UPDATE SET entry_id = EXCLUDED.entry_id, name = EXCLUDED.name, url = EXCLUDED.url,
  capacity = EXCLUDED.capacity, exclusive = EXCLUDED.exclusive, covers = EXCLUDED.covers, refreshed_at = EXCLUDED.refreshed_at`

// refreshResources rewrites resources_cache from the entries. It does nothing
// while dates are off and never touches dates rows.
func refreshResources(s settings) error {
	if !datesOn(s) {
		return nil
	}
	rs, err := listResourceEntries(s)
	if err != nil {
		return err
	}
	rs = resolveCovers(rs, s.Dates.Covers)
	if rs == nil {
		rs = []resource{}
	}
	return dbExec(refreshResourcesSQL, rs, now().UTC().Format(time.RFC3339Nano))
}

const loadResourcesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('slug', slug, 'entry_id', entry_id, 'name', name, 'url', url,
  'capacity', capacity, 'exclusive', exclusive, 'covers', covers) ORDER BY slug), '[]'::jsonb) FROM resources_cache`

// loadResources reads resources_cache, ordered by slug.
func loadResources() ([]resource, error) {
	var rs []resource
	if err := dbJSON(loadResourcesSQL, &rs); err != nil {
		return nil, err
	}
	return rs, nil
}

const resourcesRefreshedSQL = `SELECT jsonb_build_object('at', max(refreshed_at)) FROM resources_cache`

// resourcesStale reports whether the cache is empty or older than an hour at
// at. A read error counts as stale, so the caller tries to refresh.
func resourcesStale(at time.Time) bool {
	var got struct {
		At *time.Time `json:"at"`
	}
	if err := dbJSON(resourcesRefreshedSQL, &got); err != nil || got.At == nil {
		return true
	}
	return at.Sub(*got.At) > resourcesMaxAge
}

// ensureResources reads the cache and refreshes it first when it is empty or
// stale, for admin screens that must name the current resources.
func ensureResources(s settings) ([]resource, error) {
	if resourcesStale(now()) {
		if err := refreshResources(s); err != nil {
			logf("warn", "resources refresh failed")
		}
	}
	return loadResources()
}
