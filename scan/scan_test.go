package scan

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Analyse le dossier d'archives de l'échantillon (sans OCR : quelques millisecondes).
func TestArchives(t *testing.T) {
	dir := filepath.Join("..", "testdata", "echantillon", "archives")
	got := map[string]string{} // chemin affiché relatif -> libellés ou ERREUR
	total := 0
	err := Run(context.Background(), Options{NoOCR: true, Workers: 2}, []string{dir}, Hooks{
		Total: func(n int) { total = n },
		Result: func(r Result) {
			rel := strings.TrimPrefix(filepath.ToSlash(r.Path), filepath.ToSlash(dir)+"/")
			if r.Err != nil {
				got[rel] = "ERREUR"
				return
			}
			var l []string
			for _, f := range r.Findings {
				l = append(l, f.Label)
				if f.Container == "" || f.Inner == "" {
					t.Errorf("%s : archive d'origine non renseignée", rel)
				}
			}
			sort.Strings(l)
			got[rel] = strings.Join(l, "+")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"dossier_projet.zip › projet/note_DR.docx":        "DIFFUSION RESTREINTE",
		"dossier_projet.zip › projet/compte_rendu.docx":   "",
		"imbrique.zip › lot/interne.zip › C3_annonce.pdf": "C3",
		"secret.7z › SECRET_et_C3.docx":                   "C3+SECRET",
		"rapport.tar.gz › rapport/SD_page5.pdf":           "SECRET DEFENSE",
		"note.rar › C2_seul_sur_sa_ligne.pdf":             "C2",
		"protege.zip › confidentiel.docx":                 "ERREUR",
		"protege.7z":                                      "ERREUR",
		"sans_document.zip":                               "",
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s : obtenu %q (présent=%v), attendu %q", k, g, ok, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d résultats, attendu %d : %v", len(got), len(want), got)
	}
	if total != len(want) {
		t.Errorf("total annoncé %d, attendu %d", total, len(want))
	}
	// Archives désactivées : elles ne sont pas listées.
	n := 0
	Run(context.Background(), Options{NoOCR: true, NoArchive: true}, []string{dir}, Hooks{Result: func(Result) { n++ }})
	if n != 0 {
		t.Errorf("archives désactivées : %d résultats", n)
	}
}

func zipOf(t *testing.T, entries map[string][]byte) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, d := range entries {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(d)
	}
	z.Close()
	return b.Bytes()
}

func TestArchiveLimits(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "testdata", "echantillon", "niveaux", "C3_annonce.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// Document de 2 Mo une fois décompressé (quelques Ko compressé), limite fixée à 1 Mo.
	big := append([]byte("%PDF-1.4\n"), make([]byte, 2<<20)...)
	os.WriteFile(filepath.Join(dir, "bombe.zip"), zipOf(t, map[string][]byte{"gros.pdf": big}), 0o644)
	// Imbrication : le document au 2e niveau est lu, celui au 4e niveau est ignoré.
	lvl2 := zipOf(t, map[string][]byte{"doc.pdf": doc})
	lvl4 := zipOf(t, map[string][]byte{"c.zip": zipOf(t, map[string][]byte{"d.zip": zipOf(t, map[string][]byte{"profond.pdf": doc})})})
	os.WriteFile(filepath.Join(dir, "poupees.zip"), zipOf(t, map[string][]byte{"a.zip": lvl2, "b.zip": lvl4}), 0o644)

	got := map[string]Result{}
	Run(context.Background(), Options{NoOCR: true, MaxMB: 1}, []string{dir}, Hooks{Result: func(r Result) {
		got[strings.TrimPrefix(r.Path, dir+string(filepath.Separator))] = r
	}})
	if r, ok := got["bombe.zip › gros.pdf"]; !ok || r.Err == nil || !strings.Contains(r.Err.Error(), "volumineux") {
		t.Errorf("bombe : %+v", r)
	}
	if r, ok := got["poupees.zip › a.zip › doc.pdf"]; !ok || len(r.Findings) == 0 {
		t.Errorf("2e niveau non lu : %+v", got)
	}
	for k := range got {
		if strings.Contains(k, "profond.pdf") {
			t.Errorf("4e niveau lu : %s", k)
		}
	}
}
