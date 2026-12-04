package scan

// Rapport PDF d'une analyse, écrit sans dépendance : PDF 1.4 minimal, polices
// standard Helvetica (présentes dans tous les lecteurs PDF, rien à embarquer),
// texte encodé en WinAnsi (CP1252 : accents, « », ›, — ...).

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	"drfinder/detect"
)

// PDFInfo décrit l'analyse : poste, cible, horaires, options.
type PDFInfo struct {
	Host, User, OS, Version string
	Target                  string
	Start, End              time.Time
	Options                 []string
	Total, Done             int // fichiers prévus / traités
	Cancelled               bool
	Err                     string // échec de l'analyse elle-même
}

// WritePDF écrit le rapport PDF de l'analyse. Le fichier n'est lisible que par
// son propriétaire : il cite des extraits des documents marqués.
func WritePDF(path string, info PDFInfo, r Report) error {
	b := renderPDF(info, r)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---------------------------------------------------------------------------
// Mise en page

const (
	pageW, pageH = 842.0, 595.0 // A4 paysage, en points
	margin       = 36.0
	bandH        = 16.0 // bandeau de marquage
	contentTop   = pageH - margin - bandH - 26
	contentBot   = margin + bandH + 18
)

type rgb [3]float64

var (
	colText   = rgb{0.10, 0.11, 0.13}
	colMuted  = rgb{0.40, 0.42, 0.46}
	colRule   = rgb{0.80, 0.82, 0.85}
	colHead   = rgb{0.92, 0.93, 0.95}
	colZebra  = rgb{0.975, 0.98, 0.985}
	colBrand  = rgb{0.00, 0.47, 0.55}
	colNone   = rgb{0.20, 0.50, 0.30}
	colLevels = map[int]rgb{ // par rang (detect.Level)
		6: {0.45, 0.00, 0.15}, // Très Secret
		5: {0.78, 0.10, 0.12}, // Secret
		4: {0.85, 0.40, 0.00}, // Diffusion Restreinte
		3: {0.10, 0.35, 0.70}, // C3
		2: {0.20, 0.45, 0.75}, // C2
		1: {0.35, 0.55, 0.80}, // C1
		0: {0.40, 0.42, 0.46}, // Autre
	}
)

type font int

const (
	regular font = iota
	bold
)

type pdfDoc struct {
	pages     []*bytes.Buffer
	cur       *bytes.Buffer
	y         float64
	banner    string
	bannerCol rgb
	header    string
}

func (d *pdfDoc) newPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
	d.y = contentTop
}

// ensure passe à la page suivante s'il reste moins de h points.
func (d *pdfDoc) ensure(h float64) bool {
	if d.y-h < contentBot {
		d.newPage()
		return true
	}
	return false
}

func (d *pdfDoc) color(c rgb, fill bool) {
	op := "RG"
	if fill {
		op = "rg"
	}
	fmt.Fprintf(d.cur, "%.3f %.3f %.3f %s\n", c[0], c[1], c[2], op)
}

func (d *pdfDoc) rect(x, y, w, h float64, c rgb) {
	d.color(c, true)
	fmt.Fprintf(d.cur, "%.2f %.2f %.2f %.2f re f\n", x, y, w, h)
}

func (d *pdfDoc) hline(x1, x2, y float64, c rgb) {
	d.color(c, false)
	fmt.Fprintf(d.cur, "0.5 w %.2f %.2f m %.2f %.2f l S\n", x1, y, x2, y)
}

// text écrit s à la position (x, y) : y est la ligne de base.
func (d *pdfDoc) text(x, y float64, f font, size float64, c rgb, s string) {
	d.color(c, true)
	fmt.Fprintf(d.cur, "BT /F%d %.1f Tf %.2f %.2f Td (%s) Tj ET\n", int(f)+1, size, x, y, pdfString(s))
}

// textRight aligne s à droite sur x.
func (d *pdfDoc) textRight(x, y float64, f font, size float64, c rgb, s string) {
	d.text(x-textWidth(s, f, size), y, f, size, c, s)
}

func (d *pdfDoc) textCenter(x, y float64, f font, size float64, c rgb, s string) {
	d.text(x-textWidth(s, f, size)/2, y, f, size, c, s)
}

// decorate ajoute à chaque page le bandeau de marquage (haut et bas), l'en-tête et la pagination.
func (d *pdfDoc) decorate() {
	n := len(d.pages)
	for i, p := range d.pages {
		d.cur = p
		for _, y := range []float64{pageH - margin - bandH, margin} {
			d.rect(margin, y, pageW-2*margin, bandH, d.bannerCol)
			d.textCenter(pageW/2, y+4.6, bold, 8.5, rgb{1, 1, 1}, d.banner)
		}
		top := pageH - margin - bandH - 13
		d.text(margin, top, bold, 8, colBrand, "DRFinder")
		d.text(margin+textWidth("DRFinder ", bold, 8), top, regular, 8, colMuted, d.header)
		d.textRight(pageW-margin, top, regular, 8, colMuted, fmt.Sprintf("page %d / %d", i+1, n))
		d.hline(margin, pageW-margin, top-5, colRule)
	}
}

