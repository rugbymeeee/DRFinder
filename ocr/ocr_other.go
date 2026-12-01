//go:build !windows && !darwin

package ocr

// New renvoie le moteur OCR de Linux : tesseract, s'il est installé.
func New(workers int) (Engine, error) { return newTesseract(workers) }
