package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderSiteGraph, extendGraph) }

const maxCatalogue = 50

const catalogueSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', service_id, 'name', name, 'from', price_from_cents,
  'bookable', bookable_online) ORDER BY sort, name, service_id), '[]'::jsonb)
FROM (SELECT service_id, name, price_from_cents, bookable_online, sort FROM sbk_services
  WHERE active AND name <> '' ORDER BY sort, name, service_id LIMIT 50) s`

type catalogueRow struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	From     *int64 `json:"from"`
	Bookable bool   `json:"bookable"`
}

// isHomePath reports the home page: "/", or the locale segment on a
// multi-locale site.
func isHomePath(g sdk.SiteGraph) bool {
	if g.Path == "/" {
		return true
	}
	return g.Segment != "" && (g.Path == "/"+g.Segment || g.Path == "/"+g.Segment+"/")
}

// acceptingTypes are the schema.org medical business types core's business
// profile offers (core's bizprofile type list); only these get
// isAcceptingNewPatients.
var acceptingTypes = map[string]bool{"Dentist": true, "MedicalBusiness": true, "MedicalClinic": true,
	"Optician": true, "Physician": true, "Physiotherapy": true, "VeterinaryCare": true}

// typeAccepts reports whether an @type (a string or a list of strings) holds
// one of the acceptingTypes.
func typeAccepts(t any) bool {
	switch v := t.(type) {
	case string:
		return acceptingTypes[v]
	case []any:
		for _, x := range v {
			if s, _ := x.(string); acceptingTypes[s] {
				return true
			}
		}
	case []string:
		for _, s := range v {
			if acceptingTypes[s] {
				return true
			}
		}
	}
	return false
}

// extendGraph fills the gaps of the home page's site graph: the Organization
// node gets the list of services and a Book action when no core node prints
// them, and isAcceptingNewPatients (from accepting_new) when its @type is a
// medical business type. It checks that before any host call, never sets an @type, returns every
// node (the hook is a chain) and never changes its input; any problem returns
// the graph as it came.
func extendGraph(g sdk.SiteGraph) (out sdk.SiteGraph, err error) {
	defer func() {
		if recover() != nil {
			out, err = g, nil
		}
	}()
	if !isHomePath(g) {
		return g, nil
	}
	org := -1
	hasCatalogue, hasAction := false, false
	for i, n := range g.Nodes {
		id, _ := n["@id"].(string)
		isOrg := strings.HasSuffix(id, "#organization")
		if !isOrg && !strings.Contains(id, "#localbusiness-") {
			continue
		}
		if isOrg && org < 0 {
			org = i
		}
		if _, ok := n["hasOfferCatalog"]; ok {
			hasCatalogue = true
		}
		if _, ok := n["potentialAction"]; ok {
			hasAction = true
		}
	}
	if org < 0 {
		return g, nil
	}
	add := map[string]any{}
	if _, has := g.Nodes[org]["isAcceptingNewPatients"]; !has && typeAccepts(g.Nodes[org]["@type"]) {
		add["isAcceptingNewPatients"] = loadSettings().AcceptingNew
	}
	if !hasCatalogue || !hasAction {
		orgID, _ := g.Nodes[org]["@id"].(string)
		base := strings.TrimSuffix(orgID, "#organization")
		var rows []catalogueRow
		if isAbsoluteURL(base) && dbJSON(catalogueSQL, &rows) == nil && len(rows) > 0 {
			rows = rows[:min(len(rows), maxCatalogue)]
			if !hasCatalogue {
				add["hasOfferCatalog"] = catalogue(rows, base, orgID, loadSettings().Currency)
			}
			if !hasAction && anyBookable(rows) {
				add["potentialAction"] = map[string]any{"@type": "ReserveAction",
					"target": map[string]any{"@type": "EntryPoint", "urlTemplate": base + "/appointments"}}
			}
		}
	}
	if len(add) == 0 {
		return g, nil
	}
	node := make(map[string]any, len(g.Nodes[org])+len(add))
	for k, v := range g.Nodes[org] {
		node[k] = v
	}
	for k, v := range add {
		if _, exists := node[k]; !exists {
			node[k] = v
		}
	}
	nodes := make([]map[string]any, len(g.Nodes))
	copy(nodes, g.Nodes)
	nodes[org] = node
	g.Nodes = nodes
	return g, nil
}

func anyBookable(rows []catalogueRow) bool {
	for _, r := range rows {
		if r.Bookable {
			return true
		}
	}
	return false
}

// catalogue is the OfferCatalog of the services, in the shape core prints.
func catalogue(rows []catalogueRow, base, orgID, cur string) map[string]any {
	items := make([]any, 0, len(rows))
	for _, r := range rows {
		offer := map[string]any{
			"@type": "Offer",
			"itemOffered": map[string]any{"@type": "Service", "name": r.Name,
				"provider": map[string]any{"@id": orgID}},
		}
		if r.From != nil {
			offer["priceSpecification"] = priceSpec(*r.From, nil, cur)
		}
		if r.Bookable {
			offer["url"] = base + "/appointments?service=" + url.QueryEscape(r.ID)
		}
		items = append(items, offer)
	}
	return map[string]any{"@type": "OfferCatalog", "name": "Services", "itemListElement": items}
}
