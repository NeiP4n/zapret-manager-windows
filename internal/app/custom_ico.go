package app

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
)

// CustomIconICO builds alpha-correct DIB frames at the sizes used by the shell.
func CustomIconICO(data []byte) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil || src.Bounds().Dx() != 256 || src.Bounds().Dy() != 256 {
		return nil, fmt.Errorf("ожидается PNG 256 × 256")
	}
	type frame struct {
		size int
		data []byte
	}
	frames := []frame{}
	for _, size := range []int{16, 20, 24, 28, 32, 36, 40, 44, 48, 64, 128, 256} {
		if size == 256 {
			frames = append(frames, frame{size, data})
			continue
		}
		im := resizeIcon(src, size)
		if size <= 48 {
			frames = append(frames, frame{size, iconDIB(im)})
		} else {
			var b bytes.Buffer
			if err := png.Encode(&b, im); err != nil {
				return nil, err
			}
			frames = append(frames, frame{size, b.Bytes()})
		}
	}
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	put(uint16(0))
	put(uint16(1))
	put(uint16(len(frames)))
	off := 6 + 16*len(frames)
	for _, f := range frames {
		put([4]byte{byte(f.size % 256), byte(f.size % 256), 0, 0})
		put(uint16(1))
		put(uint16(32))
		put(uint32(len(f.data)))
		put(uint32(off))
		off += len(f.data)
	}
	for _, f := range frames {
		b.Write(f.data)
	}
	return b.Bytes(), nil
}
func resizeIcon(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	// Average premultiplied samples, then convert to straight alpha.
	const samples = 4
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if x == 0 || y == 0 || x == size-1 || y == size-1 {
				continue
			}
			var r, g, b, a uint64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					xx := (x*samples + sx) * 256 / (size * samples)
					yy := (y*samples + sy) * 256 / (size * samples)
					rr, gg, bb, aa := src.At(xx, yy).RGBA()
					r += uint64(rr)
					g += uint64(gg)
					b += uint64(bb)
					a += uint64(aa)
				}
			}
			if a == 0 {
				continue
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i] = byte(r * 255 / a)
			dst.Pix[i+1] = byte(g * 255 / a)
			dst.Pix[i+2] = byte(b * 255 / a)
			dst.Pix[i+3] = byte(a / (samples * samples * 257))
			if dst.Pix[i+3] == 0 {
				dst.Pix[i] = 0
				dst.Pix[i+1] = 0
				dst.Pix[i+2] = 0
			}
		}
	}
	return dst
}
func iconDIB(im *image.NRGBA) []byte {
	size := im.Bounds().Dx()
	stride := (size + 31) / 32 * 4
	mask := make([]byte, stride*size)
	var b bytes.Buffer
	put := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	put(uint32(40))
	put(int32(size))
	put(int32(size * 2))
	put(uint16(1))
	put(uint16(32))
	put(uint32(0))
	put(uint32(size*size*4 + len(mask)))
	for i := 0; i < 4; i++ {
		put(uint32(0))
	}
	for y := size - 1; y >= 0; y-- {
		for x := 0; x < size; x++ {
			i := im.PixOffset(x, y)
			p := im.Pix[i : i+4]
			b.Write([]byte{p[2], p[1], p[0], p[3]})
			if p[3] == 0 {
				mask[(size-1-y)*stride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	b.Write(mask)
	return b.Bytes()
}
