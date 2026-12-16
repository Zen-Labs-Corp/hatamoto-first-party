package main

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"image/png"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
)

// qrSize is the side of a poster code in pixels: large enough to print.
const qrSize = 512

// qrPNG draws content as a QR code of size x size pixels.
func qrPNG(content string, size int) ([]byte, error) {
	bc, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return nil, err
	}
	bc, err = barcode.Scale(bc, size, size)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, bc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// qrDataURI is the code as a data: URI for the admin card, "" when it cannot
// be drawn.
func qrDataURI(content string) string {
	b, err := qrPNG(content, qrSize)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}

// qrGrid is the code as rows of cell classes, "tb-qb" for a dark module and
// "tb-qw" for a light one, for a section that cannot carry an image (the host
// refuses a data: URL in markup). nil when the code cannot be drawn.
func qrGrid(content string) []map[string]any {
	bc, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return nil
	}
	r := bc.Bounds()
	rows := make([]map[string]any, 0, r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		cells := make([]string, 0, r.Dx())
		for x := r.Min.X; x < r.Max.X; x++ {
			if bc.At(x, y) == color.Black {
				cells = append(cells, "tb-qb")
			} else {
				cells = append(cells, "tb-qw")
			}
		}
		rows = append(rows, map[string]any{"cells": cells})
	}
	return rows
}
