package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RequestRedirect, redirectFilter) }

// redirectFilter sends the member pages home while sign-in is off. Core calls
// it only for the manifest redirect_paths. Any error or panic leaves the
// request alone (fail open); it never sets a cookie.
func redirectFilter(c sdk.RedirectContext) (out sdk.RedirectContext, err error) {
	defer func() {
		if recover() != nil {
			out, err = c, nil
		}
	}()
	s, err := loadSettings()
	if err != nil || s.signInEnabled() {
		return c, nil
	}
	switch c.Path {
	case pathSubscribe, pathSignin, pathWelcome, pathAccount:
		c.Redirect = &sdk.Redirect{Status: 302, Location: "/"}
	}
	return c, nil
}
