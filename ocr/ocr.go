// Package ocr reconnaît le texte des images via le moteur natif de l'OS
// (Windows.Media.Ocr sous Windows, tesseract ailleurs). Rien n'est embarqué.
package ocr

import (
	"os"
	"path/filepath"
)

// Engine est un moteur OCR réutilisable, sûr en concurrence.
type Engine interface {
	Recognize(imagePath string) (string, error)
	Close()
}

// WithTempImage écrit l'image dans un fichier temporaire, lance l'OCR puis supprime le fichier.
func WithTempImage(e Engine, data []byte, ext string) (string, error) {
	f, err := os.CreateTemp("", "drfinder-*."+ext)
	if err != nil {
		return "", err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	abs, _ := filepath.Abs(name)
	return e.Recognize(abs)
}
