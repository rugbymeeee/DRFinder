//go:build windows

// DRFinder GUI : interface Windows (WebView2) aux couleurs de la charte Siemens.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"drfinder/scan"
)

const version = "1.1.0"

var (
	//go:embed ui/index.html
	pageHTML string
	//go:embed ui/style.css
	pageCSS string
	//go:embed ui/app.js
	pageJS string
	//go:embed ui/icons.js
	pageIcons string
	//go:embed ui/icon.ico
	appIcon []byte
)

type app struct {
	w webview2.WebView

	mu       sync.Mutex
	pending  []map[string]any
	running  bool
	cancel   context.CancelFunc
	findings []scan.Finding
	errs     []scan.FileError
}

type scanOpts struct {
	OCR    bool   `json:"ocr"`
	Always bool   `json:"always"`
	DR     bool   `json:"dr"`
	Perf   string `json:"perf"`
}

// settings : réglages de l'interface, dans %LOCALAPPDATA%\DRFinder\settings.json.
type settings struct {
	Theme  string `json:"theme"` // system | light | dark | siemens
	Perf   string `json:"perf"`  // eco | balanced | fast
	OCR    bool   `json:"ocr"`
	Always bool   `json:"always"`
	DR     bool   `json:"dr"`
}

func defaultSettings() settings { return settings{Theme: "system", Perf: "balanced", OCR: true} }

func (s *settings) sanitize() {
	switch s.Theme {
	case "system", "light", "dark", "siemens":
	default:
		s.Theme = "system"
	}
	switch s.Perf {
	case "eco", "balanced", "fast":
	default:
		s.Perf = "balanced"
	}
}

// settingsPath : en mode portable (clé USB), les réglages restent sur la clé,
// à côté de l'exe ; sinon dans le profil Windows de l'utilisateur.
func settingsPath() string {
	if dir := portableDir(); dir != "" {
		return filepath.Join(dir, "DRFinder.settings.json")
	}
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "DRFinder", "settings.json")
}

