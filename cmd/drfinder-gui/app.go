// DRFinder GUI : partie commune aux deux hôtes de l'interface.
//   - Windows : fenêtre WebView2 (main_windows.go) ;
//   - macOS et Linux : la même page, servie en local à son navigateur (main_unix.go).
//
// La page appelle des fonctions Go (ready, poll, startScan...) ; l'hôte ne fait
// que les relayer et fournir les actions propres au système (dialogues, ouverture).
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"drfinder/scan"
)

const version = "1.3.0"

var (
	//go:embed ui/index.html
	pageHTML string
	//go:embed ui/style.css
	pageCSS string
	//go:embed ui/app.js
	pageJS string
)

// host regroupe les actions qui dépendent du système.
type host interface {
	// pickPath ouvre le sélecteur de fichier ou de dossier ; "" si annulé.
	pickPath(folder bool) (string, error)
	// savePath demande où enregistrer un rapport ; "" si annulé.
	savePath(name, ext, kind string) (string, error)
	// open ouvre un document avec l'application associée.
	open(path string) error
	// reveal montre le fichier dans l'explorateur de fichiers.
	reveal(path string)
}

type app struct {
	h host

	mu       sync.Mutex
	queue    []map[string]any // événements en attente, relevés par la page (poll)
	running  bool
	cancel   context.CancelFunc
	findings []scan.Finding
	errs     []scan.FileError
}

type scanOpts struct {
	OCR    bool   `json:"ocr"`
	Always bool   `json:"always"`
	DR     bool   `json:"dr"`
	Indus  bool   `json:"indus"`
	Perf   string `json:"perf"`
}

// settings : réglages de l'interface (emplacement : settingsPath, propre au système).
type settings struct {
	Theme  string `json:"theme"` // system | light | dark | siemens
	Perf   string `json:"perf"`  // eco | balanced | fast
	OCR    bool   `json:"ocr"`
	Always bool   `json:"always"`
	DR     bool   `json:"dr"`
	Indus  bool   `json:"indus"` // niveaux industriels C1 à C3
}

func defaultSettings() settings {
	return settings{Theme: "dark", Perf: "balanced", OCR: true, Indus: true}
}

func (s *settings) sanitize() {
	switch s.Theme {
	case "system", "light", "dark", "siemens":
	default:
		s.Theme = "dark"
	}
	switch s.Perf {
	case "eco", "balanced", "fast":
	default:
		s.Perf = "balanced"
	}
}

func loadSettings() settings {
	s := defaultSettings()
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &s) // fichier abîmé : on garde les valeurs par défaut
	}
	s.sanitize()
	return s
}

func saveSettings(s settings) error {
	s.sanitize()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	p := settingsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// workersFor traduit le réglage « utilisation du processeur » en nombre de fichiers en parallèle.
func workersFor(perf string) int {
	n := runtime.NumCPU()
	switch perf {
	case "eco":
		return max(1, n/4)
	case "fast":
		return n
	default:
		return max(1, n/2)
	}
}

// buildPage assemble la page : réglages, styles et scripts intégrés.
// shim (facultatif) est exécuté avant app.js.
func buildPage(st settings, shim string) string {
	stJSON, _ := json.Marshal(st) // json échappe < > & : sûr dans une balise <script>
	return strings.NewReplacer(
		"/*SETTINGS*/", string(stJSON),
		"/*CSS*/", pageCSS,
		"/*APP*/", shim+pageJS,
	).Replace(pageHTML)
}

func (a *app) readyInfo(argPath string) map[string]any {
	return map[string]any{"version": version, "path": argPath, "platform": runtime.GOOS}
}

func (a *app) toast(msg string, isErr bool) {
	a.post(map[string]any{"type": "toast", "msg": msg, "err": isErr})
}

func (a *app) pick(folder bool) {
	go func() {
		p, err := a.h.pickPath(folder)
		if err != nil {
			a.toast(err.Error(), true)
			return
		}
		if p != "" {
			a.post(map[string]any{"type": "picked", "path": p})
		}
	}()
}

// Communication Go -> page : la page relève elle-même la file d'événements
// (poll, toutes les 150 ms pendant une analyse). Sous Windows, un envoi direct
// depuis une goroutine (Dispatch) restait bloqué jusqu'au clic suivant ; sous
// macOS et Linux, c'est le fonctionnement naturel d'une page web.
func (a *app) post(ev map[string]any) {
	a.mu.Lock()
	a.queue = append(a.queue, ev)
	a.mu.Unlock()
}

func (a *app) poll() []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	evs := a.queue
	a.queue = nil
	if evs == nil {
		return []map[string]any{}
	}
	return evs
}

