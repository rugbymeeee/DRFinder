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

func TestArchiveKind(t *testing.T) {
	cases := map[string]string{
		"a.zip": ArchiveZip, "A.ZIP": ArchiveZip, "b.7z": Archive7z, "c.rar": ArchiveRar,
		"d.part1.rar": ArchiveRar, "e.tar": ArchiveTar, "f.tar.gz": ArchiveTgz, "g.tgz": ArchiveTgz,
		"h.tar.bz2": ArchiveTbz2, "i.txz": ArchiveTxz, "rapport.docx": "", "x.pdf": "", "y.gz": "",
	}
	for in, want := range cases {
		if got := ArchiveKind(in); got != want {
			t.Errorf("%s : %q, attendu %q", in, got, want)
		}
	}
}

func TestCleanEntryName(t *testing.T) {
	cases := map[string]string{
		"dossier/doc.pdf": "dossier/doc.pdf", `win\sous\doc.pdf`: "win/sous/doc.pdf",
		"../../etc/doc.pdf": "etc/doc.pdf", "./a/./b.pdf": "a/b.pdf", "a\x00b\nc.pdf": "abc.pdf", "": "(sans nom)",
	}
	for in, want := range cases {
		if got := CleanEntryName(in); got != want {
			t.Errorf("%q : %q, attendu %q", in, got, want)
		}
	}
}
