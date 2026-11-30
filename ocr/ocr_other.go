//go:build !windows

package ocr

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

type tesseract struct {
	bin  string
	lang string
	sem  chan struct{}
}

// New renvoie un moteur tesseract (langue fra si disponible).
func New(workers int) (Engine, error) {
	bin, err := exec.LookPath("tesseract")
	if err != nil {
		return nil, errors.New("tesseract introuvable dans le PATH : OCR désactivé (apt install tesseract-ocr tesseract-ocr-fra)")
	}
	lang := "eng"
	if out, err := exec.Command(bin, "--list-langs").CombinedOutput(); err == nil && containsLine(string(out), "fra") {
		lang = "fra"
	}
	return &tesseract{bin: bin, lang: lang, sem: make(chan struct{}, workers)}, nil
}

func (t *tesseract) Recognize(p string) (string, error) {
	t.sem <- struct{}{}
	defer func() { <-t.sem }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.bin, p, "stdout", "-l", t.lang, "--psm", "3")
	cmd.Env = append(cmd.Environ(), "OMP_THREAD_LIMIT=1")
	out, err := cmd.Output()
	return string(out), err
}

func (t *tesseract) Close() {}

func containsLine(s, w string) bool {
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			line := s[start:i]
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			if line == w {
				return true
			}
			start = i + 1
		}
	}
	return false
}
