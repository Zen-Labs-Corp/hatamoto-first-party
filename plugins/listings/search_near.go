package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var nearRe = regexp.MustCompile(`^-?\d{1,3}(\.\d{1,8})?,-?\d{1,3}(\.\d{1,8})?$`)

// parseNear reads the near query key, "lat,lng": rounded to 3 decimals
// (about 100 m), nil when malformed or out of range. The value is never
// stored or logged.
func parseNear(v string) *[2]float64 {
	if !nearRe.MatchString(v) {
		return nil
	}
	var parts [2]string
	for i, c := range v {
		if c == ',' {
			parts = [2]string{v[:i], v[i+1:]}
		}
	}
	lat, err1 := strconv.ParseFloat(parts[0], 64)
	lng, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || math.Abs(lat) > 90 || math.Abs(lng) > 180 {
		return nil
	}
	return &[2]float64{round3(lat), round3(lng)}
}

func round3(v float64) float64 {
	r := math.Round(v*1000) / 1000
	if r == 0 {
		return 0 // no negative zero
	}
	return r
}

// nearText is the near key of a link.
func nearText(n [2]float64) string {
	return strconv.FormatFloat(n[0], 'f', 3, 64) + "," + strconv.FormatFloat(n[1], 'f', 3, 64)
}

// greatCircleM is the haversine distance in metres.
func greatCircleM(lat1, lng1, lat2, lng2 float64) float64 {
	const earthM = 6371008.8
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthM * math.Asin(math.Min(1, math.Sqrt(a)))
}

// distanceText is the distance of a card in the spec's unit, "" when the text
// has no template for it.
func distanceText(m float64, spec searchSpec) string {
	v := m / 1000
	if spec.Units == "mi" {
		v = m / 1609.344
	}
	return strings.ReplaceAll(spec.Text[spec.Units], "{d}", strconv.FormatFloat(v, 'f', 1, 64))
}
