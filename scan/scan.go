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

	"drfinder/detect"
	"drfinder/extract"
	"drfinder/ocr"
)

// Finding est un marquage trouvé dans un fichier.
type Finding struct {
	File    string `json:"file"`
	Label   string `json:"label"`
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
	det, err := detect.New(o.WithDR, o.Patterns)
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
				results <- scanFile(ctx, p, o, det, engine)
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

func scanFile(ctx context.Context, p string, o Options, det *detect.Detector, engine *lazyOCR) (res Result) {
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
	var imgs []extract.Image
	wantImages := engine.usable()
	if isPDF {
		chunks, err = extract.PDFText(p)
	} else {
		chunks, imgs, err = extract.DOCX(p, wantImages)
	}
	textErr := err

	seen := map[string]bool{}
	add := func(where, source, text string) {
		for _, m := range det.Find(text) {
			key := m.Label + "|" + where
			if seen[key] {
				continue
			}
			seen[key] = true
			res.Findings = append(res.Findings, Finding{p, m.Label, where, source, m.Excerpt})
		}
	}
	for _, c := range chunks {
		add(c.Where, "texte", c.Text)
	}

	if wantImages && (len(res.Findings) == 0 || o.OCRAlways) {
		if isPDF {
			imgs, _ = extract.PDFImages(p)
		}
		for _, im := range imgs {
			if ctx.Err() != nil {
				break
			}
			texts, cached := engine.cached(im.Data)
			if !cached {
				texts = ocrImage(engine, im, func(t string) bool { return len(det.Find(t)) > 0 })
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

// Angles essayés sur les tampons quand la lecture droite ne donne rien.
var retryAngles = []float64{-12, 12, -16, 16, -8, 8, -20, 20, -4, 4, -24, 24}

// ocrImage lit une image en plusieurs passes et s'arrête dès qu'un texte
// contient un marquage : 1) image brute ; 2) niveaux de gris débruités et
// agrandis ; 3) encre de couleur isolée (tampon posé sur le texte), redressée ;
// 4) pour les petites images seulement, rotations.
func ocrImage(engine ocr.Engine, im extract.Image, hit func(string) bool) []string {
	txt, err := ocr.WithTempImage(engine, im.Data, im.Ext)
	if err == nil && hit(txt) {
		return []string{txt}
	}
	p, ok := ocr.Prepare(im.Data)
	if !ok {
		return []string{txt}
	}
	if t, err := ocr.WithTempImage(engine, ocr.PNG(p.Img), "png"); err == nil {
		if hit(t) {
			return []string{t}
		}
		txt += "\n" + t
	}
	if m, ok := ocr.StampMask(im.Data); ok {
		for _, a := range append([]float64{0}, retryAngles...) {
			img := m
			if a != 0 {
				img = ocr.Rotate(m, a)
			}
			if t, err := ocr.WithTempImage(engine, ocr.PNG(img), "png"); err == nil && hit(t) {
				return []string{t}
			}
		}
	}
	if !p.Small {
		return []string{txt}
	}
	for _, a := range retryAngles {
		t, err := ocr.WithTempImage(engine, ocr.PNG(ocr.Rotate(p.Img, a)), "png")
		if err == nil && hit(t) {
			return []string{t}
		}
	}
	return []string{txt}
}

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

func (l *lazyOCR) Recognize(p string) (string, error) {
	l.start()
	if l.err != nil {
		return "", l.err
	}
	return l.eng.Recognize(p)
}

func (l *lazyOCR) Close() {
	if l.eng != nil {
		l.eng.Close()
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