func (a *app) isRunning() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running
}

func (a *app) startScan(path string, o scanOpts) error {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("chemin introuvable : %s", path)
	}
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return errors.New("une analyse est déjà en cours")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.running, a.cancel = true, cancel
	a.findings, a.errs = nil, nil
	a.mu.Unlock()

	opts := scan.Options{NoOCR: !o.OCR, OCRAlways: o.Always, WithDR: o.DR, NoIndus: !o.Indus, Workers: workersFor(o.Perf)}
	go func() {
		err := scan.Run(ctx, opts, []string{path}, scan.Hooks{
			OCRStatus: func(ok bool, msg string) { a.post(map[string]any{"type": "ocr", "ok": ok, "msg": msg}) },
			Total:     func(n int) { a.post(map[string]any{"type": "total", "n": n}) },
			Result: func(r scan.Result) {
				ev := map[string]any{"type": "result", "path": r.Path}
				a.mu.Lock()
				if r.Err != nil {
					ev["error"] = r.Err.Error()
					ev["detail"] = scan.Detail(r.Err)
					a.errs = append(a.errs, scan.FileError{File: r.Path, Error: r.Err.Error(), Detail: scan.Detail(r.Err)})
				} else if len(r.Findings) > 0 {
					ev["findings"] = r.Findings
					a.findings = append(a.findings, r.Findings...)
				}
				a.mu.Unlock()
				a.post(ev)
			},
		})
		done := map[string]any{"type": "done"}
		if err != nil {
			done["error"] = err.Error()
			done["cancelled"] = errors.Is(err, context.Canceled)
		}
		a.mu.Lock()
		a.running, a.cancel = false, nil
		a.mu.Unlock()
		a.post(done)
		cancel()
	}()
	return nil
}

func (a *app) stopScan() {
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.mu.Unlock()
}

// openFile n'ouvre que des documents analysables : jamais un exécutable.
func (a *app) openFile(path string) {
	if !scan.Supported(path) {
		return
	}
	if err := a.h.open(path); err != nil {
		a.toast("Impossible d'ouvrir le fichier : "+err.Error(), true)
	}
}

// revealFile montre le fichier dans l'explorateur (son dossier s'il a disparu).
func (a *app) revealFile(path string) {
	if strings.ContainsAny(path, "\"\r\n\x00") {
		return
	}
	a.h.reveal(path)
}

func (a *app) exportReport(format string) {
	go func() {
		a.mu.Lock()
		rep := scan.Report{
			Findings: append([]scan.Finding(nil), a.findings...),
			Errors:   append([]scan.FileError(nil), a.errs...),
		}
		a.mu.Unlock()
		name := "DRFinder_" + time.Now().Format("2006-01-02_15h04")
		var p string
		var err error
		if format == "json" {
			p, err = a.h.savePath(name+".json", "json", "Rapport JSON")
		} else {
			p, err = a.h.savePath(name+".csv", "csv", "Tableau CSV (Excel)")
		}
		if err != nil || p == "" {
			if err != nil {
				a.toast(err.Error(), true)
			}
			return
		}
		if format == "json" {
			err = scan.WriteJSON(p, rep)
		} else {
			err = scan.WriteCSV(p, rep.Findings)
		}
		if err != nil {
			a.toast("Export impossible : "+err.Error(), true)
			return
		}
		a.post(map[string]any{"type": "exported"})
		// Le rapport cite des extraits et des chemins des documents analysés.
		a.toast("Résultats exportés : "+p+". Ce rapport cite des extraits des documents analysés : protégez-le au même niveau.", false)
	}()
}

// dropMessage : message envoyé par la page avec les fichiers déposés (Windows).
const dropMessage = "drfinder:drop"

// dropped reçoit les chemins déposés dans la fenêtre et indique pour chacun
// s'il est analysable (dossier, ou fichier PDF / Word). La page choisit la cible.
func (a *app) dropped(paths []string) {
	items := []map[string]any{}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		items = append(items, map[string]any{"path": p, "dir": st.IsDir(), "ok": st.IsDir() || scan.Supported(p)})
	}
	a.post(map[string]any{"type": "dropped", "items": items, "total": len(paths)})
}

// clearResults oublie les résultats de la dernière analyse (bouton Effacer) :
// un export ne peut plus les reprendre.
func (a *app) clearResults() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.running {
		return errors.New("une analyse est en cours")
	}
	a.findings, a.errs = nil, nil
	return nil
}

func (a *app) shutdown() {
	a.stopScan()
}
