// Package imaging проверяет картинку по содержимому, уменьшает и пересохраняет из одних пикселей:
// EXIF с местом съёмки, XMP и всё приписанное к файлу в новый не попадает.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif" // первый кадр
	"image/jpeg"
	"image/png"
	"sync"

	_ "golang.org/x/image/bmp" // чтение
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxPixels = 40_000_000
	side      = 1600
	thumbSide = 360
)

var (
	// ErrBad — это не картинка или файл повреждён.
	ErrBad = errors.New("image_bad")
	// ErrBig — слишком много пикселей.
	ErrBig = errors.New("image_big")
)

// one — по одной: большая картинка в памяти занимает сотню мегабайт.
var one sync.Mutex

func fit(src image.Image, limit int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if m := max(w, h); m > limit {
		w, h = max(1, w*limit/m), max(1, h*limit/m)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func encode(im *image.NRGBA, quality int) ([]byte, error) {
	var out bytes.Buffer
	if im.Opaque() {
		err := jpeg.Encode(&out, im, &jpeg.Options{Quality: quality})
		return out.Bytes(), err
	}
	err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, im)
	return out.Bytes(), err
}

// Process возвращает картинку, миниатюру и размер.
func Process(raw []byte) (img, thumb []byte, w, h int, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, 0, 0, ErrBad
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, nil, 0, 0, ErrBig
	}
	one.Lock()
	defer one.Unlock()
	defer func() {
		if recover() != nil { // битый файл может уронить разборщик
			img, thumb, w, h, err = nil, nil, 0, 0, ErrBad
		}
	}()
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, 0, 0, ErrBad
	}
	full := fit(src, side)
	if format == "jpeg" {
		full = orient(full, orientation(raw))
	}
	if img, err = encode(full, 84); err != nil {
		return nil, nil, 0, 0, err
	}
	if thumb, err = encode(fit(full, thumbSide), 78); err != nil {
		return nil, nil, 0, 0, err
	}
	return img, thumb, full.Rect.Dx(), full.Rect.Dy(), nil
}

// orientation читает поворот из EXIF; 1 — как есть.
func orientation(raw []byte) int {
	for i := 2; i+4 <= len(raw) && raw[i] == 0xFF; {
		size := int(raw[i+2])<<8 | int(raw[i+3])
		if raw[i+1] == 0xDA || size < 2 || i+2+size > len(raw) {
			return 1
		}
		seg := raw[i+4 : i+2+size]
		if raw[i+1] == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder = binary.LittleEndian
			if string(t[:2]) == "MM" {
				bo = binary.BigEndian
			}
			at := int(bo.Uint32(t[4:]))
			if at < 8 || at+2 > len(t) {
				return 1
			}
			for k := 0; k < int(bo.Uint16(t[at:])); k++ {
				e := at + 2 + k*12
				if e+12 > len(t) {
					return 1
				}
				if bo.Uint16(t[e:]) == 0x0112 {
					if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
						return o
					}
					return 1
				}
			}
			return 1
		}
		i += 2 + size
	}
	return 1
}

func orient(src *image.NRGBA, o int) *image.NRGBA {
	if o == 1 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			default:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):][:4], src.Pix[src.PixOffset(x, y):][:4])
		}
	}
	return dst
}

// Clean проверяет картинку, поворачивает по EXIF, уменьшает до limit и собирает заново:
// фотография остаётся JPEG, остальное — PNG.
func Clean(raw []byte, limit int) (out []byte, mime string, w, h int, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", 0, 0, ErrBad
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, "", 0, 0, ErrBig
	}
	one.Lock()
	defer one.Unlock()
	defer func() {
		if recover() != nil {
			out, mime, w, h, err = nil, "", 0, 0, ErrBad
		}
	}()
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", 0, 0, ErrBad
	}
	im := fit(src, limit)
	if format == "jpeg" {
		im = orient(im, orientation(raw))
	}
	var buf bytes.Buffer
	mime = "image/png"
	if (format == "jpeg" || format == "webp") && im.Opaque() {
		mime = "image/jpeg"
		err = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&buf, im)
	}
	return buf.Bytes(), mime, im.Rect.Dx(), im.Rect.Dy(), err
}

// Size — размер и формат картинки без полной распаковки.
func Size(raw []byte) (w, h int, format string, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	return cfg.Width, cfg.Height, format, err
}
