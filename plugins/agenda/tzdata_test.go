package main

import (
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"
)

// The wasm sandbox has no zoneinfo files, so the build must embed the zone
// data. A host test cannot tell the two apart (the host has zoneinfo), so it
// checks the import itself.
func TestEmbedsTimeZoneData(t *testing.T) {
	fset := token.NewFileSet()
	files, err := parser.ParseDir(fset, ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	var imports []string
	for _, f := range files["main"].Files {
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			imports = append(imports, p)
		}
	}
	if !slices.Contains(imports, "time/tzdata") {
		t.Fatal(`no file imports _ "time/tzdata"`)
	}
}
