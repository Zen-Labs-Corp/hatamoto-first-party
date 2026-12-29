package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// podcastFmt is the format of a stored item fragment: raising it rebuilds
// every fragment on the next reconcile.
const podcastFmt = 2

// podcastGuestMax caps the guests read per episode (one host call each).
const podcastGuestMax = 12

// podcastEntry is the part of an entry (entities.get) the feed reads.
type podcastEntry struct {
	ID          string         `json:"id"`
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Path        string         `json:"path"`
	URL         string         `json:"url"`
	PublishedAt string         `json:"published_at"`
	Version     int64          `json:"version"`
	Attributes  map[string]any `json:"attributes"`
}

// builtItem is one item fragment with what the store keeps beside it.
type builtItem struct {
	EntityID, GUID, Level, Title string
	Tiers                        []string
	Version                      int64
	Published                    time.Time
	XML                          string
	Problems                     []string
}

// mediaInfo is a media library item as media.list reports it.
type mediaInfo struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	FileSize  int64  `json:"file_size"`
	PublicURL string `json:"public_url"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

// mediaLookup finds library items by their public path and remembers the
// answers for one run.
type mediaLookup struct {
	cache   map[string]*mediaInfo
	private map[string]*mediaInfo // private item (no public_url) by the path asked for
	byID    map[string]*mediaInfo
	denied  bool
}

var errMediaDenied = errors.New("media access denied")

// find returns the library item whose public_url is path (or its absolute
// form), nil when there is none. Once the host refuses media.read, every
// further call returns errMediaDenied without asking again.
func (m *mediaLookup) find(p string) (*mediaInfo, error) {
	if m.denied {
		return nil, errMediaDenied
	}
	if it, ok := m.cache[p]; ok {
		return it, nil
	}
	if m.cache == nil {
		m.cache = map[string]*mediaInfo{}
	}
	want := urlPath(p)
	var res struct {
		Items []mediaInfo `json:"items"`
	}
	err := callHost(sdk.FnMediaList, map[string]any{"search": path.Base(want), "limit": 20}, &res)
	if err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrCapabilityDenied {
			m.denied = true
			return nil, errMediaDenied
		}
		m.cache[p] = nil
		return nil, err
	}
	var found, priv *mediaInfo
	privN := 0
	for i := range res.Items {
		it := &res.Items[i]
		switch {
		case it.PublicURL != "" && urlPath(it.PublicURL) == want:
			if found == nil {
				found = it
			}
		case it.PublicURL == "" && it.Filename == path.Base(want):
			priv = it
			privN++
		}
	}
	m.cache[p] = found
	if found == nil && privN == 1 { // a name two private files share names none
		if m.private == nil {
			m.private = map[string]*mediaInfo{}
		}
		m.private[p] = priv
	}
	return found, nil
}

// privateOf returns the private library item (no public_url) the last find of
// p met by file name, nil when there is none or the name is ambiguous.
func (m *mediaLookup) privateOf(p string) *mediaInfo { return m.private[p] }

// byMediaID returns the library item with that id, nil when the host does not
// know it or refuses it.
func (m *mediaLookup) byMediaID(id string) (*mediaInfo, error) {
	if m.denied {
		return nil, errMediaDenied
	}
	if it, ok := m.byID[id]; ok {
		return it, nil
	}
	if m.byID == nil {
		m.byID = map[string]*mediaInfo{}
	}
	var it mediaInfo
	if err := callHost(sdk.FnMediaGet, map[string]any{"id": id}, &it); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrCapabilityDenied {
			m.denied = true
			return nil, errMediaDenied
		}
		m.byID[id] = nil
		return nil, err
	}
	m.byID[id] = &it
	return &it, nil
}

// urlPath is the path of an absolute or relative URL.
func urlPath(s string) string {
	if u, err := url.Parse(s); err == nil {
		return u.Path
	}
	return s
}

// siteURL makes a site path absolute with origin; an absolute URL stays.
func siteURL(origin, s string) string {
	switch {
	case s == "":
		return ""
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		return s
	case strings.HasPrefix(s, "/") && origin != "":
		return origin + s
	}
	return s
}

// attrText reads a text attribute; numbers print without an exponent.
func attrText(a map[string]any, key string) string {
	switch v := a[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

func attrInt(a map[string]any, key string) int64 {
	switch v := a[key].(type) {
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}

// attrSeconds reads a duration: seconds, or [[h:]m:]s text.
func attrSeconds(a map[string]any, key string) int {
	if s, ok := a[key].(string); ok && strings.Contains(s, ":") {
		total := 0
		for _, part := range strings.Split(strings.TrimSpace(s), ":") {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 {
				return 0
			}
			total = total*60 + n
		}
		return total
	}
	return int(attrInt(a, key))
}

// siteOrHTTPURL reports whether s is empty, a path on this site or an http(s)
// URL with a host.
func siteOrHTTPURL(s string) bool {
	if s == "" || strings.HasPrefix(s, "/") && sitePathOrHTTPS(s) {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// bareFileName reports whether s is a file name alone: no directory, scheme
// or query.
func bareFileName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "/\\:?#% ") && s != "." && s != ".."
}

// ownAudio reports whether audio is a site path or an address on the site's
// own host: the only forms that may name a private file by file name.
func ownAudio(origin, audio string) bool {
	if strings.HasPrefix(audio, "/") {
		return !strings.HasPrefix(audio, "//")
	}
	a, err1 := url.Parse(audio)
	o, err2 := url.Parse(origin)
	return err1 == nil && err2 == nil && origin != "" && a.Host != "" && strings.EqualFold(a.Host, o.Host)
}

// enclosureURL is the enclosure address of an audio value: a private-media
// marker stays as it is.
func enclosureURL(origin, audio string) string {
	if strings.HasPrefix(audio, privateAudioPrefix) {
		return audio
	}
	return siteURL(origin, audio)
}

// buildItem maps an entry to its <item> fragment. origin is the site origin
// for absolute URLs ("" = unknown: relative paths stay and the item gets
// no_origin). The access level comes from the entry's access attribute; the
// caller never lets a fragment of another level than "public" into the feed.
// authorField names the attribute that becomes the item author ("" = none).
func buildItem(e podcastEntry, origin string, m *mediaLookup, authorField string) builtItem {
	raw, _ := json.Marshal(e.Attributes["access"])
	level, tiers := accessOf(raw)
	attrs := e.Attributes
	if attrs == nil {
		attrs = map[string]any{}
	}
	var extra []string
	audio := attrText(attrs, "audio")
	var private *mediaInfo // the audio is a private library item: see podcast_private_media.go
	if mediaIDRe.MatchString(audio) {
		if info, err := m.byMediaID(audio); err == nil && info != nil {
			if info.PublicURL != "" {
				audio = info.PublicURL
			} else {
				private, audio = info, privateAudioPrefix+info.ID
			}
		} else if errors.Is(err, errMediaDenied) {
			extra = append(extra, "no_media_access")
		}
	}
	if private == nil && bareFileName(audio) {
		// A bare file name names a private library file; nothing else.
		info, err := m.find(audio)
		if err == nil && info == nil {
			if private = m.privateOf(audio); private != nil {
				audio = privateAudioPrefix + private.ID
			}
		} else if errors.Is(err, errMediaDenied) {
			extra = append(extra, "no_media_access")
		}
	}
	if private == nil && !siteOrHTTPURL(audio) {
		audio = ""
		extra = append(extra, "bad_audio_url")
	}
	it := feedItem{
		GUID:          attrText(attrs, "guid"),
		Title:         e.Name,
		Link:          siteURL(origin, cmp.Or(e.URL, e.Path)),
		Enclosure:     enclosureURL(origin, audio),
		Type:          attrText(attrs, "audio_type"),
		Length:        attrInt(attrs, "audio_bytes"),
		Image:         siteURL(origin, attrText(attrs, "featured_image")),
		Notes:         attrText(attrs, "content"),
		Season:        attrText(attrs, "season"),
		Episode:       attrText(attrs, "episode_number"),
		EpisodeType:   attrText(attrs, "episode_type"),
		Duration:      attrSeconds(attrs, "duration"),
		HasTranscript: attrText(attrs, "transcript") != "",
	}
	it.Explicit, _ = attrs["explicit"].(bool)
	if authorField != "" {
		it.Author = truncRunes(attrText(attrs, authorField), 255)
	}
	if it.GUID == "" {
		it.GUID = "urn:uuid:" + e.ID
	}
	if t, err := time.Parse(time.RFC3339, e.PublishedAt); err == nil {
		it.Published = t
	}
	if origin == "" {
		extra = append(extra, "no_origin")
	}
	if private == nil && it.Enclosure != "" && (it.Length <= 0 || it.Type == "") && ownAudio(origin, audio) {
		// A file in a private folder has no public address: the entry names it
		// by file name (a site path or an address on this site, never another
		// host), and the private feed signs it. One lookup also fills size and type.
		if info, err := m.find(audio); err == nil && info == nil {
			if private = m.privateOf(audio); private != nil {
				it.Enclosure = privateAudioPrefix + private.ID
			}
		}
	}
	if private != nil && level == "public" {
		// The public feed drops the enclosure of a marked episode.
		extra = append(extra, "private_audio")
	}
	if private != nil {
		if it.Length <= 0 {
			it.Length = private.FileSize
		}
		if it.Type == "" {
			it.Type = private.MimeType
		}
	} else if it.Enclosure != "" && (it.Length <= 0 || it.Type == "") {
		info, err := m.find(audio)
		switch {
		case errors.Is(err, errMediaDenied):
			extra = append(extra, "no_media_access")
		case err == nil && info != nil:
			if it.Length <= 0 {
				it.Length = info.FileSize
			}
			if it.Type == "" {
				it.Type = info.MimeType
			}
		}
	}
	it.Persons = podcastGuests(attrs["guests"], origin)
	var b strings.Builder
	problems := append(extra, writeItem(&b, it)...)
	return builtItem{
		EntityID: e.ID, GUID: it.GUID, Level: level, Title: e.Name, Tiers: tiers,
		Version: e.Version, Published: it.Published, XML: b.String(), Problems: problems,
	}
}

// podcastGuests resolves the guests attribute (entry ids or slugs, or objects
// holding one) to the published guest entries, at most podcastGuestMax.
func podcastGuests(v any, origin string) []feedPerson {
	list, _ := v.([]any)
	var out []feedPerson
	for _, g := range list {
		if len(out) >= podcastGuestMax {
			break
		}
		ref := ""
		switch x := g.(type) {
		case string:
			ref = x
		case map[string]any:
			ref = cmp.Or(attrText(x, "id"), attrText(x, "slug"))
		}
		if ref == "" {
			continue
		}
		var ge podcastEntry
		err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ref}, &ge)
		if err != nil {
			var he *sdk.HostError
			if !errors.As(err, &he) || he.Code != sdk.ErrNotFound {
				continue
			}
			err = callHost(sdk.FnEntitiesGet, map[string]any{"slug": ref, "schema_slug": "guest", "parent_id": nil}, &ge)
		}
		if err != nil || ge.Status != "published" || ge.Name == "" {
			continue
		}
		out = append(out, feedPerson{
			Name: ge.Name,
			Href: siteURL(origin, cmp.Or(ge.URL, ge.Path)),
			Img:  siteURL(origin, attrText(ge.Attributes, "featured_image")),
		})
	}
	return out
}
