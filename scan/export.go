package scan

import (
	"encoding/csv"
	"encoding/json"
	"os"
)

// WriteCSV écrit les marquages en CSV (séparateur « ; », BOM pour Excel).
func WriteCSV(path string, all []Finding) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	f.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(f)
	w.Comma = ';'
	w.Write([]string{"fichier", "niveau", "marquage", "ancienne mention", "emplacement", "source", "extrait"})
	for _, x := range all {
		old := ""
		if x.Legacy {
			old = "oui"
		}
		w.Write([]string{x.File, x.Level, x.Label, old, x.Where, x.Source, x.Excerpt})
	}
	w.Flush()
	return w.Error()
}

// Report est la forme JSON d'une analyse.
type Report struct {
	Findings []Finding   `json:"findings"`
	Errors   []FileError `json:"errors"`
}

// WriteJSON écrit le rapport en JSON indenté.
func WriteJSON(path string, r Report) error {
	if r.Findings == nil {
		r.Findings = []Finding{}
	}
	if r.Errors == nil {
		r.Errors = []FileError{}
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
