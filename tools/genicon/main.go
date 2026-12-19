// genicon menggambar ikon aplikasi (PNG 256px) — dijalankan sekali: go run ./tools/genicon
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

type rgb struct{ r, g, b float64 }

func lerp(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func inRoundRect(x, y, x0, y0, x1, y1, rad float64) bool {
	cx := math.Max(x0+rad, math.Min(x, x1-rad))
	cy := math.Max(y0+rad, math.Min(y, y1-rad))
	return x >= x0 && x <= x1 && y >= y0 && y <= y1 && (x-cx)*(x-cx)+(y-cy)*(y-cy) <= rad*rad
}

func inEllipse(x, y, cx, cy, rx, ry float64) bool {
	dx, dy := (x-cx)/rx, (y-cy)/ry
	return dx*dx+dy*dy <= 1
}

var (
	top    = rgb{52, 211, 153}
	bottom = rgb{4, 120, 87}
	dark   = rgb{6, 46, 31}
	lid    = rgb{14, 80, 56}
	white  = rgb{255, 255, 255}
	green  = rgb{16, 185, 129}
)

// sample: warna + alfa di titik (x,y) dalam koordinat 0..256
func sample(x, y float64) (rgb, float64) {
	if !inRoundRect(x, y, 8, 8, 248, 248, 56) {
		return rgb{}, 0
	}
	c := lerp(top, bottom, y/256)

	// silinder database
	const cx, rx, ry, y0, y1 = 112.0, 66.0, 22.0, 66.0, 178.0
	body := (x >= cx-rx && x <= cx+rx && y >= y0 && y <= y1) || inEllipse(x, y, cx, y1, rx, ry)
	if body {
		c = dark
		for _, k := range []float64{104, 141} { // garis lengkung antar "piringan"
			if y > k && inEllipse(x, y, cx, k, rx, ry) && !inEllipse(x, y, cx, k-9, rx, ry) {
				c = lerp(dark, top, 0.55)
			}
		}
	}
	if inEllipse(x, y, cx, y0, rx, ry) {
		c = lid
		if !inEllipse(x, y, cx, y0, rx-10, ry-7) {
			c = lerp(lid, top, 0.35)
		}
	}

	// lencana panah (terowongan)
	const bx, by, br = 184.0, 182.0, 50.0
	d := math.Hypot(x-bx, y-by)
	if d <= br+7 {
		c = lerp(top, bottom, y/256) // cincin pemisah
	}
	if d <= br {
		c = white
		inShaft := x >= bx-26 && x <= bx+8 && math.Abs(y-by) <= 8
		inHead := x >= bx+2 && x <= bx+30 && math.Abs(y-by) <= (bx+30-x)*0.95
		if inShaft || inHead {
			c = green
		}
	}
	return c, 1
}

func main() {
	const size, ss = 256, 4
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var r, g, b, a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					c, al := sample(float64(px)+(float64(sx)+0.5)/ss, float64(py)+(float64(sy)+0.5)/ss)
					r, g, b, a = r+c.r*al, g+c.g*al, b+c.b*al, a+al
				}
			}
			if a > 0 {
				img.SetNRGBA(px, py, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / (ss * ss))})
			}
		}
	}
	f, _ := os.Create(os.Args[1])
	defer f.Close()
	png.Encode(f, img)
}
