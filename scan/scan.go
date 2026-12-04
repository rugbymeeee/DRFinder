// Package scan orchestre l'analyse : parcours des chemins, extraction,
// détection et OCR. Il est partagé par la ligne de commande et l'interface.
package scan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"drfinder/detect"
	"drfinder/extract"
	"drfinder/ocr"
)

// Finding est un marquage trouvé dans un fichier.
type Finding struct {
	File      string `json:"file"`                // chemin affiché (« archive.zip › dossier/doc.pdf » dans une archive)
	Container string `json:"container,omitempty"` // archive sur le disque qui contient le document
	Inner     string `json:"inner,omitempty"`     // chemin du document dans l'archive
	Label     string `json:"label"`
	Level     string `json:"level"`            // Très Secret, Secret, Diffusion Restreinte, C3, C2, C1, Autre
	Rank      int    `json:"rank"`             // 6 (Très Secret) à 0 (Autre), pour trier
	Legacy    bool   `json:"legacy,omitempty"` // mention antérieure à la réforme de 2021
	Where     string `json:"where"`
	Source    string `json:"source"` // texte | image/OCR
	Excerpt   string `json:"excerpt"`
}

// FileError est un fichier qui n'a pas pu être analysé.
type FileError struct {
	File   string `json:"file"`
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"` // message technique d'origine
}

// Result est le résultat d'un document.
type Result struct {
	Path      string // chemin affiché ; pour un document d'archive : « archive › chemin interne »
	Container string // archive sur le disque, pour un document contenu dans une archive
	Inner     string // chemin dans l'archive (« sous.zip › doc.pdf » pour une archive imbriquée)
	Findings  []Finding
	Err       error
}

// ArchiveSep sépare l'archive et le chemin du document dans le chemin affiché.
const ArchiveSep = " › "

// Options règle l'analyse.
type Options struct {
	NoOCR     bool   // ne pas lire les images
	OCRAlways bool   // lire les images même si le texte contient déjà un marquage
	WithDR    bool   // détecter le sigle « DR » seul
	NoIndus   bool   // ne pas détecter les niveaux industriels C1 à C3
	NoArchive bool   // ne pas ouvrir les archives (zip, 7z, rar, tar)
	Patterns  string // fichier de motifs supplémentaires
	Workers   int    // fichiers traités en parallèle (0 = nombre de cœurs)
	MaxMB     int64  // taille max d'un fichier (0 = 200 Mo)
}

// Hooks reçoit les événements de l'analyse. Tous les champs sont facultatifs.
// Total et Result sont appelés depuis une seule goroutine, dans l'ordre ;
// OCRStatus est appelé une fois, depuis un worker, au premier besoin d'OCR.
type Hooks struct {
	OCRStatus func(available bool, msg string) // état du moteur OCR
	Total     func(n int)                      // nombre de fichiers à analyser
	Result    func(r Result)                   // un fichier terminé
}

// Supported indique si le fichier est un format analysé : document ou archive.
func Supported(p string) bool {
	return IsDocument(p) || IsArchive(p)
}

// IsDocument : PDF ou document Word.
func IsDocument(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".pdf", ".docx", ".docm", ".dotx":
		return true
	}
	return false
}

// IsArchive : zip, 7z, rar, tar (éventuellement compressé).
func IsArchive(p string) bool {
	return extract.ArchiveKind(p) != ""
}

// List renvoie les fichiers à analyser sous les chemins donnés (archives
// comprises si archives est vrai).
func List(ctx context.Context, paths []string, archives bool) (files []string, errs []FileError) {
	for _, root := range paths {
		info, err := os.Stat(root)
		if err != nil {
			errs = append(errs, FileError{File: root, Error: err.Error()})
			continue
		}
		if !info.IsDir() {
			files = append(files, root)
			continue
		}
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil {
				return nil // dossier inaccessible : on continue
			}
			if !d.IsDir() && (IsDocument(p) || archives && IsArchive(p)) && !strings.HasPrefix(d.Name(), "~$") {
				files = append(files, p)
			}
			return nil
		})
	}
	return files, errs
}