// ---------------------------------------------------------------------------
// Tableaux

type column struct {
	title string
	w     float64
}

type cell struct {
	s   string
	f   font
	c   rgb
	set bool // couleur fournie
}

const (
	cellSize = 7.5
	cellLead = 9.5
	cellPad  = 3.5
	maxLines = 40 // au-delà, la cellule est tronquée (« … »)
)

func (d *pdfDoc) tableHeader(cols []column) {
	h := cellLead*float64(headerLines(cols)) + 2*cellPad
	d.ensure(h + cellLead + 2*cellPad)
	d.rect(margin, d.y-h, tableWidth(cols), h, colHead)
	x := margin
	for _, c := range cols {
		for i, l := range wrap(c.title, bold, cellSize, c.w-2*cellPad) {
			d.text(x+cellPad, d.y-cellPad-cellSize-float64(i)*cellLead+1, bold, cellSize, colText, l)
		}
		x += c.w
	}
	d.y -= h
}

func headerLines(cols []column) int {
	n := 1
	for _, c := range cols {
		n = max(n, len(wrap(c.title, bold, cellSize, c.w-2*cellPad)))
	}
	return n
}

// table dessine un tableau ; l'en-tête est répété en haut de chaque page.
func (d *pdfDoc) table(cols []column, rows [][]cell) {
	d.tableHeader(cols)
	for ri, row := range rows {
		lines := make([][]string, len(cols))
		n := 1
		for i, c := range row {
			lines[i] = wrap(c.s, c.f, cellSize, cols[i].w-2*cellPad)
			if len(lines[i]) > maxLines {
				lines[i] = append(lines[i][:maxLines-1], "…")
			}
			n = max(n, len(lines[i]))
		}
		h := float64(n)*cellLead + 2*cellPad
		if d.y-h < contentBot {
			d.newPage()
			d.tableHeader(cols)
		}
		if ri%2 == 1 {
			d.rect(margin, d.y-h, tableWidth(cols), h, colZebra)
		}
		x := margin
		for i, c := range row {
			col := colText
			if c.set {
				col = c.c
			}
			for j, l := range lines[i] {
				d.text(x+cellPad, d.y-cellPad-cellSize-float64(j)*cellLead+1, c.f, cellSize, col, l)
			}
			x += cols[i].w
		}
		d.y -= h
		d.hline(margin, margin+tableWidth(cols), d.y, colRule)
	}
}

func tableWidth(cols []column) float64 {
	w := 0.0
	for _, c := range cols {
		w += c.w
	}
	return w
}

func (d *pdfDoc) section(title string) {
	d.ensure(60)
	d.y -= 14
	d.text(margin, d.y, bold, 12, colText, title)
	d.y -= 10
}

// keyValues : bloc « libellé : valeur » sur une colonne.
func (d *pdfDoc) keyValues(kv [][2]string) {
	const kw, size, lead = 150.0, 9.0, 12.5
	for _, p := range kv {
		lines := wrap(p[1], regular, size, pageW-2*margin-kw)
		d.ensure(float64(len(lines)) * lead)
		d.text(margin, d.y-size, bold, size, colMuted, p[0])
		for i, l := range lines {
			d.text(margin+kw, d.y-size-float64(i)*lead, regular, size, colText, l)
		}
		d.y -= float64(len(lines)) * lead
	}
}

// ---------------------------------------------------------------------------
// Contenu du rapport

