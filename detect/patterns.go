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

// Level est le niveau d'un marquage, du moins au plus sensible. Trois familles :
//   - confidentialité industrielle : C1, C2, C3 (C0, public, n'est pas signalé) ;
//   - mention de protection : Diffusion Restreinte (ce n'est pas une classification) ;
//   - classifications du secret de la défense nationale : Secret, Très Secret
//     (réforme de 2021 ; Confidentiel Défense n'existe plus).
type Level int

const (
	Other Level = iota // mention générique (CONFIDENTIEL seul, motif personnalisé...)
	C1                 // confidentialité industrielle
	C2
	C3
	DR         // Diffusion Restreinte et équivalents étrangers
	Secret     // Secret (et anciennes mentions Secret Défense, Confidentiel Défense)
	TresSecret // Très Secret
)

var levelNames = [...]string{"Autre", "C1", "C2", "C3", "Diffusion Restreinte", "Secret", "Très Secret"}

func (l Level) String() string {
	if l < 0 || int(l) >= len(levelNames) {
		return levelNames[0]
	}
	return levelNames[l]
}

// Pattern associe un libellé lisible à une expression régulière appliquée au texte normalisé.
type Pattern struct {
	Label  string
	Level  Level
	Legacy bool // mention supprimée par la réforme de 2021, encore présente dans les archives
	Re     *regexp.Regexp
}

// Match est une occurrence trouvée.
type Match struct {
	Label   string
	Level   Level
	Legacy  bool
	Excerpt string
}

// Les motifs portent sur du texte normalisé : sans accents, ponctuation
// remplacée par des espaces, espaces fusionnés. La casse est conservée :
// les expressions de plusieurs mots sont insensibles à la casse ((?i)),
// mais un mot seul (SECRET, CONFIDENTIEL...) n'est retenu qu'en MAJUSCULES,
// comme un vrai marquage, pour éviter « le secret de la réussite ».
var defaults = []struct {
	label  string
	level  Level
	legacy bool
	re     string
}{
	// Secret de la défense nationale
	{"TRES SECRET DEFENSE", TresSecret, true, `(?i)\btres ?secret ?defense\b`},
	{"TRES SECRET", TresSecret, false, `(?i)\btres ?secret\b`},
	{"SECRET DEFENSE", Secret, true, `(?i)\bsecret ?defense\b`},
	{"CONFIDENTIEL DEFENSE", Secret, true, `(?i)\bconfidentiel(le)? ?defense\b`},
	// Mentions de protection
	{"DIFFUSION RESTREINTE", DR, false, `(?i)\bdiffusion ?restreinte\b`},
	{"SPECIAL FRANCE", DR, false, `(?i)\bspecial ?france\b`},
	// Équivalents étrangers et internationaux
	{"TOP SECRET", TresSecret, false, `(?i)\btop ?secret\b`},
	{"NATO/UE SECRET", Secret, false, `(?i)\b(nato|otan|eu|ue) ?secret\b`},
	{"NATO/UE CONFIDENTIAL", Secret, false, `(?i)\b(nato|otan|eu|ue) ?confidential\b`},
	{"NATO/UE RESTRICTED", DR, false, `(?i)\b(nato|otan|eu|ue) ?restricted\b`},
	{"OFFICIAL SENSITIVE", DR, false, `(?i)\bofficial ?sensitive\b`},
	{"FOUO", DR, false, `(?i)\bfor official use only\b|\bFOUO\b`},
	{"RESTRICTED", DR, false, `\bRESTRICTED\b`},
	// Mots seuls
	{"SECRET", Secret, false, `\bSECRET\b`},
	{"CONFIDENTIEL", Other, false, `\bCONFIDENTIEL(LE)?S?\b`},
	{"CONFIDENTIAL", Other, false, `\bCONFIDENTIAL\b`},
}

// Libellés courts masqués par un libellé plus précis trouvé dans le même texte.
var shadowedBy = map[string][]string{
	"SECRET":         {"TRES SECRET", "SECRET DEFENSE", "TOP SECRET", "NATO/UE SECRET", "TRES SECRET DEFENSE"},
	"TRES SECRET":    {"TRES SECRET DEFENSE"},
	"SECRET DEFENSE": {"TRES SECRET DEFENSE"},
	"CONFIDENTIEL":   {"CONFIDENTIEL DEFENSE"},
	"CONFIDENTIAL":   {"NATO/UE CONFIDENTIAL"},
	"RESTRICTED":     {"NATO/UE RESTRICTED"},
}

