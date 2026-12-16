package main

// placedRows reads the active placements of one scope for a by_ref source:
// the entry the list follows is the scope, kinds category and area only. The
// rows pass the same conditions as the organic rows of the source (content
// types, published, hidden and archived statuses, market, filter), so a
// paused or filtered-out entry is skipped. One SELECT, at most featured_cap
// rows, oldest placement first.
func placedRows(entry string, p sourceParams, s settings) ([]builderRow, error) {
	b := searchSQL{Base: []cond{
		{Build: func(a *argList) string {
			return "schema_slug IN (SELECT jsonb_array_elements_text(" + a.add(jsonText(s.SchemaSlugs)) + "::jsonb))"
		}},
		{Build: func(*argList) string { return "published" }},
		statusCond(s.HiddenStatuses, true),
		statusCond(s.ArchivedStatuses, true),
	}}
	if p.Market != "" {
		b.Base = append(b.Base, cond{Build: func(a *argList) string { return "market = " + a.add(p.Market) + "::text" }})
	}
	if p.FilterAttr != "" && p.FilterValue != "" {
		b.Base = append(b.Base, cond{Build: func(a *argList) string {
			return "facets ->> " + a.add(p.FilterAttr) + "::text = " + a.add(p.FilterValue) + "::text"
		}})
	}
	var cols [5]string
	for i, k := range []string{"address_line_attr", "town_attr", "postcode_attr", "price_qualifier_attr", "price_period_attr"} {
		cols[i] = s.attr(k)
	}
	sql, args := featuredSQL(b, cols, entry, false, stamp(now()), s.Place.FeaturedCap)
	var rows []builderRow
	if err := dbJSON(sql, &rows, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// placeFirst puts the placed rows before the organic rows, drops their ids
// from the organic tail (relative order kept) and cuts the result to limit.
// isPlaced holds the ids of the placed rows that stay.
func placeFirst(placed, organic []builderRow, limit int) (rows []builderRow, isPlaced map[string]bool) {
	isPlaced = map[string]bool{}
	for _, r := range placed {
		if len(rows) < limit && !isPlaced[r.ID] {
			rows = append(rows, r)
			isPlaced[r.ID] = true
		}
	}
	for _, r := range organic {
		if !isPlaced[r.ID] && len(rows) < limit {
			rows = append(rows, r)
		}
	}
	return rows, isPlaced
}
