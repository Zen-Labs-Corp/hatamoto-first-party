package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

const (
	coverageSection       = "quotes_coverage"
	coverageResultSection = "quotes_coverage_result"
	coverageBlockID       = "quotes-coverage"
	coverageResultID      = "quotes-coverage-result"
)

// coveragePage puts the coverage form on the page and, when a postcode was
// asked, the answer under it. Nothing about the postcode is stored or logged.
func coveragePage(p sdk.PageContext) sdk.PageContext {
	pc := cleanPostcode(p.Query["postcode"])
	var result map[string]any
	if pc != "" {
		result = coverageResult(pc)
	}
	return placeCoverage(p, map[string]any{"value": pc}, result)
}

// coverageResult answers for a cleaned postcode. A host failure gives the
// "unavailable" state instead of an error.
func coverageResult(pc string) map[string]any {
	unavailable := func(url string) map[string]any {
		logf("warn", "coverage: areas unavailable")
		return map[string]any{"state": "unavailable", "no_match_url": url}
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable(defaultNoMatchURL)
	}
	areas, err := loadAreas()
	if err != nil {
		return unavailable(s.NoMatchURL)
	}
	a, prefix, ok := matchArea(areas, strings.ReplaceAll(pc, " ", ""))
	if !ok {
		return map[string]any{"state": "no", "code": outward(pc), "no_match_url": s.NoMatchURL}
	}
	return map[string]any{"state": "yes", "code": prefix, "towns": joinTowns(a.Towns),
		"reply_time": strings.TrimSuffix(strings.TrimSpace(a.ReplyTime), "."), "no_match_url": s.NoMatchURL}
}

// joinTowns writes "A", "A and B" or "A, B and C".
func joinTowns(towns []string) string {
	switch len(towns) {
	case 0:
		return ""
	case 1:
		return towns[0]
	}
	return strings.Join(towns[:len(towns)-1], ", ") + " and " + towns[len(towns)-1]
}

// placeCoverage puts the form and the result on the page. The placeholder
// with anchor "quotes" takes the form (or only the result when the page
// already holds a form block); without a placeholder the blocks are appended.
func placeCoverage(p sdk.PageContext, form, result map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	hasForm, slot := false, -1
	for i, b := range blocks {
		hasForm = hasForm || b.Type == coverageSection
		if slot < 0 && b.Fields["anchor"] == quoteAnchor {
			slot = i
		}
	}
	resultBlock := sdk.Block{ID: coverageResultID, Type: coverageResultSection, Content: result}
	switch {
	case slot >= 0 && hasForm:
		if result != nil {
			resultBlock.ID = blocks[slot].ID
			blocks[slot] = resultBlock
		}
	case slot >= 0:
		b := blocks[slot]
		blocks[slot] = sdk.Block{ID: b.ID, Type: coverageSection, Title: b.Title, Content: form}
		if result != nil {
			blocks = append(blocks[:slot+1], append([]sdk.Block{resultBlock}, blocks[slot+1:]...)...)
		}
	default:
		if !hasForm {
			blocks = append(blocks, sdk.Block{ID: coverageBlockID, Type: coverageSection, Content: form})
		}
		if result != nil {
			blocks = append(blocks, resultBlock)
		}
	}
	p.Blocks = blocks
	return p
}
