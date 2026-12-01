package ocr

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
)

// MinOCRWidth : les petites images (tampons, logos) sont agrandies jusqu'à
// cette largeur, car les moteurs OCR lisent mal les caractères de moins de ~20 px.
const MinOCRWidth = 1600

// Prepared est une image décodée, en niveaux de gris, prête pour l'OCR.
type Prepared struct {
	Img   *image.Gray
	Small bool // image d'origine petite : probablement un tampon, d'où des essais en rotation
}

// Prepare passe l'image en niveaux de gris (sur fond blanc), retire le bruit
// (filtre médian 3×3, efficace sur les scans granuleux) puis l'agrandit si besoin.
func Prepare(src image.Image) Prepared {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := image.NewGray(image.Rect(0, 0, w, h))
	px := rgbAt(src)
	for y := 0; y < h; y++ {
		row := gray.Pix[y*gray.Stride : y*gray.Stride+w]
		for x := range row {
			r, g, bl := px(b.Min.X+x, b.Min.Y+y)
			// même pondération que color.GrayModel
			row[x] = uint8((19595*uint32(r) + 38470*uint32(g) + 7471*uint32(bl) + 1<<15) >> 16)
		}
	}
	gray = median3(gray)

	scale := 1.0
	if w < MinOCRWidth {
		scale = math.Min(float64(MinOCRWidth)/float64(w), 4)
	}
	if scale > 1 {
		big := image.NewGray(image.Rect(0, 0, int(float64(w)*scale), int(float64(h)*scale)))
		draw.CatmullRom.Scale(big, big.Bounds(), gray, gray.Bounds(), draw.Src, nil)
		gray = big
	}
	return Prepared{Img: gray, Small: w < 2000 && h < 2000}
}

// rgbAt renvoie une fonction de lecture rapide des pixels (rouge, vert, bleu sur
// 8 bits, composés sur fond blanc). image.Image.At alloue à chaque pixel : sur
// une page scannée (des dizaines de millions de pixels), l'accès direct aux
// formats courants (JPEG, PNG) est bien plus rapide.
func rgbAt(src image.Image) func(x, y int) (uint8, uint8, uint8) {
	switch m := src.(type) {
	case *image.YCbCr: // JPEG couleur
		return func(x, y int) (uint8, uint8, uint8) {
			return color.YCbCrToRGB(m.Y[m.YOffset(x, y)], m.Cb[m.COffset(x, y)], m.Cr[m.COffset(x, y)])
		}
	case *image.Gray: // JPEG ou PNG en niveaux de gris
		return func(x, y int) (uint8, uint8, uint8) {
			v := m.Pix[m.PixOffset(x, y)]
			return v, v, v
		}
	case *image.RGBA: // couleurs prémultipliées : c + (255 - alpha) compose sur blanc
		return func(x, y int) (uint8, uint8, uint8) {
			p := m.Pix[m.PixOffset(x, y):]
			w := 255 - p[3]
			return p[0] + w, p[1] + w, p[2] + w
		}
	case *image.NRGBA: // PNG avec transparence
		return func(x, y int) (uint8, uint8, uint8) {
			p := m.Pix[m.PixOffset(x, y):]
			a := uint32(p[3])
			over := func(c uint8) uint8 { return uint8((uint32(c)*a + 255*(255-a) + 127) / 255) }
			return over(p[0]), over(p[1]), over(p[2])
		}
	case *image.Paletted: // GIF, PNG à palette : conversion une fois par couleur
		var pal [256][3]uint8
		for i, c := range m.Palette {
			r, g, b, a := c.RGBA()
			w := 0xffff - a
			pal[i] = [3]uint8{uint8((r + w) >> 8), uint8((g + w) >> 8), uint8((b + w) >> 8)}
		}
		return func(x, y int) (uint8, uint8, uint8) {
			c := pal[m.Pix[m.PixOffset(x, y)]]
			return c[0], c[1], c[2]
		}
	default:
		return func(x, y int) (uint8, uint8, uint8) {
			r, g, b, a := src.At(x, y).RGBA()
			w := 0xffff - a
			return uint8((r + w) >> 8), uint8((g + w) >> 8), uint8((b + w) >> 8)
		}
	}
}

// median3 applique un filtre médian 3×3 (supprime les points de bruit isolés).
func median3(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	out := image.NewGray(g.Rect)
	copy(out.Pix, g.Pix)
	for y := 1; y < h-1; y++ {
		up, mid, down := g.Pix[(y-1)*g.Stride:], g.Pix[y*g.Stride:], g.Pix[(y+1)*g.Stride:]
		dst := out.Pix[y*out.Stride:]
		for x := 1; x < w-1; x++ {
			dst[x] = med9(up[x-1], up[x], up[x+1], mid[x-1], mid[x], mid[x+1], down[x-1], down[x], down[x+1])
		}
	}
	return out
}

