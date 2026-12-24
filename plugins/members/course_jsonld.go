package main

import (
	"fmt"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.JSONLDEnrich, courseJSONLD) }

// courseJSONLD adds the price (offers) and the online instance with its
// workload (hasCourseInstance) to the Course node of a course page. Every
// other entity, and any failure, returns the document unchanged: an error
// would make the page uncacheable.
func courseJSONLD(d sdk.JSONLDDoc) (sdk.JSONLDDoc, error) {
	if d.Entity.SchemaSlug != courseSchema || d.Doc["@type"] != "Course" {
		return d, nil
	}
	cfg, err := loadSettings()
	if err != nil {
		return d, nil
	}
	if on, err := courseOn(cfg); err != nil || !on {
		return d, nil
	}
	c, err := loadCoursePrice(d.Entity.ID, 0)
	if err != nil || c == nil {
		return d, nil
	}
	doc := make(map[string]any, len(d.Doc)+2)
	for k, v := range d.Doc {
		doc[k] = v
	}
	if o := c.Offer; o != nil {
		availability, category := "https://schema.org/InStock", "Paid"
		if !c.Open {
			availability = "https://schema.org/SoldOut"
		}
		if o.Amount == 0 {
			category = "Free"
		}
		doc["offers"] = map[string]any{
			"@type": "Offer", "price": decimalAmount(o.Amount, o.Currency), "priceCurrency": strings.ToUpper(o.Currency),
			"availability": availability, "category": category,
		}
	}
	instance := map[string]any{"@type": "CourseInstance", "courseMode": "online"}
	if lessons, err := courseLessons(); err == nil {
		minutes := 0
		for _, it := range buildOutline(lessons, d.Entity.ID, viewer{}, "").Items {
			minutes += it.Minutes
		}
		if minutes > 0 {
			instance["courseWorkload"] = isoDuration(minutes)
		}
	}
	doc["hasCourseInstance"] = []any{instance}
	d.Doc = doc
	return d, nil
}

// isoDuration is minutes as an ISO 8601 duration: 220 is "PT3H40M".
func isoDuration(min int) string {
	h, m := min/60, min%60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("PT%dH%dM", h, m)
	case h > 0:
		return fmt.Sprintf("PT%dH", h)
	}
	return fmt.Sprintf("PT%dM", m)
}
