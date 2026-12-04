//go:build windows

// DRFinder GUI, hôte Windows : fenêtre WebView2, dialogues natifs, icône.
package main

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed ui/icon.ico
var appIcon []byte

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

func main() {
	runtime.LockOSThread()
	hardenDLLSearch()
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
			Width:  uint(860 * scale), // fenêtre compacte ; Agrandir ou F11 pour le plein écran
			Height: uint(580 * scale),
			Center: true,
		},
	})
	if w == nil {
		noWebView2()
		os.Exit(1)
	}
	defer w.Destroy()
	setWindowIcon(uintptr(w.Window()), dataDir)
	w.SetSize(int(640*scale), int(440*scale), webview2.HintMin)

	h := winHost{w}
	a := &app{h: h}
	argPath := ""
	if len(os.Args) > 1 { // fichier ou dossier glissé sur l'icône de l'exe
		argPath = os.Args[1]
	}
	must(w.Bind("ready", func() map[string]any {
		return a.readyInfo(argPath)
	}))
	must(w.Bind("poll", a.poll))
	must(w.Bind("pickFile", func() { a.pick(false) }))
	must(w.Bind("pickFolder", func() { a.pick(true) }))
	must(w.Bind("startScan", a.startScan))
	must(w.Bind("stopScan", a.stopScan))
	must(w.Bind("openFile", a.openFile))
	must(w.Bind("revealFile", a.revealFile))
	must(w.Bind("exportReport", a.exportReport))
	must(w.Bind("clearResults", a.clearResults))
	// Fichier ou dossier déposé dans la fenêtre : la page l'envoie avec ses
	// objets File, WebView2 en donne le chemin (runtime 113+).
	w.SetFileDropHandler(dropPrefix, a.dropped)
	must(w.Bind("saveSettings", func(s settings) error { return saveSettings(s) }))
	must(w.Bind("toggleFullscreen", func() bool { return toggleFullscreen(h.hwnd()) }))
	must(w.Bind("setDarkTitleBar", func(dark bool) { setDarkTitleBar(h.hwnd(), dark) }))

	st := loadSettings()
	setDarkTitleBar(uintptr(w.Window()), st.Theme == "dark" || st.Theme == "siemens")
	w.SetHtml(buildPage(st, ""))
	w.Run()
	a.shutdown()
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// documentsDir : dossier Documents de l'utilisateur (même redirigé, OneDrive...).
func documentsDir() string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil && d != "" {
		return d
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Documents")
	}
	return os.TempDir()
}

// winHost : actions Windows (dialogues COM, ShellExecute, Explorateur).
type winHost struct{ w webview2.WebView }

func (h winHost) hwnd() uintptr { return uintptr(h.w.Window()) }

func (h winHost) pickPath(folder bool) (string, error) {
	o := DialogOptions{Title: "Choisir un fichier à analyser", Filters: []Filter{
		{"Documents et archives", "*.pdf;*.docx;*.docm;*.dotx;*.zip;*.7z;*.rar;*.tar;*.tgz;*.gz;*.bz2;*.tbz2;*.xz;*.txz"},
		{"Documents PDF et Word", "*.pdf;*.docx;*.docm;*.dotx"},
		{"Tous les fichiers", "*.*"},
	}}
	if folder {
		o = DialogOptions{Title: "Choisir un dossier à analyser", Folder: true}
	}
	return ShowDialog(h.hwnd(), o)
}

func (h winHost) savePath(name, ext, kind string) (string, error) {
	return ShowDialog(h.hwnd(), DialogOptions{
		Title: "Exporter les résultats", Save: true,
		FileName: name, DefaultExt: ext, Filters: []Filter{{kind, "*." + ext}},
	})
}

