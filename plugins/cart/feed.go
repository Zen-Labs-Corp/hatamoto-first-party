package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"strings"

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

// feedRoute answers GET /p/cart/feed.xml: the published products as an RSS 2.0
// feed with Google's product attributes. It holds no personal data (it reads
// the catalogue and stock only), sets no cookie, and answers 503 on any host
// failure rather than a partial or wrong feed.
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
	var (
		items     strings.Builder
		origin    string
		batch     []product
		truncated bool
		failed    bool
	)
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
				if items.Len()+len(it) > feedBodyBudget {
					truncated = true
					return
				}
				items.WriteString(it)
			}
		}
		batch = batch[:0]
	}
	err = listProducts(listQuery{}, f.Currency, func(p product) bool {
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
	switch {
	case err != nil || failed:
		return plain(503, "Unavailable")
	case origin == "":
		logLine("cart feed: no site address")
		return plain(404, "Not found")
	case truncated:
		logLine("cart feed truncated")
	}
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
	b.WriteString(items.String())
	b.WriteString("</channel>\n</rss>\n")
	return sdk.HTTPResponse{Status: 200, Body: b.String(), Headers: map[string]string{
		"Content-Type":  "application/rss+xml; charset=utf-8",
		"Cache-Control": "public, max-age=3600",
	}}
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
