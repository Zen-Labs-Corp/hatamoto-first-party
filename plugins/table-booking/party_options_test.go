package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func tourEntry() *expView {
	return &expView{ID: 9, Name: "Guided tour", PerPerson: 2500, Options: []priceOption{{"Adult", 2500}, {"Child", 1000}}}
}

func qtyForm(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func TestQtyRows(t *testing.T) {
	rows := qtyRows(tourEntry())
	if len(rows) != 2 || rows[0].Key != "qty_1" || rows[0].Label != "Adult" || rows[1].Key != "qty_2" || rows[1].Label != "Child" {
		t.Errorf("rows %+v", rows)
	}
	x := &expView{PerPerson: 8500, Options: []priceOption{{"Pairing", 12000}}}
	rows = qtyRows(x)
	if len(rows) != 2 || rows[0].Key != "qty_s" || rows[0].Label != "" || rows[1].Key != "qty_1" {
		t.Errorf("rows %+v", rows)
	}
	if qtyDefault(rows, x) != 0 || qtyDefault(qtyRows(tourEntry()), tourEntry()) != 0 {
		t.Error("the default row is not the one at the price per person")
	}
}

func TestQtyFrom(t *testing.T) {
	x := tourEntry()
	got, step := qtyFrom(qtyForm("qty_1", "2", "qty_2", "1"), x, 3)
	if step != "" || !reflect.DeepEqual(got, []optCount{{"Adult", 2}, {"Child", 1}}) {
		t.Errorf("got %v %q", got, step)
	}
	if got, _ := qtyFrom(qtyForm("qty_1", "3", "qty_2", "0"), x, 3); len(got) != 1 || got[0].Label != "Adult" {
		t.Errorf("zero counts kept: %v", got)
	}
	bad := []url.Values{
		qtyForm("qty_1", "1", "qty_2", "1"),
		qtyForm("qty_1", "2", "qty_2", "2"),
		qtyForm("qty_1", "-1", "qty_2", "4"),
		qtyForm("qty_1", "1.5", "qty_2", "1.5"),
		qtyForm("qty_1", "x", "qty_2", "3"),
		qtyForm("qty_1", "3"),
		qtyForm("qty_1", "4", "qty_2", "-1"),
		qtyForm("qty_1", "5", "qty_2", "0"),
	}
	for i, v := range bad {
		if _, step := qtyFrom(v, x, 3); step != "qty" {
			t.Errorf("case %d: step %q, want qty", i, step)
		}
	}
}

func TestExpPlanQty(t *testing.T) {
	x := tourEntry()
	s := engineSettings{Currency: "EUR", CancelHours: 24}
	start := time.Date(2027, 3, 1, 18, 0, 0, 0, time.UTC)
	p, lines, ok := expPlanQty(x, []optCount{{"Adult", 2}, {"Child", 1}}, start, 3, s)
	if !ok || p.Kind != "prepaid" || p.PayCents != 6000 || p.PerGuest != 2000 || p.Option != "" || p.ExpID == nil || *p.ExpID != 9 {
		t.Fatalf("plan %+v %v", p, ok)
	}
	if !p.CancelBy.Equal(start.Add(-24 * time.Hour)) {
		t.Errorf("cancel by %v", p.CancelBy)
	}
	var sum int64
	for _, l := range lines {
		sum += l.Unit * int64(l.Qty)
	}
	if len(lines) != 2 || sum != p.PayCents || lines[0].Name != "Guided tour, Adult" {
		t.Errorf("lines %+v", lines)
	}
	if p, _, ok := expPlanQty(x, []optCount{{"Adult", 3}}, start, 3, s); !ok || p.Option != "Adult" || p.PayCents != 7500 {
		t.Errorf("single row plan %+v %v", p, ok)
	}
	if p, _, ok := expPlanQty(x, []optCount{{"Adult", 2}, {"Child", 1}}, start, 3, s); !ok || p.PerGuest != 2000 {
		t.Errorf("per guest %+v", p)
	}
	y := &expView{ID: 9, Name: "Guided tour", PerPerson: 2500, Options: []priceOption{{"Adult", 2500}, {"Child", 999}}}
	if p, _, ok := expPlanQty(y, []optCount{{"Adult", 2}, {"Child", 1}}, start, 3, s); !ok || p.PerGuest != 2000 || p.PayCents != 5999 {
		t.Errorf("ceil: %+v", p)
	}
	refused := map[string][]optCount{
		"unknown label": {{"Senior", 3}},
		"repeated":      {{"Adult", 1}, {"Adult", 2}},
		"short":         {{"Adult", 2}},
		"zero count":    {{"Adult", 3}, {"Child", 0}},
	}
	for name, c := range refused {
		if _, _, ok := expPlanQty(x, c, start, 3, s); ok {
			t.Errorf("%s accepted", name)
		}
	}
	free := &expView{ID: 9, Name: "Guided tour", PerPerson: 0, Options: []priceOption{{"Free", 0}}}
	if _, _, ok := expPlanQty(free, []optCount{{"Free", 3}}, start, 3, s); ok {
		t.Error("an all-free split accepted")
	}
	big := &expView{ID: 9, Name: "Guided tour", PerPerson: maxTotalCents, Options: nil}
	if _, _, ok := expPlanQty(big, []optCount{{"", 2}}, start, 2, s); ok {
		t.Error("a total above the cap accepted")
	}
}

func TestExpPlanQtyLines(t *testing.T) {
	s := engineSettings{Currency: "EUR"}
	start := time.Date(2027, 3, 1, 18, 0, 0, 0, time.UTC)
	x := &expView{ID: 9, Name: "Guided tour", PerPerson: 2500, Options: []priceOption{{"Adult", 2500}, {"Child", 0}}}
	p, lines, ok := expPlanQty(x, []optCount{{"Adult", 2}, {"Child", 1}}, start, 3, s)
	if !ok || p.PayCents != 5000 || len(lines) != 1 || lines[0].Qty != 2 {
		t.Errorf("zero-price row sent: %+v %+v", p, lines)
	}
	long := &expView{ID: 9, Name: strings.Repeat("é", 200), PerPerson: 100}
	_, lines, _ = expPlanQty(long, []optCount{{"", 1}}, start, 1, s)
	if len(lines) != 1 || len(lines[0].Name) > 250 || !strings.HasSuffix(lines[0].Name, "é") {
		t.Errorf("name %q", lines[0].Name)
	}
}