func (h winHost) open(path string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(windows.Handle(h.hwnd()), verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// reveal ouvre l'Explorateur sur le dossier, fichier sélectionné.
func (h winHost) reveal(path string) {
	if _, err := os.Stat(path); err != nil {
		path = filepath.Dir(path)
	}
	cmd := exec.Command(explorerPath())
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	cmd.Start()
	go cmd.Wait()
}

// explorerPath : chemin absolu de l'Explorateur, jamais une recherche dans le PATH.
func explorerPath() string {
	if dir, err := windows.GetSystemWindowsDirectory(); err == nil && dir != "" {
		return filepath.Join(dir, "explorer.exe")
	}
	return `C:\Windows\explorer.exe`
}

// hardenDLLSearch protège contre les DLL piégées (« DLL planting »).
// Windows cherche une DLL d'abord dans le dossier du programme, puis dans le
// dossier courant : sur une clé USB partagée, un WebView2Loader.dll déposé à
// côté de DRFinder.exe serait exécuté à la place de la copie intégrée au
// programme. Le dossier courant est retiré de la recherche ; une telle DLL à
// côté de l'exe fait refuser le démarrage (aucun usage légitime).
func hardenDLLSearch() {
	_ = windows.SetDllDirectory("") // retire le dossier courant de la recherche
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dll := filepath.Join(filepath.Dir(exe), "WebView2Loader.dll")
	if _, err := os.Stat(dll); err != nil {
		return
	}
	title, _ := windows.UTF16PtrFromString("DRFinder")
	msg, _ := windows.UTF16PtrFromString("Un fichier WebView2Loader.dll se trouve à côté de DRFinder.exe :\n" + dll +
		"\n\nDRFinder contient sa propre copie de ce composant et ne charge pas une DLL déposée à côté de lui " +
		"(elle pourrait avoir été modifiée). Supprimez ce fichier, puis relancez DRFinder.")
	windows.MessageBox(0, msg, title, windows.MB_ICONERROR|windows.MB_OK)
	os.Exit(1)
}

// --- Plein écran (F11) : la fenêtre perd son cadre et couvre l'écran où elle
// se trouve ; au second appel, elle retrouve son style et sa place.

var fullscreen struct {
	on    bool
	style uintptr
	place windowPlacement
}

type windowPlacement struct {
	length, flags, showCmd uint32
	minPos, maxPos         [2]int32
	normal                 [4]int32
}

type monitorInfo struct {
	size    uint32
	monitor [4]int32 // left, top, right, bottom
	work    [4]int32
	flags   uint32
}

const (
	gwlStyle            = ^uintptr(15) // GWL_STYLE (-16)
	wsOverlappedWindow  = 0x00CF0000
	monitorDefaultNear  = 2
	swpNoZOrder         = 0x0004
	swpNoOwnerZOrder    = 0x0200
	swpFrameChanged     = 0x0020
	swpNoMoveSizeZOrder = 0x0001 | 0x0002 | 0x0004
)

var (
	procGetWindowLong      = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLong      = user32.NewProc("SetWindowLongPtrW")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfo     = user32.NewProc("GetMonitorInfoW")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
)

// toggleFullscreen bascule le plein écran ; renvoie le nouvel état.
func toggleFullscreen(hwnd uintptr) bool {
	if procGetWindowLong.Find() != nil { // Windows 32 bits : fonctions sans « Ptr »
		procGetWindowLong = user32.NewProc("GetWindowLongW")
		procSetWindowLong = user32.NewProc("SetWindowLongW")
	}
	if !fullscreen.on {
		style, _, _ := procGetWindowLong.Call(hwnd, gwlStyle)
		fullscreen.place = windowPlacement{length: uint32(unsafe.Sizeof(windowPlacement{}))}
		if r, _, _ := procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&fullscreen.place))); r == 0 {
			return false
		}
		mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
		mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultNear)
		if r, _, _ := procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
			return false
		}
		fullscreen.style, fullscreen.on = style, true
		procSetWindowLong.Call(hwnd, gwlStyle, style&^wsOverlappedWindow)
		m := mi.monitor
		procSetWindowPos.Call(hwnd, 0, uintptr(m[0]), uintptr(m[1]), uintptr(m[2]-m[0]), uintptr(m[3]-m[1]),
			swpNoOwnerZOrder|swpFrameChanged|swpNoZOrder)
		return true
	}
	fullscreen.on = false
	procSetWindowLong.Call(hwnd, gwlStyle, fullscreen.style)
	procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&fullscreen.place)))
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMoveSizeZOrder|swpNoOwnerZOrder|swpFrameChanged)
	return false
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
