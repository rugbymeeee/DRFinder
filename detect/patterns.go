// Package detect normalise du texte et y cherche des marquages de classification.
package detect

import (
	"bufio"
	"os"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Pattern associe un libellé lisible à une expression régulière appliquée au texte normalisé.
type Pattern struct {
	Label string
	Re    *regexp.Regexp
}

// Match est une occurrence trouvée.
type Match struct {
	Label   string
	Excerpt string
}

// Les motifs portent sur du texte normalisé : sans accents, ponctuation
// remplacée par des espaces, espaces fusionnés. La casse est conservée :
// les expressions de plusieurs mots sont insensibles à la casse ((?i)),
// mais un mot seul (SECRET, CONFIDENTIEL...) n'est retenu qu'en MAJUSCULES,
// comme un vrai marquage, pour éviter « le secret de la réussite ».
var defaults = []struct{ label, re string }{
	// Français
	{"DIFFUSION RESTREINTE", `(?i)\bdiffusion ?restreinte\b`},
	{"TRES SECRET", `(?i)\btres ?secret\b`},
	{"SECRET DEFENSE", `(?i)\bsecret ?defense\b`},
	{"CONFIDENTIEL DEFENSE", `(?i)\bconfidentiel(le)? ?defense\b`},
	{"SPECIAL FRANCE", `(?i)\bspecial ?france\b`},
	{"NON PROTEGE", `(?i)\bnon ?protegee?\b`},
	{"CONFIDENTIEL", `\bCONFIDENTIEL(LE)?S?\b`},
	// Anglais
	{"TOP SECRET", `(?i)\btop ?secret\b`},
	{"NATO/UE RESTRICTED", `(?i)\b(nato|otan|eu|ue) ?(restricted|confidential|secret)\b`},
	{"OFFICIAL SENSITIVE", `(?i)\bofficial ?sensitive\b`},
	{"FOUO", `(?i)\bfor official use only\b|\bFOUO\b`},
	{"RESTRICTED", `\bRESTRICTED\b`},
	{"CONFIDENTIAL", `\bCONFIDENTIAL\b`},
	// Commun
	{"SECRET", `\bSECRET\b`},
}

// Libellés courts masqués par un libellé plus précis trouvé dans le même texte.
var shadowedBy = map[string][]string{
	"SECRET":       {"TRES SECRET", "SECRET DEFENSE", "TOP SECRET", "NATO/UE RESTRICTED"},
	"CONFIDENTIEL": {"CONFIDENTIEL DEFENSE"},
	"CONFIDENTIAL": {"NATO/UE RESTRICTED"},
	"RESTRICTED":   {"NATO/UE RESTRICTED"},
}

// Detector contient la liste des motifs actifs.
type Detector struct{ patterns []Pattern }

// New construit un détecteur. withDR ajoute le sigle « DR » seul (risque de faux positifs).
// extraFile (optionnel) : un motif regex par ligne, éventuellement « LIBELLE=regex ».
func New(withDR bool, extraFile string) (*Detector, error) {
	d := &Detector{}
	for _, p := range defaults {
		d.patterns = append(d.patterns, Pattern{p.label, regexp.MustCompile(p.re)})
	}
	if withDR {
		d.patterns = append(d.patterns, Pattern{"DR", regexp.MustCompile(`\bDR\b`)})
	}
	if extraFile != "" {
		f, err := os.Open(extraFile)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			label, expr := line, line
			if i := strings.Index(line, "="); i > 0 {
				label, expr = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
			}
			re, err := regexp.Compile(`(?i)` + foldAccents(expr))
			if err != nil {
				return nil, err
			}
			d.patterns = append(d.patterns, Pattern{strings.ToUpper(label), re})
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// stripAccents crée un transformeur neuf à chaque appel : transform.Chain
// conserve un état interne et n'est pas utilisable depuis plusieurs goroutines.
func stripAccents() transform.Transformer {
	return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

func foldAccents(s string) string {
	r, _, _ := transform.String(stripAccents(), s)
	return strings.ToLower(r)
}

// Normalize met le texte sous une forme comparable (sans accents, espaces simples, casse conservée).
func Normalize(s string) string {
	s, _, _ = transform.String(stripAccents(), s)
	var b strings.Builder
	b.Grow(len(s))
	space := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// Find renvoie les marquages présents dans le texte (un par libellé).
func (d *Detector) Find(text string) []Match {
	n := Normalize(text)
	if n == "" {
		return nil
	}
	found := map[string]bool{}
	var out []Match
	for _, p := range d.patterns {
		loc := p.Re.FindStringIndex(n)
		if loc == nil || found[p.Label] {
			continue
		}
		found[p.Label] = true
		out = append(out, Match{p.Label, excerpt(n, loc[0], loc[1])})
	}
	// Retire « SECRET » si « TRES SECRET » a été trouvé, etc.
	res := out[:0]
	for _, m := range out {
		keep := true
		for _, s := range shadowedBy[m.Label] {
			if found[s] {
				keep = false
			}
		}
		if keep {
			res = append(res, m)
		}
	}
	return res
}

func excerpt(s string, a, b int) string {
	const ctx = 30
	start, end := a-ctx, b+ctx
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	// éviter de couper au milieu d'un caractère UTF-8
	for start > 0 && s[start]&0xC0 == 0x80 {
		start--
	}
	for end < len(s) && s[end]&0xC0 == 0x80 {
		end++
	}
	return strings.TrimSpace(s[start:end])
}
