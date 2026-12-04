// Package extract récupère texte et images des documents PDF et DOCX.
package extract

import (
	"bytes"
	"image"
	"io"
	"os"
)

// Source est le contenu d'un document : un fichier sur le disque, ou un
// document décompressé en mémoire depuis une archive (rien n'est écrit sur le disque).
type Source interface {
	io.ReaderAt
	io.ReadSeeker
	Size() int64
}

// fileSource adapte un *os.File (qui n'a pas de méthode Size).
type fileSource struct {
	*os.File
	size int64
}

func (f fileSource) Size() int64 { return f.size }

// OpenFile ouvre un document du disque. L'appelant ferme le fichier.
func OpenFile(path string) (Source, io.Closer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return fileSource{f, st.Size()}, f, nil
}

// rewind replace la lecture au début (sources partagées entre plusieurs lectures).
func rewind(src Source) error {
	_, err := src.Seek(0, io.SeekStart)
	return err
}

// Chunk est un morceau de texte localisé (page, en-tête...).
type Chunk struct {
	Where string // ex. "page 3", "en-tête", "corps"
	Text  string
}

// Image est une image embarquée, prête à être passée à l'OCR.
type Image struct {
	Where string
	Ext   string // png, jpg, tif...
	Data  []byte
}

// MinImageSide : les images plus petites (icônes, puces) sont ignorées.
const MinImageSide = 50

// MaxImages par document, pour borner le coût de l'OCR.
const MaxImages = 200

// Garde-fous contre les documents piégés (bombes de décompression) et les très
// gros scans : sans eux, un seul fichier peut épuiser la mémoire et arrêter le
// programme entier (un manque de mémoire n'est pas rattrapable en Go).
const (
	// MaxImagePixels : image ignorée au-delà (un plan A0 scanné à 600 dpi en compte ~560 M).
	MaxImagePixels = 200_000_000
	// MaxImageBytes : mémoire maximale occupée par les images d'un document.
	MaxImageBytes = 256 << 20
	// maxImageFile : taille maximale d'une image embarquée.
	maxImageFile = 64 << 20
	// maxXMLPart : taille maximale d'une partie XML d'un document Word, une fois décompressée.
	maxXMLPart = 64 << 20
)

// imageSet accumule les images d'un document dans la limite de MaxImages et MaxImageBytes.
type imageSet struct {
	imgs  []Image
	bytes int
}

// full indique que le budget est atteint : inutile de lire d'autres images.
func (s *imageSet) full() bool { return len(s.imgs) >= MaxImages || s.bytes >= MaxImageBytes }

// add retient l'image si elle est utile (ni icône, ni démesurée) et si le budget le permet.
func (s *imageSet) add(im Image) {
	if s.full() || s.bytes+len(im.Data) > MaxImageBytes || !usefulImage(im.Data) {
		return
	}
	s.imgs = append(s.imgs, im)
	s.bytes += len(im.Data)
}

// usefulImage lit seulement l'en-tête de l'image. Format inconnu : l'image est
// gardée, le moteur OCR du système saura peut-être la lire.
func usefulImage(data []byte) bool {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return true
	}
	if cfg.Width < MinImageSide || cfg.Height < MinImageSide {
		return false // icône, puce
	}
	return int64(cfg.Width)*int64(cfg.Height) <= MaxImagePixels
}
