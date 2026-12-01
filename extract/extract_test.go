package extract

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func pngHeader(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 0
	binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestImageSet(t *testing.T) {
	var s imageSet
	s.add(Image{Data: pngOf(20, 20)})                   // icône : ignorée
	s.add(Image{Data: pngHeader(30000, 30000)})         // 900 Mpx annoncés : ignorée
	s.add(Image{Data: pngOf(200, 100)})                 // gardée
	s.add(Image{Data: []byte("format inconnu, gardé")}) // le moteur du système tranchera
	if len(s.imgs) != 2 {
		t.Fatalf("%d images gardées, attendu 2", len(s.imgs))
	}
	big := Image{Data: make([]byte, MaxImageBytes/2+1)}
	s.add(big)
	s.add(big) // dépasserait le budget mémoire du document
	if s.bytes > MaxImageBytes {
		t.Fatalf("budget dépassé : %d octets", s.bytes)
	}
	if len(s.imgs) != 3 {
		t.Fatalf("%d images, attendu 3", len(s.imgs))
	}
}
