package main

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"strconv"
)

const metresPerDegree = 111320.0

// publicPoint is the only way a coordinate leaves the plugin. exact: the point
// as stored, radius 0. area (and anything else): the centre of a grid cell of
// radiusM metres plus a deterministic offset of at most radiusM/4 from
// sha256(id), rounded to 5 decimals; the stored point stays inside the circle
// of radius radiusM around the result.
func publicPoint(id string, lat, lng float64, precision string, radiusM int) (float64, float64, int) {
	if precision == "exact" {
		return lat, lng, 0
	}
	r := float64(radiusM)
	dLat := r / metresPerDegree
	cLat := (math.Floor(lat/dLat) + 0.5) * dLat
	dLng := r / (metresPerDegree * lngScale(cLat))
	cLng := (math.Floor(lng/dLng) + 0.5) * dLng
	h := sha256.Sum256([]byte(id))
	ang := float64(binary.BigEndian.Uint16(h[0:2])) / 65536 * 2 * math.Pi
	dist := float64(binary.BigEndian.Uint16(h[2:4])) / 65536 * r / 4
	cLat += dist * math.Cos(ang) / metresPerDegree
	cLng += dist * math.Sin(ang) / (metresPerDegree * lngScale(cLat))
	return round5(clampLat(cLat)), round5(wrapLng(cLng)), radiusM
}

// lngScale is the cosine of the latitude, kept away from 0 near the poles.
func lngScale(lat float64) float64 {
	return math.Max(math.Cos(lat*math.Pi/180), 0.01)
}

func round5(v float64) float64 { return math.Round(v*1e5) / 1e5 }

func clampLat(v float64) float64 { return math.Max(-90, math.Min(90, v)) }

// wrapLng folds a longitude into -180..180.
func wrapLng(v float64) float64 {
	v = math.Mod(v+180, 360)
	if v < 0 {
		v += 360
	}
	return v - 180
}

// formatGeo is the text form the geo func returns: "lat,lng,radius".
func formatGeo(lat, lng float64, r int) string {
	return strconv.FormatFloat(round5(lat), 'f', -1, 64) + "," +
		strconv.FormatFloat(round5(lng), 'f', -1, 64) + "," + strconv.Itoa(r)
}
