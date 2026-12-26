package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

// maxGraphPlaces is core's cap on the elements of one array in the graph.
const maxGraphPlaces = 64

// siteGraphFilter adds containsPlace (the resources) and tourBookingPage to
// the business node of the site graph while dates are on. It only adds keys the
// node lacks, never sets an @id or @type, returns every node and never changes
// its input; any problem returns the graph as it came.
func siteGraphFilter(g sdk.SiteGraph) (out sdk.SiteGraph, err error) {
	defer func() {
		if recover() != nil {
			out, err = g, nil
		}
	}()
	idx := businessNode(g.Nodes)
	if idx < 0 {
		return g, nil
	}
	id, _ := g.Nodes[idx]["@id"].(string)
	base := id[:strings.LastIndex(id, "#")]
	origin := originOf(base)
	if origin == "" {
		return g, nil
	}
	s, err := publicSettings()
	if err != nil || !datesOn(s) {
		return g, nil
	}
	add := map[string]any{}
	if rs, err := publicResources(); err == nil && len(rs) > 0 {
		if len(rs) > maxGraphPlaces {
			rs = rs[:maxGraphPlaces]
		}
		places := make([]any, 0, len(rs))
		for _, r := range rs {
			p := map[string]any{"@type": "EventVenue", "name": r.Name}
			if r.URL != "" {
				p["url"] = origin + r.URL
			}
			if r.Capacity > 0 {
				p["maximumAttendeeCapacity"] = r.Capacity
			}
			places = append(places, p)
		}
		add["containsPlace"] = places
	}
	if s.Dates.TourPage != "" {
		add["tourBookingPage"] = origin + s.Dates.TourPage
	}
	node := make(map[string]any, len(g.Nodes[idx])+len(add))
	for k, v := range g.Nodes[idx] {
		node[k] = v
	}
	changed := false
	for k, v := range add {
		if _, exists := node[k]; !exists {
			node[k] = v
			changed = true
		}
	}
	if !changed {
		return g, nil
	}
	nodes := make([]map[string]any, len(g.Nodes))
	copy(nodes, g.Nodes)
	nodes[idx] = node
	g.Nodes = nodes
	return g, nil
}

// businessNode is the index of the organization node, else of the local
// business node (a site with one language names the business there); -1 when
// there is none.
func businessNode(nodes []map[string]any) int {
	lb := -1
	for i, n := range nodes {
		id, _ := n["@id"].(string)
		if !strings.Contains(id, "#") {
			continue
		}
		if strings.HasSuffix(id, "#organization") {
			return i
		}
		if lb < 0 && strings.Contains(id, "#localbusiness") {
			lb = i
		}
	}
	return lb
}
