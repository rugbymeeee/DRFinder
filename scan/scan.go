// Package scan orchestre l'analyse : parcours des chemins, extraction,
// détection et OCR. Il est partagé par la ligne de commande et l'interface.
package scan

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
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
	File    string `json:"file"`
	Label   string `json:"label"`
	Level   string `json:"level"`            // Très Secret, Secret, Diffusion Restreinte, C3, C2, C1, Autre
	Rank    int    `json:"rank"`             // 6 (Très Secret) à 0 (Autre), pour trier
	Legacy  bool   `json:"legacy,omitempty"` // mention antérieure à la réforme de 2021
	Where   string `json:"where"`
	Source  string `json:"source"` // texte | image/OCR
	Excerpt string `json:"excerpt"`
}

// FileError est un fichier qui n'a pas pu être analysé.
type FileError struct {
	File   string `json:"file"`
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"` // message technique d'origine
}

// Result est le résultat d'un fichier.
type Result struct {
	Path     string
	Findings []Finding
	Err      error
}

// Options règle l'analyse.
type Options struct {
	NoOCR     bool   // ne pas lire les images
	OCRAlways bool   // lire les images même si le texte contient déjà un marquage
	WithDR    bool   // détecter le sigle « DR » seul
	NoIndus   bool   // ne pas détecter les niveaux industriels C1 à C3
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

// Supported indique si le fichier est un format analysé.
func Supported(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".pdf", ".docx", ".docm", ".dotx":
		return true
	}
	return false
}

// List renvoie les fichiers à analyser sous les chemins donnés.
func List(ctx context.Context, paths []string) (files []string, errs []FileError) {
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
			if !d.IsDir() && Supported(p) && !strings.HasPrefix(d.Name(), "~$") {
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

	files, walkErrs := List(ctx, paths)
	if h.Total != nil {
		h.Total(len(files) + len(walkErrs))
	}
	for _, e := range walkErrs {
		if h.Result != nil {
			h.Result(Result{Path: e.File, Err: friendly(fmt.Errorf("%s", e.Error), e.File, -1)})
		}
	}

	jobs := make(chan string)
	results := make(chan Result, 64)
	var wg sync.WaitGroup
	for i := 0; i < o.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				if r, ok := runFile(ctx, p, o, det, engine); ok {
					results <- r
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

	for r := range results {
		if h.Result != nil {
			h.Result(r)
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
func runFile(ctx context.Context, p string, o Options, det *detect.Detector, engine *lazyOCR) (Result, bool) {
	fctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	tick := func() { last.Store(time.Now().UnixNano()) }
	done := make(chan Result, 1)
	go func() { done <- scanFile(fctx, p, o, det, engine, tick) }()
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case r := <-done:
			return r, true
		case <-ctx.Done():
			return Result{}, false
		case <-t.C:
			if time.Since(time.Unix(0, last.Load())) > fileStall {
				return Result{Path: p, Err: errStalled}, true
			}
		}
	}
}

func scanFile(ctx context.Context, p string, o Options, det *detect.Detector, engine *lazyOCR, tick func()) (res Result) {
	res.Path = p
	var size int64 = -1
	defer func() {
		if r := recover(); r != nil {
			res.Err = &ReadError{Msg: "Erreur interne pendant l'analyse de ce fichier", Detail: fmt.Sprint(r)}
		}
		res.Err = friendly(res.Err, p, size)
	}()
	info, err := os.Stat(p)
	if err != nil {
		res.Err = err
		return
	}
	size = info.Size()
	if info.Size() > o.MaxMB<<20 {
		res.Err = &ReadError{Msg: fmt.Sprintf("Fichier trop volumineux (%d Mo), ignoré", info.Size()>>20)}
		return
	}
	if !Supported(p) {
		res.Err = &ReadError{Msg: "Format non pris en charge (PDF ou DOCX attendu)"}
		return
	}
	isPDF := strings.EqualFold(filepath.Ext(p), ".pdf")

	var chunks []extract.Chunk
	if isPDF {
		chunks, err = extract.PDFText(p, tick)
	} else {
		chunks, err = extract.DOCX(p)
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
			imgs, _ = extract.PDFImages(p)
		} else {
			imgs, _ = extract.DOCXImages(p)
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
