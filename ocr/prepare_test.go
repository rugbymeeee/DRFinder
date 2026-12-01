package ocr

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"

	"golang.org/x/image/draw"
)

// sample dessine une « page » : fond clair bruité, texte gris, tampon rouge semi-transparent.
func sample(w, h int) *image.NRGBA {
	r := rand.New(rand.NewSource(1))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(230 + r.Intn(25))
			c := color.NRGBA{v, v, v, 255}
			if (y/7)%3 == 0 && x%11 < 8 {
				c = color.NRGBA{40, 40, 40, 255}
			}
			if x > w/3 && x < 2*w/3 && y > h/3 && y < h/2 {
				c = color.NRGBA{200, 20, 30, uint8(120 + r.Intn(135))}
			}
			if x < 5 {
				c.A = 0 // bord transparent
			}
			m.Set(x, y, c)
		}
	}
	return m
}

// variants renvoie la même image sous les formats rencontrés en pratique.
func variants(t *testing.T) map[string]image.Image {
	src := sample(320, 240)
	out := map[string]image.Image{"nrgba": src}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, image.Point{}, draw.Src)
	out["rgba"] = rgba
	var buf bytes.Buffer
	jpeg.Encode(&buf, src, &jpeg.Options{Quality: 90})
	j, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := j.(*image.YCbCr); !ok {
		t.Fatalf("JPEG décodé en %T", j)
	}
	out["ycbcr"] = j
	pal := image.NewPaletted(src.Bounds(), palette.Plan9)
	draw.Draw(pal, pal.Bounds(), src, image.Point{}, draw.Src)
	out["paletted"] = pal
	g := image.NewGray(src.Bounds())
	draw.Draw(g, g.Bounds(), src, image.Point{}, draw.Src)
	out["gray"] = g
	sub := image.NewNRGBA(image.Rect(10, 20, 330, 260)) // origine non nulle
	draw.Draw(sub, sub.Bounds(), src, image.Point{}, draw.Src)
	out["nrgba-decalee"] = sub
	return out
}

// Ancienne méthode (version 1.3 avant optimisation) : draw sur fond blanc.
func refGray(src image.Image) *image.Gray {
	b := src.Bounds()
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(g, g.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(g, g.Bounds(), src, b.Min, draw.Over)
	return g
}

func TestPrepareMatchesReference(t *testing.T) {
	for name, img := range variants(t) {
		got := Prepare(img)
		want := median3(refGray(img))
		if MinOCRWidth > want.Rect.Dx() { // même agrandissement
			s := min(float64(MinOCRWidth)/float64(want.Rect.Dx()), 4)
			big := image.NewGray(image.Rect(0, 0, int(float64(want.Rect.Dx())*s), int(float64(want.Rect.Dy())*s)))
			draw.CatmullRom.Scale(big, big.Bounds(), want, want.Bounds(), draw.Src, nil)
			want = big
		}
		if got.Img.Rect != want.Rect {
			t.Fatalf("%s : taille %v, attendu %v", name, got.Img.Rect, want.Rect)
		}
		worst := 0
		for i := range want.Pix {
			d := int(got.Img.Pix[i]) - int(want.Pix[i])
			worst = max(worst, d, -d)
		}
		if worst > 2 {
			t.Errorf("%s : écart de gris jusqu'à %d (tolérance 2)", name, worst)
		}
	}
}

func TestStampMaskMatchesReference(t *testing.T) {
	for name, img := range variants(t) {
		b := img.Bounds()
		ref := 0 // pixels « colorés » selon l'ancienne méthode
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				if max(r, g, bl)-min(r, g, bl) > 0x5000 {
					ref++
				}
			}
		}
		px, got := rgbAt(img), 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl := px(x, y)
				if max(r, g, bl)-min(r, g, bl) >= 80 {
					got++
				}
			}
		}
		if d := got - ref; d > ref/200+2 || -d > ref/200+2 {
			t.Errorf("%s : %d pixels colorés, ancienne méthode %d", name, got, ref)
		}
		wantOK := ref >= 200 && ref <= b.Dx()*b.Dy()/3 // règle de StampMask
		if _, ok := StampMask(img); ok != wantOK {
			t.Errorf("%s : tampon détecté=%v, attendu %v", name, ok, wantOK)
		}
	}
}

// pngHeader fabrique un PNG dont l'en-tête annonce w×h pixels (sans les données).
func pngHeader(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2 // 8 bits, RVB
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestDecodeRefusesHugeImages(t *testing.T) {
	// 60 000 × 60 000 annoncés : décoder allouerait plus de 10 Go.
	if _, ok := Decode(pngHeader(60000, 60000)); ok {
		t.Fatal("image démesurée décodée")
	}
	var buf bytes.Buffer
	png.Encode(&buf, sample(64, 64))
	if _, ok := Decode(buf.Bytes()); !ok {
		t.Fatal("petite image refusée")
	}
}

func TestMed9(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 200000; i++ {
		var v [9]uint8
		for j := range v {
			v[j] = uint8(r.Intn(256))
			if i%3 == 0 {
				v[j] = uint8(r.Intn(3)) // beaucoup d'égalités
			}
		}
		s := v
		for a := 1; a < 9; a++ {
			for b := a; b > 0 && s[b] < s[b-1]; b-- {
				s[b], s[b-1] = s[b-1], s[b]
			}
		}
		if got := med9(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8]); got != s[4] {
			t.Fatalf("%v : médiane %d, attendu %d", v, got, s[4])
		}
	}
}