// med9 : médiane de 9 valeurs par un réseau de 19 comparaisons fixes
// (sans branchement), bien plus rapide qu'un tri à chaque pixel.
func med9(p0, p1, p2, p3, p4, p5, p6, p7, p8 uint8) uint8 {
	p1, p2 = min(p1, p2), max(p1, p2)
	p4, p5 = min(p4, p5), max(p4, p5)
	p7, p8 = min(p7, p8), max(p7, p8)
	p0, p1 = min(p0, p1), max(p0, p1)
	p3, p4 = min(p3, p4), max(p3, p4)
	p6, p7 = min(p6, p7), max(p6, p7)
	p1, p2 = min(p1, p2), max(p1, p2)
	p4, p5 = min(p4, p5), max(p4, p5)
	p7, p8 = min(p7, p8), max(p7, p8)
	p0, p3 = min(p0, p3), max(p0, p3)
	p5, p8 = min(p5, p8), max(p5, p8)
	p4, p7 = min(p4, p7), max(p4, p7)
	p3, p6 = min(p3, p6), max(p3, p6)
	p1, p4 = min(p1, p4), max(p1, p4)
	p2, p5 = min(p2, p5), max(p2, p5)
	p4, p7 = min(p4, p7), max(p4, p7)
	p4, p2 = min(p4, p2), max(p4, p2)
	p6, p4 = min(p6, p4), max(p6, p4)
	p4, p2 = min(p4, p2), max(p4, p2)
	return p4
}

// Rotate tourne l'image de deg degrés (fond blanc, interpolation bilinéaire).
func Rotate(src *image.Gray, deg float64) *image.Gray {
	rad := deg * math.Pi / 180
	sin, cos := math.Sin(rad), math.Cos(rad)
	w, h := float64(src.Rect.Dx()), float64(src.Rect.Dy())
	nw := int(math.Abs(w*cos) + math.Abs(h*sin))
	nh := int(math.Abs(w*sin) + math.Abs(h*cos))
	dst := image.NewGray(image.Rect(0, 0, nw, nh))
	cx, cy := w/2, h/2
	ncx, ncy := float64(nw)/2, float64(nh)/2
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			dx, dy := float64(x)-ncx, float64(y)-ncy
			sx := cos*dx + sin*dy + cx
			sy := -sin*dx + cos*dy + cy
			dst.Pix[y*dst.Stride+x] = bilinear(src, sx, sy)
		}
	}
	return dst
}

func bilinear(g *image.Gray, x, y float64) uint8 {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	if x0 < 0 || y0 < 0 || x0+1 >= g.Rect.Dx() || y0+1 >= g.Rect.Dy() {
		return 255
	}
	fx, fy := x-float64(x0), y-float64(y0)
	p := func(xx, yy int) float64 { return float64(g.Pix[yy*g.Stride+xx]) }
	v := p(x0, y0)*(1-fx)*(1-fy) + p(x0+1, y0)*fx*(1-fy) + p(x0, y0+1)*(1-fx)*fy + p(x0+1, y0+1)*fx*fy
	return uint8(v + 0.5)
}

// PNG encode une image en PNG (sans compression lourde : c'est un fichier temporaire).
func PNG(img image.Image) []byte {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	enc.Encode(&buf, img)
	return buf.Bytes()
}

// StampMask isole l'encre de couleur (tampons rouges, bleus...) : les pixels
// saturés deviennent noirs sur fond blanc, le texte noir et gris disparaît.
// L'image est recadrée sur la zone colorée. ok=false s'il n'y a pas assez de couleur.
func StampMask(src image.Image) (*image.Gray, bool) {
	b := src.Bounds()
	px := rgbAt(src)
	minX, minY, maxX, maxY, n := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y, 0
	colored := func(x, y int) bool {
		r, g, bl := px(x, y)
		return max(r, g, bl)-min(r, g, bl) >= 80 // saturation suffisante
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if colored(x, y) {
				n++
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	if n < 200 || n > b.Dx()*b.Dy()/3 { // pas de couleur, ou photo en couleur
		return nil, false
	}
	const pad = 20
	w, h := maxX-minX+1+2*pad, maxY-minY+1+2*pad
	m := image.NewGray(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = 255
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if colored(x, y) {
				m.Pix[(y-minY+pad)*m.Stride+(x-minX+pad)] = 0
			}
		}
	}
	if w < MinOCRWidth/2 {
		s := math.Min(float64(MinOCRWidth/2)/float64(w), 4)
		big := image.NewGray(image.Rect(0, 0, int(float64(w)*s), int(float64(h)*s)))
		draw.CatmullRom.Scale(big, big.Bounds(), m, m.Bounds(), draw.Src, nil)
		m = big
	}
	return m, true
}
