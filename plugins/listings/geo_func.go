package main

import (
	"encoding/json/jsontext"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("geo", geoFunc) }

// geoFunc is the template func geo: the public point of an entry.
func geoFunc(args []jsontext.Value) (string, error) { return "", nil }
