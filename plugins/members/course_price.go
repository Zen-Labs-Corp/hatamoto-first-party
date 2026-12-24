package main

// Course prices: one read per view gives the course, its open course offer
// and whether the viewer is enrolled. Prices come from the stored offer, never
// from Stripe.

// sqlCoursePrice takes the course key or entity id, the member id (0 = nobody)
// and the time. It answers null for an unknown or unpublished course.
const sqlCoursePrice = `SELECT coalesce((SELECT jsonb_build_object('id', c.id, 'entity_id', c.entity_id, 'key', c.key, 'title', c.title, ` +
	`'open', c.open, 'lessons', c.lessons, 'previews', c.previews, ` +
	`'offer', (SELECT ` + offerCols + ` FROM course_offers o WHERE o.kind = 'course' AND o.open AND o.courses[1] = c.id), ` +
	`'enrolled', EXISTS (SELECT 1 FROM course_enrolments e WHERE e.member_id = $2::bigint AND e.course_id = c.id AND e.revoked_at IS NULL ` +
	`AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz))) ` +
	`FROM course_map c WHERE c.published AND (c.key = $1::text OR c.entity_id = $1::text)), 'null'::jsonb)`

// coursePrice is a published course with its open course offer, if any.
type coursePrice struct {
	ID       int64  `json:"id"`
	EntityID string `json:"entity_id"`
	Key      string `json:"key"`
	Title    string `json:"title"`
	Open     bool   `json:"open"`
	Lessons  int    `json:"lessons"`
	Previews int    `json:"previews"`
	Offer    *offer `json:"offer"`
	Enrolled bool   `json:"enrolled"`
}

// loadCoursePrice is nil, nil for an unknown or unpublished course. memberID 0
// means nobody is signed in.
func loadCoursePrice(keyOrEntity string, memberID int64) (*coursePrice, error) {
	var out *coursePrice
	err := dbJSON(sqlCoursePrice, &out, keyOrEntity, memberID, timeArg(now()))
	return out, err
}

// priceText is "" without an offer, "Free" for amount 0, else "EUR 89".
func priceText(o *offer) string {
	switch {
	case o == nil:
		return ""
	case o.Amount == 0:
		return "Free"
	}
	return shortAmount(o.Amount, o.Currency)
}

// enrolState says what the course offers the viewer:
//
//	enrolled  the viewer has access
//	none      no open offer, or the course is closed
//	free      a free offer
//	paid      a paid offer that can be bought now
//	soon      a paid offer without Stripe keys or a synced price
func enrolState(c *coursePrice, s settings) string {
	switch {
	case c.Enrolled:
		return "enrolled"
	case c.Offer == nil || !c.Open:
		return "none"
	case c.Offer.Amount == 0:
		return "free"
	case !s.stripeReady() || !c.Offer.priceReady():
		return "soon"
	}
	return "paid"
}
