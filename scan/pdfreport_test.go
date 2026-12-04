package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"

	"drfinder/extract"
)

func sampleReport() (PDFInfo, Report) {
	start := time.Date(2026, 12, 4, 9, 30, 0, 0, time.Local)
	info := PDFInfo{
		Host: "POSTE-ESSAI-42", User: `DOMAINE\jdupont`, OS: "windows/amd64", Version: "1.3.0",
		Target: `C:\Users\jdupont\Documents\Dossier très (sensible)`, Start: start, End: start.Add(83 * time.Second),
		Options: []string{"OCR", "archives", "C1 à C3"}, Total: 240, Done: 240,
	}
	var r Report
	levels := []struct {
		lvl, label string
		rank       int
	}{{"Très Secret", "TRÈS SECRET", 6}, {"Diffusion Restreinte", "DIFFUSION RESTREINTE", 4}, {"C2", "C2 – Restricted", 2}}
	for i := range 200 {
		l := levels[i%len(levels)]
		r.Findings = append(r.Findings, Finding{
			File:  fmt.Sprintf(`C:\Users\jdupont\Documents\Dossier très (sensible)\sous-dossier\archive_%03d.zip › rapports/étude_préliminaire_%d.pdf`, i, i),
			Label: l.label, Level: l.lvl, Rank: l.rank, Legacy: i%7 == 0,
			Where: fmt.Sprintf("page %d", i%9+1), Source: "texte",
			Excerpt: "… « Ce document est classé " + l.label + " » — ne pas diffuser hors du périmètre ; référence ’AB-12’ " +
				strings.Repeat("très long extrait ", i%4*6) + "Ωmega 日本",
		})
	}
	r.Errors = []FileError{{File: `C:\x\protégé.7z`, Error: "archive protégée par mot de passe", Detail: "sevenzip: password required"}}
	return info, r
}

func TestWritePDF(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "rapport.pdf")
	if out := os.Getenv("DRFINDER_PDF_SAMPLE"); out != "" { // pour regarder le rendu
		p = out
	}
	info, r := sampleReport()
	if err := WritePDF(p, info, r); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm()&0o077 != 0 {
		t.Errorf("droits trop larges : %v", st.Mode())
	}
	if err := api.ValidateFile(context.Background(), p, nil, nil); err != nil {
		t.Fatalf("PDF invalide (pdfcpu) : %v", err)
	}

	// Relecture par l'extracteur de DRFinder.
	src, c, err := extract.OpenFile(p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	chunks, err := extract.PDFText(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 2 {
		t.Errorf("%d page(s), plusieurs attendues", len(chunks))
	}
	var all strings.Builder
	for _, ch := range chunks {
		all.WriteString(ch.Text)
		all.WriteString("\n")
	}
	txt := all.String()
	for _, want := range []string{"POSTE-ESSAI-42", "Diffusion Restreinte", "préliminaire", "Très Secret", "protégée par mot de passe", "Dossier très (sensible)"} {
		if !strings.Contains(txt, want) {
			t.Errorf("texte absent du PDF : %q", want)
		}
	}

	// Le rapport lui-même est détecté comme marqué : il cite les mentions.
	found := map[string]bool{}
	err = Run(context.Background(), Options{NoOCR: true, Workers: 1}, []string{p}, Hooks{
		Result: func(res Result) {
			if res.Err != nil {
				t.Errorf("analyse du rapport : %v", res.Err)
			}
			for _, f := range res.Findings {
				found[f.Level] = true
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found["Très Secret"] || !found["Diffusion Restreinte"] {
		t.Errorf("marquages non retrouvés dans le rapport : %v", found)
	}
}

// Une analyse sans résultat produit quand même un rapport (preuve de passage).
func TestWritePDFEmpty(t *testing.T) {
	p := filepath.Join(t.TempDir(), "vide.pdf")
	now := time.Now()
	if err := WritePDF(p, PDFInfo{Host: "H", Start: now, End: now, Cancelled: true}, Report{}); err != nil {
		t.Fatal(err)
	}
	if err := api.ValidateFile(context.Background(), p, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestWrap(t *testing.T) {
	for _, s := range []string{"", "court", strings.Repeat("x", 500), "a b " + strings.Repeat("é", 300) + " c"} {
		lines := wrap(s, regular, 8, 100)
		if strings.Join(lines, "") == "" && s != "" {
			t.Errorf("texte perdu : %q", s)
		}
		for _, l := range lines {
			if textWidth(l, regular, 8) > 100 {
				t.Errorf("ligne trop large : %q", l)
			}
		}
		if got := strings.ReplaceAll(strings.Join(lines, " "), " ", ""); got != strings.ReplaceAll(s, " ", "") {
			t.Errorf("contenu modifié par le retour à la ligne : %q", s)
		}
	}
}
