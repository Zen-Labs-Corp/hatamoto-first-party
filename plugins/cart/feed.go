package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// feedBodyBudget keeps the answer well under max_output_bytes (4 MiB): the
// guest's JSON envelope can inflate the body when it escapes it.
const feedBodyBudget = 2 << 20

const maxFeedTitle = 150

// maxFeedID is Google's limit for g:id.
const maxFeedID = 50

// feedItemID is the g:id of a variant: the product id and the key while that
// fits Google's limit, otherwise a prefix of the product id and a hash of the
// pair, which is stable and keeps variants apart.
func feedItemID(productID, key string) string {
	id := productID + "-" + key
	if len(id) <= maxFeedID {
		return id
	}
	sum := sha256.Sum256([]byte(productID + "\x00" + key))
	h := hex.EncodeToString(sum[:8])
	if n := maxFeedID - len(h) - 1; len(productID) > n {
		productID = productID[:n]
	}
	return productID + "-" + h
}

// feedBuildBudget is how long one request spends building the feed: the
// http_handle hook has 10 s.
const feedBuildBudget = 6 * time.Second

// feedRoute answers GET /p/cart/feed.xml: the published products as an RSS 2.0
// feed with Google's product attributes. It serves the stored copy (see
// feed_store.go); a request walks the catalogue only when it wins the claim
// on a copy that is missing, stale or built under other settings. It holds no
// personal data (it reads the catalogue and stock only), sets no cookie, and
// answers 503 on any host failure rather than a partial or wrong feed.
func feedRoute() (resp sdk.HTTPResponse) {
	defer func() {
		if recover() != nil {
			resp = plain(503, "Unavailable")
		}
	}()
	f, err := readFlow()
	if err != nil {
		return plain(503, "Unavailable")
	}
	if !f.FeedEnabled {
		return plain(404, "Not found")
	}
	key := feedSettingsKey(f)
	c, err := readFeedCopy()
	if err != nil {
		return plain(503, "Unavailable")
	}
	usable := c.Build > 0 && c.Key == key
	if usable && c.Fresh {
		return serveFeed(c)
	}
	claimed, build, gen, err := claimFeed()
	if err != nil || !claimed {
		if usable {
			return serveFeed(c)
		}
		return plain(503, "Unavailable")
	}
	deadline := now().Add(feedBuildBudget)
	built, err := buildFeed(f, key, build, gen, func() bool { return !now().Before(deadline) })
	if err != nil {
		releaseFeed()
		if usable {
			return serveFeed(c)
		}
		return plain(503, "Unavailable")
	}
	return serveFeed(built)
}

// refreshFeed rebuilds the stored feed for the maintain cron when it is stale,
// too old or built under other settings. It does nothing while the feed is off
// or fresh, and builds only after winning the claim.
func refreshFeed(over func() bool) error {
	f, err := readFlow()
	if err != nil || !f.FeedEnabled {
		return err
	}
	key := feedSettingsKey(f)
	c, err := readFeedCopy()
	if err != nil || c.Build > 0 && c.Key == key && c.Fresh || over() {
		return err
	}
	claimed, build, gen, err := claimFeed()
	if err != nil || !claimed {
		return err
	}
	if _, err := buildFeed(f, key, build, gen, over); err != nil {
		releaseFeed()
		return err
	}
	return nil
}

// serveFeed answers with the stored feed c. An empty head means the build
// found no product with a site address.
func serveFeed(c feedCopy) sdk.HTTPResponse {
	if c.Head == "" {
		logLine("cart feed: no site address")
		return plain(404, "Not found")
	}
	body, err := readFeedBody(c)
	if err != nil {
		return plain(503, "Unavailable")
	}
	return sdk.HTTPResponse{Status: 200, Body: body, Headers: map[string]string{
		"Content-Type":  "application/rss+xml; charset=utf-8",
		"Cache-Control": "public, max-age=3600",
	}}
}

