// Package ocr reconnaît le texte des images via le moteur natif de l'OS :
// Windows.Media.Ocr sous Windows, Vision sous macOS, tesseract sous Linux
// (et sur Mac en secours). Rien n'est embarqué.
//
// Les images sont transmises au moteur en mémoire : aucun fragment des
// documents analysés n'est écrit sur le disque. Un fichier temporaire n'est
// utilisé qu'en secours, si le moteur ne sait pas lire depuis la mémoire.
package ocr

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Engine est un moteur OCR réutilisable, sûr en concurrence.
type Engine interface {
	// Recognize lit le texte d'une image encodée (ext : png, jpg, tif...).
	Recognize(data []byte, ext string) (string, error)
	Close()
}

// tempPrefix : préfixe des fichiers temporaires de secours.
const tempPrefix = "drfinder-ocr-"

// withTempFile écrit l'image dans un fichier temporaire, appelle fn avec son
// chemin absolu puis supprime le fichier (secours quand la mémoire ne suffit pas).
func withTempFile(data []byte, ext string, fn func(path string) (string, error)) (string, error) {
	f, err := os.CreateTemp("", tempPrefix+"*."+ext)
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
	return fn(abs)
}

// CleanupTemp supprime les fichiers temporaires laissés par une session
// interrompue (programme tué, panne de courant). Les fichiers récents sont
// épargnés : ils peuvent appartenir à une autre analyse en cours.
func CleanupTemp() {
	dir := os.TempDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		// « drfinder-* » : ancien préfixe (version 1.2).
		if e.IsDir() || !strings.HasPrefix(e.Name(), "drfinder-") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > 30*time.Minute {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// MaxDecodePixels : au-delà, l'image n'est pas décodée en Go pour le
// prétraitement (plusieurs Go de mémoire) ; seul le moteur OCR la lit, réduite.
const MaxDecodePixels = 50_000_000

// Decode décode l'image si sa taille le permet. ok=false sinon, ou si le format
// est inconnu : l'image n'est alors lue que brute par le moteur OCR.
func Decode(data []byte) (image.Image, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		int64(cfg.Width)*int64(cfg.Height) > MaxDecodePixels {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err == nil
}
