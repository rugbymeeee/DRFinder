package detect

import "testing"

func TestFind(t *testing.T) {
	d, _ := New(false, "")
	cases := map[string]string{
		"Document DIFFUSION\nRESTREINTE": "DIFFUSION RESTREINTE",
		"diffusion-restreinte":           "DIFFUSION RESTREINTE",
		"CONFIDENTIEL DÉFENSE":           "CONFIDENTIEL DEFENSE",
		"Très Secret":                    "TRES SECRET",
		"SPÉCIAL FRANCE":                 "SPECIAL FRANCE",
		"NATO RESTRICTED":                "NATO/UE RESTRICTED",
	}
	for in, want := range cases {
		m := d.Find(in)
		if len(m) == 0 || m[0].Label != want {
			t.Errorf("%q: got %+v, want %s", in, m, want)
		}
	}
	for _, in := range []string{"la secrétaire", "rapport public", "dr. house", "le secret de la réussite", "données confidentielles", "Unrestricted access", "Confidentiality agreements", "The Secret to success"} {
		if m := d.Find(in); len(m) != 0 {
			t.Errorf("%q: faux positif %+v", in, m)
		}
	}
	if m := d.Find("TRÈS SECRET"); len(m) != 1 {
		t.Errorf("shadowing: %+v", m)
	}
}
