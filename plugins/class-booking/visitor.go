package main

import (
	"regexp"
	"slices"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	levelPublic  = "public"
	levelMembers = "members"
	levelPaid    = "paid"
)

// tierSlugRe is the core tier slug rule.
var tierSlugRe = regexp.MustCompile(`^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`)

// visitor is the current visitor as the access provider reports it through core.
type visitor struct {
	Level   string
	Tiers   []string
	Subject string
	Email   string
}

// identified reports a visitor with an access subject.
func (v visitor) identified() bool { return v.Subject != "" }

// readVisitor asks core access.visitor. It fails to public: any error (no
// provider, phase_denied, capability_denied, timeout), a panic or a malformed
// answer is an anonymous visitor.
func readVisitor() (v visitor) {
	defer func() {
		if recover() != nil {
			v = visitor{Level: levelPublic}
		}
	}()
	var res sdk.AccessVisitorResult
	if err := callHost(sdk.FnAccessVisitor, struct{}{}, &res); err != nil {
		return visitor{Level: levelPublic}
	}
	return sanitizeVisitor(res)
}

// sanitizeVisitor re-checks what core answered: an odd level or too many tiers
// is public, bad tier slugs are dropped, a bad subject drops the identity.
func sanitizeVisitor(r sdk.AccessVisitorResult) visitor {
	v := visitor{Level: levelPublic}
	if (r.Level == levelMembers || r.Level == levelPaid) && len(r.Tiers) <= sdk.MaxVisitorTiers {
		v.Level = r.Level
		for _, t := range r.Tiers {
			if tierSlugRe.MatchString(t) && !slices.Contains(v.Tiers, t) {
				v.Tiers = append(v.Tiers, t)
			}
		}
	}
	if validSubject(r.Subject) {
		v.Subject = r.Subject
		if email, ok := normEmail(r.Email); ok && len(r.Email) <= sdk.MaxVisitorEmailBytes {
			v.Email = email
		}
	}
	return v
}

// validSubject reports a subject of 1 to 256 bytes without control characters.
func validSubject(s string) bool {
	if s == "" || len(s) > sdk.MaxVisitorSubjectBytes {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// lazyVisitor reads the visitor once, on first use, for one request. Never a
// package-level cache: one wasm instance serves many requests.
func lazyVisitor() func() visitor {
	var v *visitor
	return func() visitor {
		if v == nil {
			x := readVisitor()
			v = &x
		}
		return *v
	}
}
