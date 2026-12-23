package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

// pageFilter is a stub: the part that fills the form pages fills it. Every
// other path returns at once, before any host call: the hook runs on every
// public page view of the site. It never fails a render: a panic leaves the
// page as it was.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = p, nil
		}
	}()
	if p.Path != pathIntake && p.Path != pathDone {
		return p, nil
	}
	return p, nil
}
