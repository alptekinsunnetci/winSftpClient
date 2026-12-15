// Copyright (c) 2025 <Alptekin Sünnetci - https://alptekin.sunnetci.net>

// mkicon draws the application icon and writes it as a multi-size .ico file.
//
//	go run ./tools/mkicon build/app.ico
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
)

func main() {
	out := "build/app.ico"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	var images [][]byte
	for _, s := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, render(s)); err != nil {
			log.Fatal(err)
		}
		images = append(images, buf.Bytes())
	}

	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		dim := byte(s)
		if s >= 256 {
			dim = 0
		}
		binary.Write(&ico, binary.LittleEndian, struct {
			W, H, Colors, Reserved byte
			Planes, BPP            uint16
			Size, Offset           uint32
		}{dim, dim, 0, 0, 1, 32, uint32(len(images[i])), uint32(offset)})
		offset += len(images[i])
	}
	for _, img := range images {
		ico.Write(img)
	}
	os.MkdirAll(filepath.Dir(out), 0o755)
	if err := os.WriteFile(out, ico.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

// render draws the icon at size px using 4x4 supersampling: a blue rounded
// square with an up arrow (upload) and a down arrow (download).
func render(px int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	const ss = 4
	for y := 0; y < px; y++ {
		for x := 0; x < px; x++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := (float64(x) + (float64(sx)+0.5)/ss) / float64(px)
					v := (float64(y) + (float64(sy)+0.5)/ss) / float64(px)
					c, alpha := shade(u, v)
					r += c[0] * alpha
					g += c[1] * alpha
					b += c[2] * alpha
					a += alpha
				}
			}
			n := float64(ss * ss)
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(math.Round(r / a)),
					G: uint8(math.Round(g / a)),
					B: uint8(math.Round(b / a)),
					A: uint8(math.Round(a / n * 255)),
				})
			}
		}
	}
	return img
}

// shade returns the colour and coverage at normalised coordinates (u, v).
func shade(u, v float64) ([3]float64, float64) {
	const m, radius = 0.04, 0.2
	if !inRoundedRect(u, v, m, m, 1-m, 1-m, radius) {
		return [3]float64{}, 0
	}
	// vertical gradient #2F8BF0 → #1555B5
	t := (v - m) / (1 - 2*m)
	bg := [3]float64{47 + (21-47)*t, 139 + (85-139)*t, 240 + (181-240)*t}
	white := [3]float64{255, 255, 255}

	if arrow(u, v, 0.34, true) || arrow(u, v, 0.66, false) {
		return white, 1
	}
	return bg, 1
}

func inRoundedRect(u, v, x0, y0, x1, y1, r float64) bool {
	if u < x0 || u > x1 || v < y0 || v > y1 {
		return false
	}
	cx := math.Max(x0+r, math.Min(u, x1-r))
	cy := math.Max(y0+r, math.Min(v, y1-r))
	return (u-cx)*(u-cx)+(v-cy)*(v-cy) <= r*r
}

// arrow tests a vertical arrow centred at cx; up points to the top.
func arrow(u, v, cx float64, up bool) bool {
	const top, bottom = 0.2, 0.8
	const headLen, headHalf, stemHalf = 0.24, 0.15, 0.055
	if !up {
		v = top + bottom - v // mirror vertically
	}
	if v < top || v > bottom {
		return false
	}
	if v <= top+headLen {
		half := headHalf * (v - top) / headLen
		return math.Abs(u-cx) <= half
	}
	return math.Abs(u-cx) <= stemHalf
}