// Confidentialité industrielle C1 à C3. Un « C2 » isolé est très fréquent
// ailleurs (annexe C2, référence C1-2024, format de papier...), d'où trois règles :
var (
	// 1) annoncé : « Confidentialité : C2 », « Classification C3 », « Niveau C1 »
	reIndusBefore = regexp.MustCompile(`(?i)\b(?:confidentialite|classification|niveau|mention|categorie|sensibilite)(?: (?:industrielle|de confidentialite|de protection|de sensibilite))? C([1-3])\b`)
	// 2) qualifié : « C2 – Confidentiel », « C1 Usage interne », « C3 SECRET »
	reIndusAfter = regexp.MustCompile(`\bC([1-3]) (?i:(?:usage |diffusion )?interne|restreint(?:e)?|confidentiel(?:le)?|secret|industriel(?:le)?|internal|restricted|confidential|strictement confidentiel)\b`)
	// 3) seul sur sa ligne (tampon, en-tête), ou seul dans une zone de marquage
	reIndusAlone = regexp.MustCompile(`^C([1-3])$`)
	reIndusBare  = regexp.MustCompile(`\bC([1-3])\b`)
)

// Config règle le détecteur.
type Config struct {
	WithDR       bool   // signaler le sigle « DR » seul (risque de faux positifs)
	NoIndustrial bool   // ne pas signaler les niveaux industriels C1 à C3
	Extra        string // fichier de motifs supplémentaires (une regex par ligne, ou LIBELLE=regex)
}

// Detector contient la liste des motifs actifs.
type Detector struct {
	patterns   []Pattern
	industrial bool
}

// New construit un détecteur.
func New(c Config) (*Detector, error) {
	d := &Detector{industrial: !c.NoIndustrial}
	for _, p := range defaults {
		d.patterns = append(d.patterns, Pattern{p.label, p.level, p.legacy, regexp.MustCompile(p.re)})
	}
	if c.WithDR {
		d.patterns = append(d.patterns, Pattern{"DR", DR, false, regexp.MustCompile(`\bDR\b`)})
	}
	if c.Extra != "" {
		f, err := os.Open(c.Extra)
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
			d.patterns = append(d.patterns, Pattern{strings.ToUpper(label), Other, false, re})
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
// zone indique une zone de marquage (en-tête, pied de page, propriétés) :
// un niveau industriel C1 à C3 y est retenu même seul au milieu d'une ligne.
func (d *Detector) Find(text string, zone bool) []Match {
	n := Normalize(text)
	if n == "" {
		return nil
	}
	found := map[string]bool{}
	var out []Match
	add := func(label string, lvl Level, legacy bool, ex string) {
		if !found[label] {
			found[label] = true
			out = append(out, Match{label, lvl, legacy, ex})
		}
	}

	// Niveaux industriels. Les mots qui les qualifient (« C2 – CONFIDENTIEL »)
	// sont réservés : ils ne comptent pas en plus comme mention générique.
	var used [][2]int
	if d.industrial {
		for _, re := range []*regexp.Regexp{reIndusBefore, reIndusAfter} {
			for _, m := range re.FindAllStringSubmatchIndex(n, -1) {
				used = append(used, [2]int{m[0], m[1]})
				add("C"+n[m[2]:m[3]], C1+Level(n[m[2]]-'1'), false, excerpt(n, m[0], m[1]))
			}
		}
		for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
			if m := reIndusAlone.FindStringSubmatch(Normalize(line)); m != nil {
				add("C"+m[1], C1+Level(m[1][0]-'1'), false, lineExcerpt(n, m[0]))
			}
		}
		if zone {
			for _, m := range reIndusBare.FindAllStringSubmatchIndex(n, -1) {
				if nextToNumber(n, m[0], m[1]) {
					continue // « réf. C1-2024 », « 2 C3 »
				}
				add("C"+n[m[2]:m[3]], C1+Level(n[m[2]]-'1'), false, excerpt(n, m[0], m[1]))
			}
		}
	}

	for _, p := range d.patterns {
		if found[p.Label] {
			continue
		}
		for _, loc := range p.Re.FindAllStringIndex(n, -1) {
			if !overlaps(used, loc[0], loc[1]) {
				add(p.Label, p.Level, p.Legacy, excerpt(n, loc[0], loc[1]))
				break
			}
		}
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

func overlaps(spans [][2]int, a, b int) bool {
	for _, s := range spans {
		if a < s[1] && b > s[0] {
			return true
		}
	}
	return false
}

// nextToNumber : le jeton s[a:b] est-il collé à un nombre (« C1 2024 », « 3 C2 ») ?
func nextToNumber(s string, a, b int) bool {
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	return (b+1 < len(s) && s[b] == ' ' && isDigit(s[b+1])) || (a >= 2 && s[a-1] == ' ' && isDigit(s[a-2]))
}

// lineExcerpt renvoie le contexte de la première occurrence du jeton isolé.
func lineExcerpt(n, tok string) string {
	for i := 0; ; {
		j := strings.Index(n[i:], tok)
		if j < 0 {
			return tok
		}
		a, b := i+j, i+j+len(tok)
		if (a == 0 || n[a-1] == ' ') && (b == len(n) || n[b] == ' ') {
			return excerpt(n, a, b)
		}
		i = b
	}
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
