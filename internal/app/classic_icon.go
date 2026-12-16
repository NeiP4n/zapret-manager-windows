package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
)

// The classic tray mark follows the panel accent. Render at the requested
// physical size so the shell does not have to shrink the executable icon.
func ClassicIconPNG(accent string, size int) ([]byte, error) {
	if size < 8 || size > 256 {
		size = 16
	}
	value := strings.TrimPrefix(accent, "#")
	n, err := strconv.ParseUint(value, 16, 24)
	if err != nil || len(value) != 6 {
		n = 0xefa383
	}
	fg := color.NRGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}
	im := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, count uint32
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := (float64(x) + (float64(sx)+.5)/samples) / float64(size)
					py := (float64(y) + (float64(sy)+.5)/samples) / float64(size)
					// Signed distance to a rounded square, with a transparent margin.
					qx, qy := math.Max(math.Abs(px-.5)-.27, 0), math.Max(math.Abs(py-.5)-.27, 0)
					if math.Hypot(qx, qy) > .21 {
						continue
					}
					// One continuous Z outline. The diagonal meets the inner
					// edges of the bars without protruding beyond their ends.
					inBar := px >= .29 && px <= .71 && ((py >= .265 && py <= .355) || (py >= .645 && py <= .735))
					shift := (py - .355) * .28 / .29
					diag := py >= .355 && py <= .645 && px >= .57-shift && px <= .71-shift
					c := color.NRGBA{R: uint8(36 + 34*(1-py)), G: uint8(31 + 22*(1-py)), B: uint8(29 + 17*(1-py)), A: 255}
					if inBar || diag {
						c = fg
					}
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					count++
				}
			}
			if count != 0 {
				im.SetNRGBA(x, y, color.NRGBA{uint8(r / count), uint8(g / count), uint8(b / count), uint8(count * 255 / (samples * samples))})
			}
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, im)
	return out.Bytes(), err
}
