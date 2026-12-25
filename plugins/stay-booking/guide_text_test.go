package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestGuideParts(t *testing.T) {
	headings := `<h3>The wood stove</h3><p>Open the vent first.</p><h3>Hot tub</h3><p>Cover it after use.</p>` +
		`<h3>House rules</h3><ul><li>No smoking</li><li>Quiet after 22:00</li></ul>` +
		`<h3>Nearby</h3><p>Bakery in the village.</p><h3>Before you leave</h3><p>Close the shutters.</p>`
	wantHeadings := []guidePart{
		{"The wood stove", []string{"Open the vent first."}},
		{"Hot tub", []string{"Cover it after use."}},
		{"House rules", []string{"No smoking", "Quiet after 22:00"}},
		{"Nearby", []string{"Bakery in the village."}},
		{"Before you leave", []string{"Close the shutters."}},
	}
	cases := []struct {
		name, in string
		want     []guidePart
	}{
		{"headings", headings, wantHeadings},
		{"strong leads", `<p><strong>The wood stove</strong> Open the vent first.</p><p><b>Hot tub</b></p><p>Cover it.</p>`,
			[]guidePart{{"The wood stove", []string{"Open the vent first."}}, {"Hot tub", []string{"Cover it."}}}},
		{"strong not first is plain text", `<h3>A</h3><p>Use the <strong>red</strong> key.</p>`,
			[]guidePart{{"A", []string{"Use the red key."}}}},
		{"plain text", "First paragraph.\n\nSecond   one\nstill second.", []guidePart{{"", []string{"First paragraph.", "Second one still second."}}}},
		{"script dropped", `<h3>A</h3><p>Hi</p><script>alert(1)</script><p>Bye</p><STYLE>p{}</STYLE>`,
			[]guidePart{{"A", []string{"Hi", "Bye"}}}},
		{"unclosed script dropped", `<p>Hi</p><script>alert(1)`, []guidePart{{"", []string{"Hi"}}}},
		{"entities", `<p>Tom &amp; Jerry &lt;b&gt;</p>`, []guidePart{{"", []string{"Tom & Jerry <b>"}}}},
		{"links and images dropped", `<p>See <a href="javascript:x()" onclick="y()">the map</a><img src="x.png"> now</p>`,
			[]guidePart{{"", []string{"See the map now"}}}},
		{"br splits lines", `<h3>A</h3><p>one<br>two</p>`, []guidePart{{"A", []string{"one", "two"}}}},
		{"empty", "", nil},
		{"only tags", `<p> </p><script>x</script>`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := guideParts(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %#v\nwant %#v", got, c.want)
			}
		})
	}
}

func TestGuidePartsCaps(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 41; i++ {
		fmt.Fprintf(&b, "<h3>Part %d</h3><p>line %d</p>", i, i)
	}
	got := guideParts(b.String())
	if len(got) != maxGuideParts || got[39].Title != "Part 40" || len(got[39].Lines) != 1 {
		t.Errorf("%d parts, last %+v", len(got), got[len(got)-1])
	}
	long := guideParts("<p>" + strings.Repeat("é", maxGuideLine+50) + "</p><h3>" + strings.Repeat("t", 300) + "</h3>")
	if n := len([]rune(long[0].Lines[0])); n != maxGuideLine {
		t.Errorf("line of %d runes", n)
	}
	if n := len([]rune(long[1].Title)); n != maxGuideTitle {
		t.Errorf("title of %d runes", n)
	}
	huge := guideParts("<p>" + strings.Repeat("x", maxGuideInput*2) + "</p>")
	if n := len(huge[0].Lines[0]); n > maxGuideInput {
		t.Errorf("input not cut: %d", n)
	}
}
