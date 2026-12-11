package main

import (
	"bytes"
	"encoding/base64"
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