func renderPDF(info PDFInfo, r Report) []byte {
	fs := append([]Finding(nil), r.Findings...)
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Rank != fs[j].Rank {
			return fs[i].Rank > fs[j].Rank
		}
		return fs[i].File < fs[j].File
	})
	marked := map[string]bool{}
	byLevel := map[int]int{}
	top := -1
	for _, f := range fs {
		marked[f.File] = true
		byLevel[f.Rank]++
		top = max(top, f.Rank)
	}

	d := &pdfDoc{header: "— Rapport d'analyse — poste " + info.Host + " — " + info.End.Format("02/01/2006 15:04")}
	if top >= 0 {
		d.banner = "CONTIENT DES EXTRAITS DE DOCUMENTS MARQUÉS " + strings.ToUpper(detect.Level(top).String()) + " — À PROTÉGER AU MÊME NIVEAU"
		d.bannerCol = colLevels[top]
	} else {
		d.banner = "AUCUN MARQUAGE DÉTECTÉ"
		d.bannerCol = colNone
	}
	d.newPage()

	// Titre
	d.y -= 6
	d.text(margin, d.y-20, bold, 20, colText, "Rapport d'analyse DRFinder")
	d.y -= 34
	status := "Terminée"
	switch {
	case info.Err != "" && !info.Cancelled:
		status = "Échec : " + info.Err
	case info.Cancelled:
		status = "Interrompue par l'utilisateur (résultats partiels)"
	}
	d.text(margin, d.y-10, regular, 10, colMuted, "Statut de l'analyse : "+status)
	d.y -= 22

	d.section("Identification")
	opts := strings.Join(info.Options, ", ")
	if opts == "" {
		opts = "—"
	}
	d.keyValues([][2]string{
		{"Poste analysé", orDash(info.Host)},
		{"Utilisateur", orDash(info.User)},
		{"Système", orDash(info.OS)},
		{"Version de DRFinder", orDash(info.Version)},
		{"Cible", orDash(info.Target)},
		{"Début", info.Start.Format("02/01/2006 à 15:04:05")},
		{"Fin", info.End.Format("02/01/2006 à 15:04:05")},
		{"Durée", duration(info.End.Sub(info.Start))},
		{"Options", opts},
	})

	d.section("Synthèse")
	done := fmt.Sprintf("%d", info.Done)
	if info.Total > 0 {
		done = fmt.Sprintf("%d sur %d", info.Done, info.Total)
	}
	d.keyValues([][2]string{
		{"Fichiers analysés", done},
		{"Fichiers marqués", fmt.Sprintf("%d", len(marked))},
		{"Marquages détectés", fmt.Sprintf("%d", len(fs))},
		{"Fichiers non analysés", fmt.Sprintf("%d", len(r.Errors))},
	})
	if len(fs) > 0 {
		d.y -= 8
		var rows [][]cell
		for lv := int(detect.TresSecret); lv >= int(detect.Other); lv-- {
			if byLevel[lv] == 0 {
				continue
			}
			rows = append(rows, []cell{
				{s: detect.Level(lv).String(), f: bold, c: colLevels[lv], set: true},
				{s: fmt.Sprintf("%d", byLevel[lv])},
			})
		}
		d.table([]column{{"Niveau", 160}, {"Marquages", 80}}, rows)
	}

	d.section(fmt.Sprintf("Marquages détectés (%d)", len(fs)))
	if len(fs) == 0 {
		d.text(margin, d.y-10, regular, 9, colMuted, "Aucun marquage de classification n'a été trouvé dans les fichiers analysés.")
		d.y -= 18
	} else {
		var rows [][]cell
		for _, f := range fs {
			old := ""
			if f.Legacy {
				old = "oui"
			}
			rows = append(rows, []cell{
				{s: f.File},
				{s: f.Level, f: bold, c: colLevels[f.Rank], set: true},
				{s: f.Label},
				{s: old},
				{s: f.Where},
				{s: f.Source},
				{s: f.Excerpt},
			})
		}
		d.table([]column{{"Fichier", 190}, {"Niveau", 78}, {"Marquage", 110}, {"Ancienne mention", 44},
			{"Emplacement", 85}, {"Source", 53}, {"Extrait", 210}}, rows)
	}

	if len(r.Errors) > 0 {
		d.section(fmt.Sprintf("Fichiers non analysés (%d)", len(r.Errors)))
		d.text(margin, d.y-9, regular, 8.5, colMuted, "Ces fichiers n'ont pas pu être lus : ils peuvent contenir des marquages et doivent être vérifiés à la main.")
		d.y -= 16
		var rows [][]cell
		for _, e := range r.Errors {
			rows = append(rows, []cell{{s: e.File}, {s: e.Error}, {s: e.Detail, c: colMuted, set: true}})
		}
		d.table([]column{{"Fichier", 300}, {"Erreur", 260}, {"Détail technique", 210}}, rows)
	}

	d.decorate()
	return d.bytes(info)
}

