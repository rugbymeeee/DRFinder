package detect

import (
	"sort"
	"strings"
	"testing"
)

func labels(ms []Match) string {
	var l []string
	for _, m := range ms {
		l = append(l, m.Label)
	}
	sort.Strings(l)
	return strings.Join(l, ",")
}

func TestFind(t *testing.T) {
	d, _ := New(Config{})
	cases := map[string]string{
		"Document DIFFUSION\nRESTREINTE":         "DIFFUSION RESTREINTE",
		"diffusion-restreinte":                   "DIFFUSION RESTREINTE",
		"CONFIDENTIEL DÉFENSE":                   "CONFIDENTIEL DEFENSE",
		"Très Secret":                            "TRES SECRET",
		"TRÈS SECRET":                            "TRES SECRET",
		"TRÈS SECRET DÉFENSE":                    "TRES SECRET DEFENSE",
		"SECRET DÉFENSE":                         "SECRET DEFENSE",
		"SECRET":                                 "SECRET",
		"SPÉCIAL FRANCE":                         "SPECIAL FRANCE",
		"NATO RESTRICTED":                        "NATO/UE RESTRICTED",
		"NATO SECRET":                            "NATO/UE SECRET",
		"EU CONFIDENTIAL":                        "NATO/UE CONFIDENTIAL",
		"CONFIDENTIEL":                           "CONFIDENTIEL",
		"Rapport\nC2\nPage 1":                    "C2",
		"Confidentialité : C3":                   "C3",
		"Niveau de confidentialité C1":           "C1",
		"classification c2":                      "C2",
		"C1 – Usage interne":                     "C1",
		"C2 - CONFIDENTIEL":                      "C2",
		"C3 SECRET":                              "C3",
		"C2 – Confidentiel\nSECRET":              "C2,SECRET",
		"DIFFUSION RESTREINTE — C2 Confidentiel": "C2,DIFFUSION RESTREINTE",
	}
	for in, want := range cases {
		if got := labels(d.Find(in, false)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{
		"la secrétaire", "rapport public", "dr. house", "le secret de la réussite",
		"données confidentielles", "Unrestricted access", "Confidentiality agreements",
		"The Secret to success", "Voir l'annexe C2 du contrat", "réf. C1-2024",
		"C0", "C0 – Public", "NON PROTÉGÉ", "Niveau C0", "le format C3 est",
		"Une pile C2\nde 3 V",
	} {
		if m := d.Find(in, false); len(m) != 0 {
			t.Errorf("%q: faux positif %+v", in, m)
		}
	}
}

func TestZone(t *testing.T) {
	d, _ := New(Config{})
	if got := labels(d.Find("Projet Atlas C2 Siemens", true)); got != "C2" {
		t.Errorf("en-tête : got %q", got)
	}
	if got := labels(d.Find("Projet Atlas C2 Siemens", false)); got != "" {
		t.Errorf("corps : got %q", got)
	}
	for _, in := range []string{"Réf. C1-2024", "Lot 3 C2", "Version C0"} {
		if m := d.Find(in, true); len(m) != 0 {
			t.Errorf("%q: faux positif en zone %+v", in, m)
		}
	}
}

func TestLevels(t *testing.T) {
	d, _ := New(Config{})
	want := map[string]struct {
		lvl    Level
		legacy bool
	}{
		"TRÈS SECRET DÉFENSE":  {TresSecret, true},
		"TOP SECRET":           {TresSecret, false},
		"SECRET DÉFENSE":       {Secret, true},
		"CONFIDENTIEL DÉFENSE": {Secret, true},
		"Diffusion Restreinte": {DR, false},
		"Confidentialité : C3": {C3, false},
		"CONFIDENTIAL":         {Other, false},
	}
	for in, w := range want {
		m := d.Find(in, false)
		if len(m) != 1 || m[0].Level != w.lvl || m[0].Legacy != w.legacy {
			t.Errorf("%q: got %+v, want %v legacy=%v", in, m, w.lvl, w.legacy)
		}
	}
	if Secret.String() != "Secret" || DR.String() != "Diffusion Restreinte" || C2.String() != "C2" {
		t.Error("noms de niveaux")
	}
}

func TestNoIndustrial(t *testing.T) {
	d, _ := New(Config{NoIndustrial: true})
	if got := labels(d.Find("Confidentialité : C3\nC2", true)); got != "" {
		t.Errorf("C1-C3 désactivés : got %q", got)
	}
	if got := labels(d.Find("C2 - CONFIDENTIEL", false)); got != "CONFIDENTIEL" {
		t.Errorf("got %q", got)
	}
}
