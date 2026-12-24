package main

import (
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

// pageFilter fills the cart page and adds the buy box to product pages. Every
// other page returns at once, before any host call: the hook runs on every
// public page view of the site. It never fails a render: a host error or a
// panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	switch {
	case p.Path == pathCart:
		return cartPage(p), nil
	case p.Path == pathCheckout:
		if p.Query[qStep] == "pay" {
			return payPage(p), nil
		}
		return checkoutPage(p), nil
	case p.Path == pathOrders:
		return lookupPage(p), nil
	case p.Path == pathAccount:
		return accountPage(p), nil
	case p.Path == pathGiftCard:
		return giftCardPage(p), nil
	case p.Path == pathAlert:
		return alertPage(p), nil
	case p.Path == pathUnsubscribe:
		return unsubscribePage(p), nil
	case p.Path == pathOrder:
		return orderPage(p), nil
	case p.Path == pathCollections:
		return collectionsPage(p), nil
	case strings.HasPrefix(p.Path, prefixCollections):
		return collectionPrefixPage(p), nil
	case strings.HasPrefix(p.Path, prefixProducts) && p.Entity != nil && p.Entity.SchemaSlug == schemaProduct:
		return buyPage(p), nil
	}
	return p, nil
}

// takeMessageCode reads the one-shot message cookie: its code, its text ("" for
// an unknown code) and the page with the cookie cleared. A page without the
// cookie is returned as it was.
func takeMessageCode(p sdk.PageContext) (sdk.PageContext, string, string) {
	raw, has := p.Cookies[cookieMsg]
	if !has {
		return p, "", ""
	}
	var code, msg string
	if c, n, ok := parseMsg(raw); ok {
		code, msg = c, messageFor(c, n)
	}
	p.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), clearMsg())
	return p, code, msg
}

// takeMessage is takeMessageCode without the code.
func takeMessage(p sdk.PageContext) (sdk.PageContext, string) {
	p, _, msg := takeMessageCode(p)
	return p, msg
}

// placeBlock puts a section on the page: it replaces the cart block of the kit
// page (the content block with the cart anchor) and keeps its id and title,
// else it appends one block. p is not changed. The host treats a block with
// no content as untouched and restores the original, so an empty content is
// sent as a one-key marker the templates ignore.
func placeBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	if len(content) == 0 {
		content = map[string]any{"placed": true}
	}
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Fields["anchor"] == anchorCart {
			blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: cartBlockID, Type: typ, Content: content})
	return p
}
