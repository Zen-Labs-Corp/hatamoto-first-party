package main

import (
	"hatamoto.dev/sdk"
)

// mainBlockID is the id of the one block the plugin appends to a page.
const mainBlockID = "client-gallery-main"

// errNotShown is the neutral text when the page cannot be built.
const errNotShown = "This gallery cannot be shown right now. Try again in a minute."

// pageFilter fills the gallery pages and the find page. Any other path returns
// at once, before any host call. It never fails a render: a host error or a
// panic shows the door block with a neutral error and no files.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = failPage(p), nil
		}
	}()
	switch {
	case p.Path == "/galleries":
		return findPage(p), nil
	case len(p.Path) > len("/g/") && p.Path[:len("/g/")] == "/g/":
		return galleryPage(p), nil
	}
	return p, nil
}

// appendBlock adds one plugin block after the blocks of the page; p is not changed.
func appendBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typ, Content: content})
	return p
}

// failPage shows the door block with an error and no form: nothing of the gallery.
func failPage(p sdk.PageContext) sdk.PageContext {
	return appendBlock(p, sectionDoor, map[string]any{"mode": "", "error": errNotShown})
}