// feedHead is the feed up to its first item.
func feedHead(f flow, origin string) string {
	title := f.ShopName
	if title == "" {
		title = "Products"
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:g="http://base.google.com/ns/1.0">` + "\n<channel>\n")
	b.WriteString("<title>" + xmlText(title) + "</title>\n")
	b.WriteString("<link>" + xmlText(origin+"/") + "</link>\n")
	b.WriteString("<description>Product feed</description>\n")
	return b.String()
}

// buildFeed walks the catalogue as claim build (begun at stale-mark generation
// gen) and stores the feed in parts of at most feedPartBytes, cut between
// items. It holds one part, one page of products and one stock chunk, never
// the whole body. The copy goes live only when the walk is complete (or cut at
// feedBodyBudget); over ends the walk early, which is an error and leaves the
// live copy alone.
func buildFeed(f flow, key string, build, gen int64, over func() bool) (feedCopy, error) {
	if err := clearFeedParts(build); err != nil {
		return feedCopy{}, err
	}
	var (
		part      strings.Builder
		origin    string
		batch     []product
		total, n  int
		truncated bool
		failed    bool
	)
	store := func() {
		if part.Len() == 0 {
			return
		}
		if err := writeFeedPart(build, n, part.String()); err != nil {
			failed = true
			return
		}
		n++
		part.Reset()
	}
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ids := make([]string, len(batch))
		for i, p := range batch {
			ids[i] = p.ID
		}
		stock, err := stockFor(ids)
		if err != nil {
			failed = true
			return
		}
		for _, p := range batch {
			for _, it := range feedItems(p, stock[p.ID], f, origin) {
				if total+len(it) > feedBodyBudget {
					truncated = true
					return
				}
				if part.Len()+len(it) > feedPartBytes {
					store()
					if failed {
						return
					}
				}
				part.WriteString(it)
				total += len(it)
			}
		}
		batch = batch[:0]
	}
	err := listProducts(listQuery{}, f.Currency, func(p product) bool {
		if over() {
			failed = true
			return false
		}
		if p.URL == "" {
			return true
		}
		if origin == "" {
			origin = originOf(p.URL)
		}
		batch = append(batch, p)
		if len(batch) == stockChunk {
			flush()
		}
		return !failed && !truncated
	})
	if err == nil && !failed && !truncated {
		flush()
	}
	if err == nil && !failed {
		store()
	}
	if err != nil || failed {
		return feedCopy{}, errors.New("feed build failed")
	}
	if truncated {
		logLine("cart feed truncated")
	}
	head := ""
	if origin != "" {
		head = feedHead(f, origin)
	}
	if err := flipFeed(build, head, n, key, gen); err != nil {
		return feedCopy{}, err
	}
	return feedCopy{Build: build, Head: head, Parts: n, Key: key, Gen: gen}, nil
}

// feedItems is the <item> of each variant of a product (one without variants).
func feedItems(p product, stock map[string]int, f flow, origin string) []string {
	type row struct {
		id, key, label, gtin, image string
		price, compareAt            int64
	}
	var rows []row
	if len(p.Variants) == 0 {
		rows = []row{{id: p.ID, gtin: p.GTIN, image: p.Image, price: p.Price, compareAt: p.Base.CompareAt}}
	}
	for _, v := range p.Variants {
		x := p.VarExtra[v.Key]
		r := row{id: feedItemID(p.ID, v.Key), key: v.Key, label: v.Label, gtin: p.GTIN, image: p.Image, price: v.Price, compareAt: v.CompareAt}
		if x.GTIN != "" {
			r.gtin = x.GTIN
		}
		if x.Image != "" {
			r.image = x.Image
		}
		rows = append(rows, r)
	}
	category := ""
	for _, t := range p.Terms {
		if t.Kind == "category" && t.Name != "" {
			category = t.Name
			break
		}
	}
	desc := p.Summary
	if desc == "" {
		desc = p.Name
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		n, tracked, backorder := availableFor(p, stock, r.key, f.NewStock)
		avail := "in_stock"
		switch {
		case backorder:
			avail = "backorder"
		case tracked && n <= 0:
			avail = "out_of_stock"
		}
		title := p.Name
		if r.label != "" {
			title += ", " + r.label
		}
		var b strings.Builder
		tag := func(name, v string) { b.WriteString("<" + name + ">" + xmlText(v) + "</" + name + ">\n") }
		b.WriteString("<item>\n")
		tag("g:id", r.id)
		tag("title", cutRunes(title, maxFeedTitle))
		tag("link", p.URL)
		tag("description", desc)
		if img := absoluteRef(origin, r.image); img != "" {
			tag("g:image_link", img)
		}
		if r.compareAt > r.price {
			// Google's convention: price is the regular price, sale_price what is charged.
			tag("g:price", cartmath.Decimal(r.compareAt, f.Currency)+" "+f.Currency)
			tag("g:sale_price", cartmath.Decimal(r.price, f.Currency)+" "+f.Currency)
		} else {
			tag("g:price", cartmath.Decimal(r.price, f.Currency)+" "+f.Currency)
		}
		tag("g:availability", avail)
		tag("g:condition", "new")
		if p.Brand != "" {
			tag("g:brand", p.Brand)
		}
		if r.gtin != "" {
			tag("g:gtin", r.gtin)
		} else {
			tag("g:identifier_exists", "no")
		}
		if len(p.Variants) > 0 {
			tag("g:item_group_id", p.ID)
		}
		if category != "" {
			tag("g:product_type", category)
		}
		b.WriteString("</item>\n")
		out[i] = b.String()
	}
	return out
}

// xmlText escapes s for XML text after removing what XML 1.0 cannot hold.
func xmlText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\t', r == '\n', r == '\r', r >= 0x20 && r <= 0xD7FF, r >= 0xE000 && r <= 0xFFFD, r >= 0x10000 && r <= 0x10FFFF:
			return r
		}
		return -1
	}, strings.ToValidUTF8(s, ""))
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