// duration : « 1 h 02 min 05 s », « 3 min 12 s », « 8 s », « moins d'une seconde ».
func duration(d time.Duration) string {
	d = d.Round(time.Second)
	h, m, sec := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	switch {
	case d < time.Second:
		return "moins d'une seconde"
	case h > 0:
		return fmt.Sprintf("%d h %02d min %02d s", h, m, sec)
	case m > 0:
		return fmt.Sprintf("%d min %02d s", m, sec)
	}
	return fmt.Sprintf("%d s", sec)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// ---------------------------------------------------------------------------
// Sérialisation PDF

func (d *pdfDoc) bytes(info PDFInfo) []byte {
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")

	n := len(d.pages)
	// 1 catalogue, 2 arbre des pages, 3-4 polices, 5 infos, puis page / contenu.
	kids := make([]string, n)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 6+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", n, strings.Join(kids, " ")))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	obj(fmt.Sprintf("<< /Title %s /Subject %s /Producer %s /Creator %s /CreationDate (D:%s) >>",
		pdfUTF16("Rapport d'analyse DRFinder — "+info.Host),
		pdfUTF16("Analyse de "+info.Target),
		pdfUTF16("DRFinder "+info.Version),
		pdfUTF16("DRFinder"),
		info.End.Format("20060102150405")))
	for i, p := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, 7+2*i))
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		zw.Write(p.Bytes())
		zw.Close()
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", len(offsets), z.Len())
		out.Write(z.Bytes())
		out.WriteString("\nendstream\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}

// pdfString encode s en WinAnsi et l'échappe pour une chaîne PDF littérale.
func pdfString(s string) string {
	var b strings.Builder
	for _, c := range winAnsi(s) {
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c < 32 || c >= 127 {
				fmt.Fprintf(&b, "\\%03o", c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// pdfUTF16 : chaîne de texte PDF (métadonnées) en UTF-16BE, en hexadécimal.
func pdfUTF16(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

// winAnsi convertit s en CP1252 ; un caractère absent de CP1252 devient « ? »
// (après avoir tenté sa forme sans accent), un caractère de contrôle une espace.
func winAnsi(s string) []byte {
	enc := charmap.Windows1252
	out := make([]byte, 0, len(s))
	for _, r := range norm.NFC.String(s) {
		if r < 32 || r == 0x7F || (r >= 0x80 && r < 0xA0) {
			out = append(out, ' ')
			continue
		}
		if c, ok := enc.EncodeRune(r); ok {
			out = append(out, c)
			continue
		}
		if base := stripMarks(r); base != r {
			if c, ok := enc.EncodeRune(base); ok {
				out = append(out, c)
				continue
			}
		}
		switch r {
		case ' ', ' ', ' ', ' ', ' ':
			out = append(out, ' ')
		default:
			out = append(out, '?')
		}
	}
	return out
}

func stripMarks(r rune) rune {
	for _, c := range norm.NFD.String(string(r)) {
		if !unicode.Is(unicode.Mn, c) {
			return c
		}
	}
	return r
}

// ---------------------------------------------------------------------------
// Métrique des polices (AFM Adobe, millièmes de cadratin)

var helvW = [95]int{ // Helvetica, caractères 32 à 126
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

var helvBW = [95]int{ // Helvetica-Bold
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
	975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
	333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
	611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
}

// runeWidth : largeur d'un caractère WinAnsi ; les lettres accentuées prennent
// celle de leur lettre de base, quelques signes ont leur valeur propre.
func runeWidth(c byte, f font) int {
	t := &helvW
	if f == bold {
		t = &helvBW
	}
	if c >= 32 && c <= 126 {
		return t[c-32]
	}
	r := charmap.Windows1252.DecodeByte(c)
	switch r {
	case '«', '»', '–', '€', '‹', '›':
		return 556
	case '—', '…', '‰', 'Œ', 'Æ':
		return 1000
	case 'œ', 'æ':
		return 944
	case '‘', '’', '‚':
		if f == bold {
			return 278
		}
		return 222
	case '“', '”', '„':
		if f == bold {
			return 500
		}
		return 333
	case '°':
		return 400
	case ' ', '·':
		return 278
	case 'ß':
		return 611
	}
	if b := stripMarks(r); b >= 32 && b <= 126 {
		return t[b-32]
	}
	return 556
}

func textWidth(s string, f font, size float64) float64 {
	w := 0
	for _, c := range winAnsi(s) {
		w += runeWidth(c, f)
	}
	return float64(w) * size / 1000
}

// wrap coupe s en lignes d'au plus width points : aux espaces si possible,
// sinon (chemins, mots très longs) au milieu du mot. Les sauts de ligne sont conservés.
func wrap(s string, f font, size, width float64) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			cand := word
			if line != "" {
				cand = line + " " + word
			}
			if textWidth(cand, f, size) <= width {
				line = cand
				continue
			}
			if line != "" {
				out = append(out, line)
				line = ""
			}
			// Mot trop long : coupé caractère par caractère.
			for textWidth(word, f, size) > width {
				rs := []rune(word)
				k := 1
				for k < len(rs) && textWidth(string(rs[:k+1]), f, size) <= width {
					k++
				}
				out = append(out, string(rs[:k]))
				word = string(rs[k:])
			}
			line = word
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}
