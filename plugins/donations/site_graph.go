package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderSiteGraph, extendGraph) }

// extendGraph adds nonprofitStatus (when the setting is set) and a DonateAction
// to the Organization node of every page. It only adds keys the node lacks,
// never sets an @id or @type, returns every node (the hook is a chain) and
// never changes its input; any problem returns the graph as it came.
func extendGraph(g sdk.SiteGraph) (out sdk.SiteGraph, err error) {
	defer func() {
		if recover() != nil {
			out, err = g, nil
		}
	}()
	org := -1
	for i, n := range g.Nodes {
		if id, _ := n["@id"].(string); strings.HasSuffix(id, "#organization") {
			org = i
			break
		}
	}
	if org < 0 {
		return g, nil
	}
	orgID, _ := g.Nodes[org]["@id"].(string)
	base := strings.TrimSuffix(orgID, "#organization")
	if !isAbsoluteURL(base) {
		return g, nil
	}
	s, ok := loadSettings()
	if !ok {
		return g, nil
	}
	add := map[string]any{}
	if s.NonprofitStatus != "" {
		add["nonprofitStatus"] = s.NonprofitStatus
	}
	if s.stripeReady() {
		add["potentialAction"] = map[string]any{"@type": "DonateAction", "name": "Donate",
			"target": map[string]any{"@type": "EntryPoint", "urlTemplate": base + pathDonate}}
	}
	node := make(map[string]any, len(g.Nodes[org])+len(add))
	for k, v := range g.Nodes[org] {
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
	nodes[org] = node
	g.Nodes = nodes
	return g, nil
}

// isAbsoluteURL reports an http or https URL with a host and no space.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}
