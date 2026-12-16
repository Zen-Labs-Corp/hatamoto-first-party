package main

import (
	"math"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

func haversineM(lat1, lng1, lat2, lng2 float64) float64 {
	const earth = 6371000.0
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earth * math.Asin(math.Sqrt(a))
}

func TestPublicPointExactIsUnchanged(t *testing.T) {
	lat, lng, r := publicPoint("e1", 51.501234, -0.124567, "exact", 500)
	if lat != 51.501234 || lng != -0.124567 || r != 0 {
		t.Errorf("exact = %v %v %d", lat, lng, r)
	}
}

func TestPublicPointAreaMovesThePoint(t *testing.T) {
	for _, p := range [][2]float64{
		{51.501234, -0.124567}, {0, 0}, {-33.8688, 151.2093}, {89.99, 10}, {-89.99, -10},
		{10, 179.9999}, {10, -179.9999}, {90, 0}, {-90, 180},
	} {
		lat, lng, r := publicPoint("e1", p[0], p[1], "area", 500)
		if r != 500 {
			t.Errorf("radius = %d", r)
		}
		if lat == p[0] && lng == p[1] {
			t.Errorf("area point %v is the stored point", p)
		}
		if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			t.Errorf("point %v out of range: %v %v", p, lat, lng)
		}
	}
}

func TestPublicPointIsDeterministicPerID(t *testing.T) {
	a1, b1, _ := publicPoint("e1", 51.5012, -0.1245, "area", 500)
	a2, b2, _ := publicPoint("e1", 51.5012, -0.1245, "area", 500)
	if a1 != a2 || b1 != b2 {
		t.Error("same id and point gave different results")
	}
	a3, b3, _ := publicPoint("e2", 51.5012, -0.1245, "area", 500)
	if a1 == a3 && b1 == b3 {
		t.Error("different ids in one cell share a point")
	}
	if _, _, r := publicPoint("e1", 51.5, -0.12, "", 800); r != 800 {
		t.Errorf("empty precision must be area, radius %d", r)
	}
}

func TestPublicPointKeepsTruePointInsideCircle(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 1000; i++ {
		lat := rng.Float64()*160 - 80
		lng := rng.Float64()*360 - 180
		radius := 100 + rng.Intn(4901)
		id := strconv.Itoa(rng.Int())
		plat, plng, r := publicPoint(id, lat, lng, "area", radius)
		if d := haversineM(lat, lng, plat, plng); d > 0.96*float64(r)+3 {
			t.Fatalf("point %v,%v radius %d: %.0f m from the circle centre", lat, lng, radius, d)
		}
	}
}

func TestPublicPointOutputHidesStoredValue(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for i := 0; i < 200; i++ {
		lat := 40 + rng.Float64()*20
		lng := -5 + rng.Float64()*10
		plat, plng, r := publicPoint("id"+strconv.Itoa(i), lat, lng, "area", 500)
		out := formatGeo(plat, plng, r)
		for _, v := range []float64{lat, lng} {
			if s := strconv.FormatFloat(v, 'f', 5, 64); strings.Contains(out, s) {
				t.Fatalf("output %q holds the stored value %s", out, s)
			}
		}
	}
}

func TestFormatGeo(t *testing.T) {
	if got := formatGeo(51.50123, -0.12345, 500); got != "51.50123,-0.12345,500" {
		t.Errorf("formatGeo = %q", got)
	}
	if got := formatGeo(51.5, -0.1, 0); got != "51.5,-0.1,0" {
		t.Errorf("formatGeo = %q", got)
	}
}

func TestWrapLng(t *testing.T) {
	for in, want := range map[float64]float64{0: 0, 180: -180, -180: -180, 190: -170, -190: 170, 540: -180} {
		if got := wrapLng(in); got != want {
			t.Errorf("wrapLng(%v) = %v, want %v", in, got, want)
		}
	}
}
