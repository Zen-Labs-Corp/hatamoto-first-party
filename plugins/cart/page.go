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
	case strings.HasPrefix(p.Path, prefixProducts) && p.Entity != nil && p.Entity.SchemaSlug == schemaProduct:
		return buyPage(p), nil
	}
	return p, nil
}

// cartPage fills the cart page; the next part replaces this stub.
func cartPage(p sdk.PageContext) sdk.PageContext { return p }
