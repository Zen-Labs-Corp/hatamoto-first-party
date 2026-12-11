package main

import (
	"reflect"
	"strings"
	"testing"
)

const zonesJSON = `[
 {"id":1,"name":"UK","countries":["GB","gb","IE"],"rates":[
   {"key":"std","name":"Standard","amount":495,"free_over":5000,"days_min":2,"days_max":4},
   {"key":"","name":"No key","amount":100},
   {"key":"neg","name":"Negative","amount":-1},
   {"key":"exp","name":"Express","amount":995,"free_over":8000}],
  "regions":[{"kind":"postcode","code":"BT","mode":"exclude"},{"kind":"bad","code":"x","mode":"include"}]},
 {"id":0,"name":"Broken","countries":["GB"],"rates":[],"regions":[]},
 {"id":3,"name":"  ","countries":["GB"],"rates":[],"regions":[]},
 {"id":4,"name":"World","countries":["GB","US"],"rates":[{"key":"w","name":"World","amount":1500}],"regions":[]}]`

func zoneHost(t *testing.T, settings string) *fakeHost {
	h := newFakeHost(t)
	h.settings = settings
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlZones:
			return zonesJSON, nil
		case sqlPickups:
			return `[{"id":1,"name":"Shop","address":"1 High St"},{"id":2,"name":" "},{"id":3,"name":"B"},{"id":4,"name":"C"},{"id":5,"name":"D"}]`, nil
		}
		return "null", nil
	}
	return h
}

func TestZonesSkipMalformedRows(t *testing.T) {
	h := zoneHost(t, "{}")
	zs, err := loadZones()
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 || zs[0].ID != 1 || zs[1].ID != 4 {
		t.Fatalf("zones = %+v", zs)
	}
	if !reflect.DeepEqual(zs[0].Countries, []string{"GB", "IE"}) {
		t.Errorf("countries = %v, want lower-case code dropped", zs[0].Countries)
	}
	if len(zs[0].Rates) != 2 || zs[0].Rates[1].Key != "exp" {
		t.Errorf("rates = %+v, want std and exp only", zs[0].Rates)
	}
	if len(zs[0].Regions) != 1 || zs[0].Regions[0].Code != "BT" {
		t.Errorf("regions = %+v", zs[0].Regions)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestZoneForPrecedence(t *testing.T) {
	zoneHost(t, "{}")
	zs, _ := loadZones()
	if z, ok := zoneFor(zs, "GB"); !ok || z.ID != 1 {
		t.Errorf("GB = %+v %v, want the first zone by position", z, ok)
	}
	if z, ok := zoneFor(zs, "US"); !ok || z.ID != 4 {
		t.Errorf("US = %+v %v", z, ok)
	}
	if _, ok := zoneFor(zs, "FR"); ok {
		t.Error("FR served")
	}
}

func TestPickupsCapAndSkip(t *testing.T) {
	h := zoneHost(t, "{}")
	ps, err := loadPickups()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != maxPickups || ps[0].Name != "Shop" || ps[1].Name != "B" {
		t.Errorf("pickups = %+v", ps)
	}
	assertGuardWords(t, h.calls[0].sql)
	if !strings.Contains(sqlPickups, "LIMIT "+maxPickupsText) || maxPickupsText != "3" || maxPickups != 3 {
		t.Error("the statement limit and maxPickups disagree")
	}
}

func TestHomeZoneFreeOver(t *testing.T) {
	zoneHost(t, `{"shop_country":"GB"}`)
	th, name, ok := homeZoneFreeOver()
	if !ok || th != 5000 || name != "UK" {
		t.Errorf("got %d %q %v, want the lowest threshold 5000 of UK", th, name, ok)
	}
	zoneHost(t, `{"shop_country":"US"}`)
	if _, _, ok := homeZoneFreeOver(); ok {
		t.Error("a zone without a threshold shows a gap")
	}
	zoneHost(t, `{"shop_country":"FR"}`)
	if _, _, ok := homeZoneFreeOver(); ok {
		t.Error("no zone for the country shows a gap")
	}
}

func TestZonesRateKinds(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `[{"id":1,"name":"UK","countries":["GB"],"rates":[
 {"key":"old","name":"Old","amount":495,"free_over":5000,"days_min":2,"days_max":4},
 {"key":"w","name":"By weight","kind":"weight","amount":0,"bands":[{"from":0,"to":1000,"price":300},{"from":1000,"to":0,"price":600}]},
 {"key":"badbands","name":"Bad bands","kind":"value","bands":[{"from":5,"to":0,"price":1}]},
 {"key":"closedlast","name":"Closed last","kind":"weight","bands":[{"from":0,"to":1000,"price":300},{"from":1000,"to":30000,"price":600}]},
 {"key":"badkind","name":"Bad kind","kind":"volume","amount":1},
 {"key":"badpc","name":"Bad postcode","amount":1,"postcodes":["L!"]},
 {"key":"local","name":"Local","amount":200,"postcodes":["ls1","LS 2"],"min_order":2000}]}]`, nil
	}
	zs, err := loadZones()
	if err != nil || len(zs) != 1 {
		t.Fatalf("zones = %v, %v", zs, err)
	}
	rs := zs[0].Rates
	if len(rs) != 3 || rs[0].Key != "old" || rs[1].Key != "w" || rs[2].Key != "local" {
		t.Fatalf("rates = %+v, want old, w and local", rs)
	}
	if rs[0].Kind != "flat" || rs[0].Amount != 495 || rs[0].FreeOver != 5000 || len(rs[0].Bands) != 0 {
		t.Errorf("0.1 rate = %+v, want flat as before", rs[0])
	}
	if rs[1].Kind != "weight" || len(rs[1].Bands) != 2 {
		t.Errorf("weight rate = %+v", rs[1])
	}
	if rs[2].MinOrder != 2000 || strings.Join(rs[2].Postcodes, ",") != "LS1,LS2" {
		t.Errorf("local rate = %+v", rs[2])
	}
}