var portable = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(exe)
	root, _ := windows.UTF16PtrFromString(filepath.VolumeName(dir) + `\`)
	_, forced := os.Stat(filepath.Join(dir, "DRFinder.portable"))
	if windows.GetDriveType(root) != windows.DRIVE_REMOVABLE && forced != nil {
		return "" // ni clé USB, ni mode portable forcé
	}
	// Le support doit être inscriptible (clé verrouillée en écriture : profil Windows).
	f, err := os.CreateTemp(dir, ".drfinder-*")
	if err != nil {
		return ""
	}
	f.Close()
	os.Remove(f.Name())
	return dir
})

// portableDir renvoie le dossier de l'exe s'il est lancé depuis une clé USB
// (ou si un fichier DRFinder.portable est posé à côté : utile pour les disques
// USB que Windows présente comme des disques fixes). Sinon "".
func portableDir() string { return portable() }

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

func main() {
	runtime.LockOSThread()
	setDPIAware()
	// Priorité « inférieure à la normale » : l'analyse ne gêne pas le reste du poste.
	windows.SetPriorityClass(windows.CurrentProcess(), windows.BELOW_NORMAL_PRIORITY_CLASS)

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "DRFinder", "WebView2")
	scale := dpiScale()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "DRFinder — Détection des marquages de classification",
			Width:  uint(1180 * scale),
			Height: uint(820 * scale),
			Center: true,
		},
	})
	if w == nil {
		noWebView2()
		os.Exit(1)
	}
	defer w.Destroy()
	setWindowIcon(uintptr(w.Window()), dataDir)
	w.SetSize(int(900*scale), int(640*scale), webview2.HintMin)

	a := &app{w: w}
	argPath := ""
	if len(os.Args) > 1 { // fichier ou dossier glissé sur l'icône de l'exe
		argPath = os.Args[1]
	}
	must(w.Bind("ready", func() {
		a.eval("drf.init", map[string]any{"version": version, "path": argPath})
	}))
	must(w.Bind("pickFile", func() { a.pick(false) }))
	must(w.Bind("pickFolder", func() { a.pick(true) }))
	must(w.Bind("startScan", a.startScan))
	must(w.Bind("stopScan", a.stopScan))
	must(w.Bind("openFile", a.openFile))
	must(w.Bind("revealFile", a.revealFile))
	must(w.Bind("exportReport", a.exportReport))
	must(w.Bind("saveSettings", func(s settings) error { return saveSettings(s) }))
	must(w.Bind("setDarkTitleBar", func(dark bool) { setDarkTitleBar(a.hwnd(), dark) }))

	st := loadSettings()
	setDarkTitleBar(uintptr(w.Window()), st.Theme == "dark" || st.Theme == "siemens")
	stJSON, _ := json.Marshal(st) // json échappe < > & : sûr dans une balise <script>
	page := strings.NewReplacer(
		"/*SETTINGS*/", string(stJSON),
		"/*CSS*/", pageCSS,
		"/*ICONS*/", pageIcons,
		"/*APP*/", pageJS,
	).Replace(pageHTML)
	w.SetHtml(page)
	w.Run()

	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
	}
	a.mu.Unlock()
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// eval appelle une fonction JavaScript avec des arguments sérialisés en JSON,
// depuis n'importe quelle goroutine.
func (a *app) eval(fn string, args ...any) {
	parts := make([]string, len(args))
	for i, v := range args {
		b, _ := json.Marshal(v) // json échappe aussi U+2028/2029
		parts[i] = string(b)
	}
	js := fn + "(" + strings.Join(parts, ",") + ")"
	a.w.Dispatch(func() { a.w.Eval(js) })
}

func (a *app) hwnd() uintptr { return uintptr(a.w.Window()) }

func (a *app) toast(msg string, isErr bool) { a.eval("drf.toast", msg, isErr) }

func (a *app) pick(folder bool) {
	go func() {
		o := DialogOptions{Title: "Choisir un fichier à analyser", Filters: []Filter{
			{"Documents PDF et Word", "*.pdf;*.docx;*.docm;*.dotx"},
			{"Tous les fichiers", "*.*"},
		}}
		if folder {
			o = DialogOptions{Title: "Choisir un dossier à analyser", Folder: true}
		}
		p, err := ShowDialog(a.hwnd(), o)
		if err != nil {
			a.toast(err.Error(), true)
			return
		}
		if p != "" {
			a.eval("drf.picked", p)
		}
	}()
}

// push met un événement en file ; flush les envoie par lots pour ne pas
// surcharger l'interface quand des milliers de fichiers défilent.
func (a *app) push(ev map[string]any) {
	a.mu.Lock()
	a.pending = append(a.pending, ev)
	a.mu.Unlock()
}

func (a *app) flush() {
	a.mu.Lock()
	evs := a.pending
	a.pending = nil
	a.mu.Unlock()
	if len(evs) > 0 {
		a.eval("drf.events", evs)
	}
}

func (a *app) startScan(path string, o scanOpts) error {
	path = strings.Trim(strings.TrimSpace(path), `"`)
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
	a.findings, a.errs, a.pending = nil, nil, nil
	a.mu.Unlock()

	workers := workersFor(o.Perf)

	go func() {
		stop := make(chan struct{})
		go func() {
			t := time.NewTicker(150 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					a.flush()
				case <-stop:
					return
				}
			}
		}()

		err := scan.Run(ctx, scan.Options{NoOCR: !o.OCR, OCRAlways: o.Always, WithDR: o.DR, Workers: workers},
			[]string{path}, scan.Hooks{
				OCRStatus: func(ok bool, msg string) { a.eval("drf.ocr", ok, msg) },
				Total:     func(n int) { a.push(map[string]any{"type": "total", "n": n}) },
				Result: func(r scan.Result) {
					ev := map[string]any{"type": "result", "path": r.Path}
					a.mu.Lock()
					if r.Err != nil {
						ev["error"] = r.Err.Error()
						a.errs = append(a.errs, scan.FileError{File: r.Path, Error: r.Err.Error()})
					} else if len(r.Findings) > 0 {
						ev["findings"] = r.Findings
						a.findings = append(a.findings, r.Findings...)
					}
					a.mu.Unlock()
					a.push(ev)
				},
			})
		close(stop)
		done := map[string]any{"type": "done"}
		if err != nil {
			done["error"] = err.Error()
			done["cancelled"] = errors.Is(err, context.Canceled)
		}
		a.mu.Lock()
		a.running, a.cancel = false, nil
		a.mu.Unlock()
		a.push(done)
		a.flush()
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
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	if err := windows.ShellExecute(windows.Handle(a.hwnd()), verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		a.toast("Impossible d'ouvrir le fichier : "+err.Error(), true)
	}
}

// revealFile ouvre l'explorateur sur le dossier, fichier sélectionné.
func (a *app) revealFile(path string) {
	if strings.ContainsAny(path, "\"\r\n") {
		return
	}
	if _, err := os.Stat(path); err != nil {
		path = filepath.Dir(path)
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
	go cmd.Wait()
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
		o := DialogOptions{Title: "Exporter les résultats", Save: true}
		if format == "json" {
			o.FileName, o.DefaultExt, o.Filters = name+".json", "json", []Filter{{"Rapport JSON", "*.json"}}
		} else {
			o.FileName, o.DefaultExt, o.Filters = name+".csv", "csv", []Filter{{"Tableau CSV (Excel)", "*.csv"}}
		}
		p, err := ShowDialog(a.hwnd(), o)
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
		a.toast("Résultats exportés : "+filepath.Base(p), false)
	}()
}

