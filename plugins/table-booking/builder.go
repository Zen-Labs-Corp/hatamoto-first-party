package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.BuilderData, handleMenuBuilder) }

// handleMenuBuilder answers ext.table-booking.menu_items. It never fails the
// page: an unknown source or any error is an empty result without an error.
func handleMenuBuilder(req sdk.BuilderDataRequest) (out sdk.BuilderDataRequest, err error) {
	defer func() {
		if recover() != nil {
			out, err = req, nil
		}
	}()
	for _, q := range req.Requests {
		res := sdk.BuilderDataResult{ID: q.ID}
		if q.Source[strings.LastIndex(q.Source, ".")+1:] == "menu_items" {
			slug, _ := q.Params["menu"].(string)
			res.Items = menuBuilderItems(strings.TrimSpace(slug), q.Limit)
		}
		req.Results = append(req.Results, res)
	}
	return req, nil
}

func menuBuilderItems(slug string, limit int) []sdk.BuilderDataItem {
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		limit = sdk.MaxBuilderDataItems
	}
	b, err := loadBoard()
	if err != nil {
		logStep("menus builder", err)
		return nil
	}
	base := menuPageURL()
	var items []sdk.BuilderDataItem
	for _, m := range b.Menus {
		if slug != "" && m.Slug != slug {
			continue
		}
		link := m.URL
		if link == "" {
			link = m.Path
		}
		if base != "" {
			link = base + "#" + m.Slug
		}
		for _, s := range m.Sections {
			for _, it := range s.Items {
				if len(items) >= limit {
					return items
				}
				attrs := map[string]string{
					"price": clip(it.Price), "menu": clip(m.Name), "diets": clip(it.Diets), "allergens": clip(it.Allergens),
				}
				if it.SoldOut {
					attrs["sold_out"] = "yes"
				}
				items = append(items, sdk.BuilderDataItem{
					Title: clip(it.Name), Excerpt: clip(it.Description), URL: shortURL(link),
					Image: shortURL(it.Photo), Category: clip(s.Name), Attrs: attrs,
				})
			}
		}
	}
	return items
}
