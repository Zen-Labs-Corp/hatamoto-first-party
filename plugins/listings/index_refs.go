package main

import (
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxRefs        = 16   // references kept per entry
	maxAncestry    = 8    // levels of parents followed (the entity tree depth)
	maxSummary     = 300  // runes of the summary kept in search_text
	maxSearchText  = 1000 // runes of search_text
	hookRefCalls   = 32   // entities.get calls one entity event may make
	unlimitedCalls = 1 << 30
)

var schemaTypeRe = regexp.MustCompile(`^[A-Z][A-Za-z]{1,63}$`)

// refIDs collects entry ids from reference attributes: each value is an id or
// a list of ids. Ids that do not match entryIDRe are dropped, repeats are
// dropped, and at most maxRefs are kept, in order.
func refIDs(vs ...any) []string {
	var out []string
	seen := map[string]bool{}
	add := func(v any) {
		s, ok := v.(string)
		if !ok {
			return
		}
		if s = strings.TrimSpace(s); entryIDRe.MatchString(s) && !seen[s] && len(out) < maxRefs {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, v := range vs {
		if a, ok := v.([]any); ok {
			for _, x := range a {
				add(x)
			}
			continue
		}
		add(v)
	}
	return out
}

// refNode is the part of a referenced entry the index reads.
type refNode struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	ParentID   string         `json:"parent_id"`
	Attributes map[string]any `json:"attributes"`
}

// refResolver reads referenced entries once each. A read that fails, is over
// the call cap or comes after the deadline gives nil, and that answer is kept
// too, so a pass never retries within itself. A zero deadline never expires.
type refResolver struct {
	memo     map[string]*refNode
	calls    int
	maxCalls int
	deadline time.Time
	cut      bool // a read was skipped because the deadline passed
}

func newResolver(maxCalls int, deadline time.Time) *refResolver {
	return &refResolver{memo: map[string]*refNode{}, maxCalls: maxCalls, deadline: deadline}
}

// truncated reports whether a read was skipped because the deadline passed.
func (r *refResolver) truncated() bool { return r.cut }

func (r *refResolver) get(id string) *refNode {
	if n, ok := r.memo[id]; ok {
		return n
	}
	var n *refNode
	if !r.deadline.IsZero() && !now().Before(r.deadline) {
		r.cut = true
	} else if r.calls < r.maxCalls {
		r.calls++
		var got refNode
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &got); err == nil {
			n = &got
		}
	}
	r.memo[id] = n
	return n
}

// withRefs fills what needs the entries a row references: the parent chains
// (ancestors), the search text and the schema type. It reads only parent chains
// of the references, never references of references. Names and attributes of
// the referenced entries are not logged.
func withRefs(row *entryRow, e entityDTO, s settings, r *refResolver) {
	own := map[string]bool{}
	for _, id := range row.Refs {
		own[id] = true
	}
	seen := map[string]bool{}
	var ancestors []string
	for _, id := range row.Refs {
		n := r.get(id)
		for depth := 0; depth < maxAncestry && n != nil && entryIDRe.MatchString(n.ParentID); depth++ {
			p := n.ParentID
			if !own[p] && !seen[p] {
				seen[p] = true
				ancestors = append(ancestors, p)
			}
			n = r.get(p)
		}
	}
	row.Ancestors = ancestors

	text := row.SearchText
	var first *refNode
	for _, id := range refIDs(e.Attributes[s.attr("category_attr")]) {
		n := r.get(id)
		if n == nil || n.Status != "published" {
			continue
		}
		if first == nil {
			first = n
		}
		if name := plainText(n.Name, false); name != "" {
			text = strings.TrimSpace(text + " " + name)
		}
	}
	row.SearchText = capRunes(text, maxSearchText)
	if first != nil {
		if t, ok := first.Attributes[s.attr("schema_type_attr")].(string); ok && schemaTypeRe.MatchString(t) {
			if row.LD == nil {
				row.LD = &entryLD{}
			}
			row.LD.Type = t
		}
	}
}
