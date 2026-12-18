package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderHead, mapHead) }

const (
	assetBase = "/p/listings/assets/"
	assetVer  = "?v=0.6.0" // bump with the plugin.json version
)

// mapHead adds the map tags to the head of a page that shows a map: an entry
// page of a configured type, or a page that holds a listing_map section (kept
// in lst_map_pages by searchPage), and post.js to the page of the post form.
// It is fail-open and has no side effect: core may run it more than once per
// render.
func mapHead(h sdk.HeadContext) (out sdk.HeadContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = h, nil
		}
	}()
	if h.EntityID == "" {
		return h, nil
	}
	extra := mapHeadTags(h)
	if isPostPage(h.Path) {
		extra = append(extra, postTag())
	}
	if len(extra) == 0 {
		return h, nil
	}
	tags := make([]sdk.HeadTag, 0, len(h.Tags)+len(extra))
	tags = append(tags, h.Tags...)
	h.Tags = append(tags, extra...)
	return h, nil
}

// mapHeadTags is the map tags of the page, or nil when it shows no map.
func mapHeadTags(h sdk.HeadContext) []sdk.HeadTag {
	s := loadSettings()
	if s.TileURL == "" {
		return nil
	}
	cluster := false
	if !s.accepts(h.SchemaSlug) {
		var on bool
		if dbJSON("SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_map_pages WHERE entity_id = $1))", &on, h.EntityID) != nil || !on {
			return nil
		}
		cluster = true
	}
	return mapTags(s, cluster)
}

// mapTags lists the tags of a map page, in load order: styles, the two meta
// tags map.js reads, then the scripts. cluster adds markercluster.
func mapTags(s settings, cluster bool) []sdk.HeadTag {
	css := func(name string) sdk.HeadTag {
		return sdk.HeadTag{Kind: "link", Attrs: map[string]string{"rel": "stylesheet", "href": assetBase + name + assetVer}}
	}
	js := func(name string) sdk.HeadTag {
		return sdk.HeadTag{Kind: "script-src", Attrs: map[string]string{"src": assetBase + name + assetVer}}
	}
	meta := func(name, content string) sdk.HeadTag {
		return sdk.HeadTag{Kind: "meta", Attrs: map[string]string{"name": name, "content": content}}
	}
	tags := []sdk.HeadTag{css("leaflet/leaflet.css")}
	if cluster {
		tags = append(tags, css("leaflet/markercluster/MarkerCluster.css"), css("leaflet/markercluster/MarkerCluster.Default.css"))
	}
	tags = append(tags, css("map.css"), meta("lst-map-tiles", s.TileURL), meta("lst-map-credit", s.credit()), js("leaflet/leaflet.js"))
	if cluster {
		tags = append(tags, js("leaflet/markercluster/leaflet.markercluster.js"))
	}
	return append(tags, js("map.js"))
}