// Run analyse les chemins. Les erreurs de parcours sont renvoyées comme des
// résultats en erreur. L'annulation de ctx arrête l'analyse entre deux fichiers.
func Run(ctx context.Context, o Options, paths []string, h Hooks) error {
	det, err := detect.New(detect.Config{WithDR: o.WithDR, NoIndustrial: o.NoIndus, Extra: o.Patterns})
	if err != nil {
		return fmt.Errorf("motifs : %w", err)
	}
	if o.Workers < 1 {
		o.Workers = runtime.NumCPU()
	}
	if o.MaxMB <= 0 {
		o.MaxMB = 200
	}

	var engine *lazyOCR
	if !o.NoOCR {
		engine = &lazyOCR{workers: o.Workers, status: h.OCRStatus, cache: map[[32]byte][]string{}}
		defer engine.Close()
	}

	files, walkErrs := List(ctx, paths, !o.NoArchive)
	if h.Total != nil {
		h.Total(len(files) + len(walkErrs))
	}
	for _, e := range walkErrs {
		if h.Result != nil {
			h.Result(Result{Path: e.File, Err: friendly(fmt.Errorf("%s", e.Error), e.File, -1)})
		}
	}

	jobs := make(chan string)
	results := make(chan []Result, 64)
	var wg sync.WaitGroup
	for i := 0; i < o.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				if rs, ok := runFile(ctx, p, o, det, engine); ok {
					results <- rs
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, f := range files {
			select {
			case jobs <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	total := len(files) + len(walkErrs)
	for rs := range results {
		// Une archive compte pour un fichier au départ, puis pour chacun de ses documents.
		if len(rs) != 1 {
			total += len(rs) - 1
			if h.Total != nil {
				h.Total(total)
			}
		}
		for _, r := range rs {
			if h.Result != nil {
				h.Result(r)
			}
		}
	}
	return ctx.Err()
}

// fileStall : un fichier dont la lecture n'avance plus pendant ce délai est
// abandonné et signalé en erreur (analyseur bloqué par un fichier piégé ou très
// endommagé). C'est un délai d'inactivité : un gros document qui progresse
// (pages lues, images reconnues) n'est jamais interrompu.
const fileStall = 3 * time.Minute

var errStalled = &ReadError{Msg: "Analyse abandonnée : la lecture de ce fichier n'avance plus (fichier piégé ou très endommagé)"}

// runFile analyse un fichier sous surveillance. ok=false si l'analyse a été
// arrêtée : le résultat partiel n'est pas rapporté. Un fichier qui bloque
// l'analyseur ne bloque ainsi ni la suite de l'analyse, ni le bouton Arrêter.
func runFile(ctx context.Context, p string, o Options, det *detect.Detector, engine *lazyOCR) ([]Result, bool) {
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	tick := func() { last.Store(time.Now().UnixNano()) }
	done := make(chan []Result, 1)
	go func() { done <- scanFile(fctx, p, o, det, engine, tick) }()
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case r := <-done:
			return r, true
		case <-ctx.Done():
			return nil, false
		case <-t.C:
			if time.Since(time.Unix(0, last.Load())) > fileStall {
				return []Result{{Path: p, Err: errStalled}}, true
			}
		}
	}
}

// scanFile analyse un fichier du disque : un document, ou une archive dont
// chaque document donne un résultat.
func scanFile(ctx context.Context, p string, o Options, det *detect.Detector, engine *lazyOCR, tick func()) []Result {
	fail := func(err error, size int64) []Result {
		return []Result{{Path: p, Err: friendly(err, p, size)}}
	}
	info, err := os.Stat(p)
	if err != nil {
		return fail(err, -1)
	}
	size := info.Size()
	if size > o.MaxMB<<20 {
		return fail(&ReadError{Msg: fmt.Sprintf("Fichier trop volumineux (%d Mo), ignoré", size>>20)}, size)
	}
	kind := extract.ArchiveKind(p)
	if !IsDocument(p) && (kind == "" || o.NoArchive) {
		return fail(&ReadError{Msg: "Format non pris en charge (PDF, Word ou archive attendu)"}, size)
	}
	src, f, err := extract.OpenFile(p)
	if err != nil {
		return fail(err, size)
	}
	defer f.Close()
	if kind != "" && !IsDocument(p) {
		a := &archiveScan{ctx: ctx, container: p, o: o, det: det, engine: engine, tick: tick,
			entryLimit: min(o.MaxMB, maxEntryMB) << 20}
		if err := a.walk(kind, src, p, p, "", 0); err != nil {
			a.out = append(a.out, Result{Path: p, Err: friendly(err, p, size)})
		}
		if len(a.out) == 0 {
			a.out = append(a.out, Result{Path: p}) // archive sans document à analyser
		}
		return a.out
	}
	return []Result{scanDoc(ctx, p, src, o, det, engine, tick)}
}

// Garde-fous contre les archives piégées (« bombes » de décompression,
// archives imbriquées à l'infini) : sans eux, une archive de quelques Ko peut
// occuper la mémoire ou le processeur pendant des heures.
const (
	maxEntryMB      = 100     // taille maximale d'un document décompressé en mémoire (Mo)
	maxArchiveDepth = 3       // archive dans une archive dans une archive
	maxArchiveFiles = 10000   // documents analysés par archive
	maxArchiveBytes = 4 << 30 // volume décompressé par archive
)

type archiveScan struct {
	ctx        context.Context
	container  string // archive sur le disque
	o          Options
	det        *detect.Detector
	engine     *lazyOCR
	tick       func()
	entryLimit int64

	out   []Result
	files int
	bytes int64
}

// walk parcourt une archive. display : chemin affiché de l'archive ; inner :
// son chemin dans l'archive de niveau supérieur ("" au premier niveau).
func (a *archiveScan) walk(kind string, src extract.Source, diskPath, display, inner string, depth int) (err error) {
	defer func() {
		if r := recover(); r != nil { // bibliothèque d'archive en difficulté sur un fichier malformé
			err = &ReadError{Msg: "Archive endommagée : lecture interrompue", Detail: fmt.Sprint(r)}
		}
	}()
	return extract.WalkArchive(kind, src, diskPath, func(e extract.ArchiveEntry) error {
		if err := a.ctx.Err(); err != nil {
			return err
		}
		a.tick()
		name := extract.CleanEntryName(e.Name)
		base := path.Base(name)
		subKind := extract.ArchiveKind(name)
		isDoc := IsDocument(name)
		if strings.HasPrefix(base, "~$") || (!isDoc && subKind == "") {
			return nil // ni document ni archive : ignoré
		}
		if !isDoc && depth+1 >= maxArchiveDepth {
			return nil // archive trop profondément imbriquée
		}
		shown := display + ArchiveSep + name
		in := name
		if inner != "" {
			in = inner + ArchiveSep + name
		}
		if a.files++; a.files > maxArchiveFiles {
			a.out = append(a.out, Result{Path: a.container, Err: &ReadError{
				Msg: fmt.Sprintf("Archive tronquée : seuls les %d premiers documents ont été analysés", maxArchiveFiles)}})
			return extract.ErrStopWalk
		}
		res := func(err error) {
			a.out = append(a.out, Result{Path: shown, Container: a.container, Inner: in, Err: friendly(err, name, -1)})
		}
		if e.Encrypted {
			res(&ReadError{Msg: "Protégé par mot de passe dans l'archive : contenu illisible"})
			return nil
		}
		if e.Size > a.entryLimit {
			res(&ReadError{Msg: fmt.Sprintf("Trop volumineux une fois décompressé (%d Mo), ignoré", e.Size>>20)})
			return nil
		}
		rc, err := e.Open()
		if err != nil {
			res(err)
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(rc, a.entryLimit+1))
		rc.Close()
		if err != nil {
			res(err)
			return nil
		}
		if int64(len(data)) > a.entryLimit {
			res(&ReadError{Msg: fmt.Sprintf("Trop volumineux une fois décompressé (plus de %d Mo), ignoré", a.entryLimit>>20)})
			return nil
		}
		if a.bytes += int64(len(data)); a.bytes > maxArchiveBytes {
			a.out = append(a.out, Result{Path: a.container, Err: &ReadError{
				Msg: "Archive tronquée : volume décompressé trop important (plus de 4 Go)"}})
			return extract.ErrStopWalk
		}
		mem := bytes.NewReader(data)
		if !isDoc { // archive imbriquée
			if err := a.walk(subKind, mem, "", shown, in, depth+1); err != nil {
				if errors.Is(err, context.Canceled) {
					return err
				}
				res(err)
			}
			return nil
		}
		r := scanDoc(a.ctx, shown, mem, a.o, a.det, a.engine, a.tick)
		r.Container, r.Inner = a.container, in
		for i := range r.Findings {
			r.Findings[i].Container, r.Findings[i].Inner = a.container, in
		}
		a.out = append(a.out, r)
		return nil
	})
}

// scanDoc analyse un document (PDF ou Word) lu depuis le disque ou depuis une
// archive. p est le chemin affiché ; son extension donne le format.
func scanDoc(ctx context.Context, p string, src extract.Source, o Options, det *detect.Detector, engine *lazyOCR, tick func()) (res Result) {
	res.Path = p
	size := src.Size()
	defer func() {
		if r := recover(); r != nil {
			res.Err = &ReadError{Msg: "Erreur interne pendant l'analyse de ce fichier", Detail: fmt.Sprint(r)}
		}
		res.Err = friendly(res.Err, p, size)
	}()
	if size == 0 {
		res.Err = &ReadError{Msg: "Fichier vide"}
		return
	}
	isPDF := strings.EqualFold(filepath.Ext(p), ".pdf")

	var chunks []extract.Chunk
	var err error
	if isPDF {
		chunks, err = extract.PDFText(src, tick)
	} else {
		chunks, err = extract.DOCX(src)
	}
	textErr := err
	tick()

	seen := map[string]bool{}
	add := func(where, source, text string) {
		for _, m := range det.Find(text, markingZone(where)) {
			key := m.Label + "|" + where
			if seen[key] {
				continue
			}
			seen[key] = true
			res.Findings = append(res.Findings, Finding{File: p, Label: m.Label, Level: m.Level.String(), Rank: int(m.Level),
				Legacy: m.Legacy, Where: where, Source: source, Excerpt: m.Excerpt})
		}
	}
	for _, c := range chunks {
		add(c.Where, "texte", c.Text)
	}

	// Images : seulement si le texte ne contient aucun marquage (ou option
	// « images systématiques »). Elles ne sont lues qu'à ce moment-là.
	if engine.usable() && ctx.Err() == nil && (len(res.Findings) == 0 || o.OCRAlways) {
		var imgs []extract.Image
		if isPDF {
			imgs, _ = extract.PDFImages(src)
		} else {
			imgs, _ = extract.DOCXImages(src)
		}
		tick()
		fe := fileEngine{l: engine, ctx: ctx, tick: tick}
		hit := func(t string) bool { return len(det.Find(t, false)) > 0 }
		for _, im := range imgs {
			if ctx.Err() != nil {
				break
			}
			texts, cached := engine.cached(im.Data)
			if !cached {
				texts = ocrImage(ctx, fe, im, hit)
				if ctx.Err() != nil {
					break // lecture interrompue : rien à mettre en cache
				}
				engine.store(im.Data, texts)
			}
			for _, txt := range texts {
				add(im.Where, "image/OCR", txt)
			}
		}
	}
	if textErr != nil && len(res.Findings) == 0 {
		res.Err = textErr
	}
	return
}

// markingZone : emplacements où figurent normalement les marquages. Un niveau
// industriel (C1 à C3) y est retenu même au milieu d'une ligne.
func markingZone(where string) bool {
	switch where {
	case "en-tête", "pied de page", "propriétés":
		return true
	}
	return false
}

// Angles essayés sur les tampons quand la lecture droite ne donne rien.
var retryAngles = []float64{-12, 12, -16, 16, -8, 8, -20, 20, -4, 4, -24, 24}

// ocrImage lit une image en plusieurs passes et s'arrête dès qu'un texte
// contient un marquage : 1) image brute ; 2) niveaux de gris débruités et
// agrandis ; 3) encre de couleur isolée (tampon posé sur le texte), redressée ;
// 4) pour les petites images seulement, rotations. L'image n'est décodée
// qu'une fois ; trop grande, elle n'est lue que brute (passe 1).
func ocrImage(ctx context.Context, engine ocr.Engine, im extract.Image, hit func(string) bool) []string {
	txt, err := engine.Recognize(im.Data, im.Ext)
	if err == nil && hit(txt) {
		return []string{txt}
	}
	src, ok := ocr.Decode(im.Data)
	if !ok || ctx.Err() != nil {
		return []string{txt}
	}
	p := ocr.Prepare(src)
	if t, err := engine.Recognize(ocr.PNG(p.Img), "png"); err == nil {
		if hit(t) {
			return []string{t}
		}
		txt += "\n" + t
	}
	if m, ok := ocr.StampMask(src); ok {
		src = nil // l'original n'est plus utile : mémoire rendue plus tôt
		for _, a := range append([]float64{0}, retryAngles...) {
			if ctx.Err() != nil {
				return []string{txt}
			}
			img := m
			if a != 0 {
				img = ocr.Rotate(m, a)
			}
			if t, err := engine.Recognize(ocr.PNG(img), "png"); err == nil && hit(t) {
				return []string{t}
			}
		}
	}
	if !p.Small {
		return []string{txt}
	}
	for _, a := range retryAngles {
		if ctx.Err() != nil {
			break
		}
		t, err := engine.Recognize(ocr.PNG(ocr.Rotate(p.Img, a)), "png")
		if err == nil && hit(t) {
			return []string{t}
		}
	}
	return []string{txt}
}

// fileEngine relaie le moteur partagé pour un fichier : il refuse de lire
// après un arrêt et signale chaque lecture comme un progrès (délai par fichier).
type fileEngine struct {
	l    *lazyOCR
	ctx  context.Context
	tick func()
}

func (f fileEngine) Recognize(data []byte, ext string) (string, error) {
	if err := f.ctx.Err(); err != nil {
		return "", err
	}
	t, err := f.l.Recognize(data, ext)
	f.tick()
	return t, err
}

func (f fileEngine) Close() {}

// lazyOCR démarre le moteur OCR au premier besoin réel (un PDF ou DOCX sans
// image ne lance jamais PowerShell ni tesseract) et garde en cache le texte lu
// pour chaque image : un logo ou un en-tête répété dans tous les documents
// d'un même modèle n'est lu qu'une fois.
type lazyOCR struct {
	workers int
	status  func(bool, string)

	once   sync.Once
	eng    ocr.Engine
	err    error
	failed bool // moteur indisponible : on n'extrait plus les images

	mu    sync.Mutex
	cache map[[32]byte][]string
}

const maxCachedImages = 20000

func (l *lazyOCR) start() {
	l.once.Do(func() {
		ocr.CleanupTemp() // restes d'une session interrompue
		l.eng, l.err = ocr.New(l.workers)
		l.mu.Lock()
		l.failed = l.err != nil
		l.mu.Unlock()
		if l.status != nil {
			if l.err != nil {
				l.status(false, l.err.Error())
			} else {
				l.status(true, "")
			}
		}
	})
}

// usable : faut-il extraire les images ? (vrai tant que le moteur n'a pas échoué)
func (l *lazyOCR) usable() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.failed
}

func (l *lazyOCR) Recognize(data []byte, ext string) (string, error) {
	l.start()
	if l.err != nil {
		return "", l.err
	}
	return l.eng.Recognize(data, ext)
}

// Close arrête le moteur. On n'attend pas plus de 2 s : une lecture d'image
// en cours ne doit pas retarder la fin d'une analyse arrêtée par l'utilisateur.
func (l *lazyOCR) Close() {
	if l.eng == nil {
		return
	}
	done := make(chan struct{})
	go func() { l.eng.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func (l *lazyOCR) cached(data []byte) ([]string, bool) {
	k := sha256.Sum256(data)
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.cache[k]
	return t, ok
}

func (l *lazyOCR) store(data []byte, texts []string) {
	k := sha256.Sum256(data)
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.cache) >= maxCachedImages {
		clear(l.cache)
	}
	l.cache[k] = texts
}