// --- DPI : rendu net sur les écrans à 125 %, 150 %...

var user32 = windows.NewLazySystemDLL("user32.dll")

func setDPIAware() {
	if p := user32.NewProc("SetProcessDpiAwarenessContext"); p.Find() == nil {
		const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		if r, _, _ := p.Call(perMonitorV2); r != 0 {
			return
		}
	}
	if p := user32.NewProc("SetProcessDPIAware"); p.Find() == nil {
		p.Call()
	}
}

func dpiScale() float64 {
	if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
		if dpi, _, _ := p.Call(); dpi >= 96 {
			return float64(dpi) / 96
		}
	}
	return 1
}

// setWindowIcon applique l'icône DRFinder à la fenêtre et à la barre des tâches.
// L'icône est intégrée au programme ; Windows ne sait la charger que depuis un
// fichier, d'où une copie dans le dossier de données de l'application.
func setWindowIcon(hwnd uintptr, dataDir string) {
	p := filepath.Join(filepath.Dir(dataDir), "drfinder.ico")
	if b, err := os.ReadFile(p); err != nil || len(b) != len(appIcon) {
		if os.MkdirAll(filepath.Dir(p), 0o755) != nil || os.WriteFile(p, appIcon, 0o644) != nil {
			return
		}
	}
	path, _ := windows.UTF16PtrFromString(p)
	loadImage := user32.NewProc("LoadImageW")
	sendMessage := user32.NewProc("SendMessageW")
	const imageIcon, lrLoadFromFile, wmSetIcon = 1, 0x10, 0x80
	for _, ic := range []struct{ which, px uintptr }{{0, 16}, {1, 32}} { // ICON_SMALL, ICON_BIG
		px := uintptr(float64(ic.px) * dpiScale())
		if h, _, _ := loadImage.Call(0, uintptr(unsafe.Pointer(path)), imageIcon, px, px, lrLoadFromFile); h != 0 {
			sendMessage.Call(hwnd, wmSetIcon, ic.which, h)
		}
	}
}

// setDarkTitleBar assortit la barre de titre Windows au thème (Windows 10 20H1+ / 11).
func setDarkTitleBar(hwnd uintptr, dark bool) {
	dwm := windows.NewLazySystemDLL("dwmapi.dll")
	p := dwm.NewProc("DwmSetWindowAttribute")
	if p.Find() != nil {
		return
	}
	var v int32
	if dark {
		v = 1
	}
	// 20 = DWMWA_USE_IMMERSIVE_DARK_MODE ; 19 sur les Windows 10 plus anciens.
	if r, _, _ := p.Call(hwnd, 20, uintptr(unsafe.Pointer(&v)), 4); r != 0 {
		p.Call(hwnd, 19, uintptr(unsafe.Pointer(&v)), 4)
	}
}

// noWebView2 : ce poste n'a pas le composant d'affichage de l'interface.
// On propose la version ligne de commande, si elle est à côté de l'exe (clé USB).
func noWebView2() {
	title, _ := windows.UTF16PtrFromString("DRFinder")
	base := "L'interface de DRFinder a besoin du composant Microsoft Edge WebView2, absent de ce poste " +
		"(il est inclus dans Windows 11 et dans Windows 10 à jour).\n\n"
	cli := ""
	if exe, err := os.Executable(); err == nil {
		if c := filepath.Join(filepath.Dir(exe), "drfinder.exe"); !strings.EqualFold(c, exe) {
			if _, err := os.Stat(c); err == nil {
				cli = c
			}
		}
	}
	if cli == "" {
		m, _ := windows.UTF16PtrFromString(base + "Copiez drfinder.exe (version ligne de commande, sans prérequis) à côté de DRFinder.exe pour analyser quand même.")
		windows.MessageBox(0, m, title, windows.MB_ICONWARNING|windows.MB_OK)
		return
	}
	m, _ := windows.UTF16PtrFromString(base + "Lancer la version ligne de commande (drfinder.exe), qui fonctionne sans ce composant ?")
	if r, _ := windows.MessageBox(0, m, title, windows.MB_ICONWARNING|windows.MB_YESNO); r == 6 { // IDYES
		cmd := exec.Command(cli)
		cmd.Dir = filepath.Dir(cli)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000010} // CREATE_NEW_CONSOLE
		cmd.Start()
	}
}
