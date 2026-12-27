package main

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// strictParse reads every token of doc with a strict decoder and returns the
// character data of each element named name.
func strictParse(t *testing.T, doc, name string) []string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(doc))
	d.Strict = true
	var got []string
	var in bool
	var cur strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return got
		}
		if err != nil {
			t.Fatalf("xml: %v\n%s", err, doc)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			if v.Name.Local == name {
				in = true
				cur.Reset()
			}
		case xml.CharData:
			if in {
				cur.Write(v)
			}
		case xml.EndElement:
			if v.Name.Local == name && in {
				in = false
				got = append(got, cur.String())
			}
		}
	}
}

func fullItemDoc(it feedItem) (string, []string) {
	var b strings.Builder
	b.WriteString(`<r xmlns:itunes="i" xmlns:content="c" xmlns:podcast="p">`)
	p := writeItem(&b, it)
	b.WriteString("</r>")
	return b.String(), p
}

func TestPodcastXMLGUIDRoundTrip(t *testing.T) {
	guid := "a&b<c ü https://x.example/?a=1&b=2"
	doc, _ := fullItemDoc(feedItem{GUID: guid, Title: "T", Enclosure: "https://example.org/a.mp3", Type: "audio/mpeg", Length: 5})
	if got := strictParse(t, doc, "guid"); len(got) != 1 || got[0] != guid {
		t.Fatalf("guid %q", got)
	}
	if !strings.Contains(doc, `<guid isPermaLink="false">`) || !strings.Contains(doc, `<enclosure url="https://example.org/a.mp3" length="5" type="audio/mpeg"/>`) {
		t.Errorf("item %s", doc)
	}
}

func TestPodcastXMLHostileText(t *testing.T) {
	title := "</title><script>alert(1)</script>"
	notes := "<p>one ]]> two \x01\x0b three</p>"
	doc, _ := fullItemDoc(feedItem{GUID: "g", Title: title, Notes: notes, Enclosure: "https://example.org/a.mp3", Type: "audio/mpeg", Length: 1})
	if got := strictParse(t, doc, "title"); len(got) != 1 || got[0] != title {
		t.Fatalf("title %q", got)
	}
	enc := strictParse(t, doc, "encoded")
	if len(enc) != 1 || enc[0] != "<p>one ]]> two  three</p>" {
		t.Fatalf("encoded %q", enc)
	}
	if got := strictParse(t, doc, "description"); len(got) != 1 || got[0] != "one ]]> two three" {
		t.Fatalf("description %q", got)
	}
	var h strings.Builder
	writeHead(&h, feedChannel{Title: "S & <T>", Description: "d\x00", OwnerEmail: `a"b@example.org`, Locked: true})
	h.WriteString(feedTail)
	if got := strictParse(t, h.String(), "title"); len(got) != 1 || got[0] != "S & <T>" {
		t.Fatalf("head %q", got)
	}
}

func TestCutNotes(t *testing.T) {
	long := "<p>" + strings.Repeat("ab ", 1000) + "</p><div><b>" + strings.Repeat("x&amp;y", 1000) + "</b> tail <i>more</i></div>"
	out, cut, n := cutNotes(long, notesMax)
	if !cut || n != 3000+3*1000+6+4 {
		t.Fatalf("cut %v n %d", cut, n)
	}
	if got := utf8.RuneCountInString(notesPlainText(out)); got > notesMax {
		t.Errorf("text %d", got)
	}
	if strings.Count(out, "<") != strings.Count(out, ">") || strings.HasSuffix(out, "&") || strings.Contains(out, "&amp") && !strings.Contains(out, "&amp;") {
		t.Errorf("broken markup tail %q", out[len(out)-40:])
	}
	if !strings.HasSuffix(out, "</b></div>") {
		t.Errorf("open tags not closed: %q", out[len(out)-40:])
	}
	if strictParse(t, "<r>"+out+"</r>", "b") == nil {
		t.Error("cut output does not parse")
	}
	short, cut, _ := cutNotes("<p>hi<br>there</p>", notesMax)
	if cut || short != "<p>hi<br>there</p>" {
		t.Errorf("short %q %v", short, cut)
	}
	if out, cut, _ := cutNotes("<p>abcdef</p>", 3); !cut || out != "<p>abc</p>" {
		t.Errorf("small %q %v", out, cut)
	}
	if out, _, _ := cutNotes("<p>ab <b unfinished", 100); out != "<p>ab " {
		t.Errorf("unterminated %q", out)
	}
}

func TestPodcastNotesProblem(t *testing.T) {
	_, p := fullItemDoc(feedItem{GUID: "g", Title: "t", Notes: strings.Repeat("a", 5210)})
	if strings.Join(p, ",") != "notes_cut:5210,no_audio" {
		t.Errorf("problems %v", p)
	}
	_, p = fullItemDoc(feedItem{GUID: "g", Title: "t", Enclosure: "https://example.org/a.mp3"})
	if strings.Join(p, ",") != "no_type,no_size" {
		t.Errorf("problems %v", p)
	}
}

func TestUUIDV5(t *testing.T) {
	dns := [16]byte{0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8}
	if got := uuidV5(dns, "www.example.com"); got != "2ed6657d-e927-568b-95e1-2665a8aea6a2" {
		t.Errorf("uuid %s", got)
	}
	if a, b := podcastGUIDFor("https://example.org/p/members/podcast.xml"), podcastGUIDFor("http://example.org/p/members/podcast.xml/"); a != b || len(a) != 36 {
		t.Errorf("guid %s %s", a, b)
	}
}

func TestPodcastHead(t *testing.T) {
	var b strings.Builder
	writeHead(&b, feedChannel{
		Title: "Example Show", Link: "https://example.org", FeedURL: "https://example.org/p/members/podcast.xml", Description: "About", Language: "en",
		Author: "A", OwnerName: "O", OwnerEmail: "show@example.org", Category: "Arts", Subcategory: "Food", Image: "https://example.org/a.jpg",
		ShowType: "episodic", FundingURL: "https://example.org/subscribe", FundingLabel: "Support the show", GUID: "g", NewFeedURL: "https://new.example.org/f.xml",
		Locked: true, Built: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
	})
	b.WriteString(feedTail)
	doc := b.String()
	strictParse(t, doc, "channel")
	for _, want := range []string{
		`xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"`, `xmlns:podcast="https://podcastindex.org/namespace/1.0"`,
		`<itunes:category text="Arts"><itunes:category text="Food"/></itunes:category>`, `<itunes:owner><itunes:name>O</itunes:name><itunes:email>show@example.org</itunes:email></itunes:owner>`,
		`<podcast:locked owner="show@example.org">yes</podcast:locked>`, `<itunes:new-feed-url>`, `<podcast:funding url="https://example.org/subscribe">Support the show</podcast:funding>`,
		`<itunes:explicit>false</itunes:explicit>`, `rel="self"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("head lacks %s", want)
		}
	}
}

func TestWriteItemTranscriptNeedsAbsoluteLink(t *testing.T) {
	for link, want := range map[string]string{
		"https://example.org/ep": `<podcast:transcript url="https://example.org/ep#transcript"`,
		"/ep":                    "",
	} {
		var b strings.Builder
		writeItem(&b, feedItem{GUID: "g", Title: "T", Link: link, HasTranscript: true})
		if got := b.String(); want == "" && strings.Contains(got, "podcast:transcript") || want != "" && !strings.Contains(got, want) {
			t.Errorf("link %q: %s", link, got)
		}
	}
}
