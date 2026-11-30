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

// Prepare décode l'image, la passe en niveaux de gris, retire le bruit
// (filtre médian 3×3, efficace sur les scans granuleux) puis l'agrandit si besoin.
// ok=false si le format n'est pas décodable : on passe alors les octets bruts à l'OCR.
func Prepare(data []byte) (p Prepared, ok bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return p, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	gray := image.NewGray(image.Rect(0, 0, w, h))
	// fond blanc pour les PNG transparents
	draw.Draw(gray, gray.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(gray, gray.Bounds(), src, b.Min, draw.Over)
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
	return Prepared{Img: gray, Small: w < 2000 && h < 2000}, true
}

// median3 applique un filtre médian 3×3 (supprime les points de bruit isolés).
func median3(g *image.Gray) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	out := image.NewGray(g.Rect)
	copy(out.Pix, g.Pix)
	var win [9]uint8
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			k := 0
			for dy := -1; dy <= 1; dy++ {
				row := (y+dy)*g.Stride + x
				win[k], win[k+1], win[k+2] = g.Pix[row-1], g.Pix[row], g.Pix[row+1]
				k += 3
			}
			// tri par insertion de 9 valeurs
			for i := 1; i < 9; i++ {
				for j := i; j > 0 && win[j] < win[j-1]; j-- {
					win[j], win[j-1] = win[j-1], win[j]
				}
			}
			out.Pix[y*out.Stride+x] = win[4]
		}
	}
	return out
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
func StampMask(data []byte) (*image.Gray, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	minX, minY, maxX, maxY, n := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y, 0
	colored := func(x, y int) bool {
		r, g, bl, _ := src.At(x, y).RGBA()
		hi, lo := max(r, g, bl), min(r, g, bl)
		return hi-lo > 0x5000 // saturation suffisante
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
