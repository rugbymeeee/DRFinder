//go:build !windows

// DRFinder GUI, hôte macOS et Linux : la même page que sous Windows, affichée
// dans le navigateur du poste. Elle est servie par ce programme sur une adresse
// locale (127.0.0.1, port aléatoire), joignable seulement depuis ce poste, et
// protégée par une clé aléatoire : rien n'est installé, rien ne sort du poste.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Fermeture automatique quand la page ne donne plus signe de vie (onglet fermé).
// Large marge : les navigateurs ralentissent les onglets en arrière-plan.
const idleExit = 5 * time.Minute

func main() {
	// Priorité basse : l'analyse ne gêne pas le reste du poste.
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10)

	argPath := ""
	if len(os.Args) > 1 { // fichier ou dossier passé en argument (ou glissé sur le lanceur)
		argPath = os.Args[1]
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		fatal("générateur aléatoire indisponible : " + err.Error())
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal("impossible d'ouvrir l'adresse locale : " + err.Error())
	}
	s := &server{
		a:       &app{h: unixHost{}},
		token:   hex.EncodeToString(key),
		addr:    ln.Addr().String(),
		argPath: argPath,
		last:    time.Now(),
	}
	s.cookie = "drf_" + s.addr[strings.LastIndexByte(s.addr, ':')+1:] // une clé par instance
	go (&http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}).Serve(ln)

	url := "http://" + s.addr + "/?k=" + s.token
	fmt.Printf("DRFinder %s — l'interface s'ouvre dans votre navigateur.\n", version)
	fmt.Printf("Si elle n'apparaît pas, ouvrez cette adresse (locale, réservée à ce poste) :\n\n  %s\n\n", url)
	fmt.Println("Fermez cette fenêtre (ou Ctrl+C) pour quitter DRFinder.")
	openBrowser(url)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
loop:
	for {
		select {
		case <-sig:
			break loop
		case <-tick.C:
			if !s.a.isRunning() && s.idle() > idleExit {
				fmt.Println("La page DRFinder est fermée depuis plusieurs minutes : arrêt.")
				break loop
			}
		}
	}
	s.a.shutdown()
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "DRFinder :", msg)
	os.Exit(1)
}

// ---------- réglages ----------

// portable : dossier du programme s'il est lancé depuis un support amovible
// (/Volumes sur Mac, /media sur Linux) ou si un fichier DRFinder.portable est
// posé à côté, et que ce dossier est inscriptible. Sinon "".
var portable = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir := filepath.Dir(exe)
	removable := false
	for _, pre := range []string{"/Volumes/", "/media/", "/run/media/", "/mnt/"} {
		if strings.HasPrefix(dir, pre) {
			removable = true
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "DRFinder.portable")); err != nil && !removable {
		return ""
	}
	f, err := os.CreateTemp(dir, ".drfinder-*")
	if err != nil {
		return "" // clé verrouillée en écriture : réglages dans le profil
	}
	f.Close()
	os.Remove(f.Name())
	return dir
})

// settingsPath : à côté du programme en mode portable, sinon dans le profil
// (~/Library/Application Support/DRFinder sur Mac, ~/.config/DRFinder sous Linux).
func settingsPath() string {
	if dir := portable(); dir != "" {
		return filepath.Join(dir, "DRFinder.settings.json")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "DRFinder", "settings.json")
}

// ---------- serveur local ----------

type server struct {
	a       *app
	token   string
	cookie  string
	addr    string // 127.0.0.1:port
	argPath string

	mu   sync.Mutex
	last time.Time // dernier appel de la page
}

func (s *server) touch() {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
}

func (s *server) idle() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.last)
}

func (s *server) valid(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(s.token)) == 1
}

func (s *server) authed(r *http.Request) bool {
	c, err := r.Cookie(s.cookie)
	return err == nil && s.valid(c.Value)
}

const csp = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Un autre nom d'hôte pointant vers 127.0.0.1 (rebinding DNS) est refusé.
	if r.Host != s.addr {
		http.Error(w, "Hôte refusé", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")

	switch {
	case r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		if k := r.URL.Query().Get("k"); k != "" && s.valid(k) {
			http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else if !s.authed(r) {
			http.Error(w, "Accès refusé : ouvrez l'adresse complète affichée dans la fenêtre de DRFinder.", http.StatusForbidden)
			return
		}
		s.touch()
		h.Set("Content-Security-Policy", csp)
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, buildPage(loadSettings(), shimJS))

	case strings.HasPrefix(r.URL.Path, "/api/") && r.Method == http.MethodPost:
		if !s.authed(r) {
			http.Error(w, "Accès refusé", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+s.addr {
			http.Error(w, "Origine refusée", http.StatusForbidden)
			return
		}
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			http.Error(w, "JSON attendu", http.StatusUnsupportedMediaType)
			return
		}
		s.touch()
		var args []json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&args); err != nil {
			http.Error(w, "Requête invalide", http.StatusBadRequest)
			return
		}
		res, err := s.call(strings.TrimPrefix(r.URL.Path, "/api/"), args)
		out := map[string]any{"result": res}
		if err != nil {
			out = map[string]any{"error": err.Error()}
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)

	default:
		http.NotFound(w, r)
	}
}

// arg décode l'argument i de l'appel (absent : valeur zéro).
func arg(args []json.RawMessage, i int, v any) error {
	if i >= len(args) {
		return nil
	}
	return json.Unmarshal(args[i], v)
}

// call relaie un appel de la page, comme les liaisons WebView2 sous Windows.
func (s *server) call(name string, args []json.RawMessage) (any, error) {
	a := s.a
	switch name {
	case "ready":
		return a.readyInfo(s.argPath), nil
	case "poll":
		return a.poll(), nil
	case "pickFile":
		a.pick(false)
	case "pickFolder":
		a.pick(true)
	case "startScan":
		var p string
		var o scanOpts
		if err := errors.Join(arg(args, 0, &p), arg(args, 1, &o)); err != nil {
			return nil, err
		}
		return nil, a.startScan(p, o)
	case "stopScan":
		a.stopScan()
	case "clearResults":
		return nil, a.clearResults()
	case "openFile", "revealFile":
		var p string
		if err := arg(args, 0, &p); err != nil {
			return nil, err
		}
		if name == "openFile" {
			a.openFile(p)
		} else {
			a.revealFile(p)
		}
	case "exportReport":
		var f string
		if err := arg(args, 0, &f); err != nil {
			return nil, err
		}
		a.exportReport(f)
	case "saveSettings":
		st := defaultSettings()
		if err := arg(args, 0, &st); err != nil {
			return nil, err
		}
		return nil, saveSettings(st)
	case "setDarkTitleBar":
		// sans objet : la barre de titre est celle du navigateur
	default:
		return nil, fmt.Errorf("fonction inconnue : %s", name)
	}
	return nil, nil
}

// shimJS définit les fonctions attendues par app.js (window.ready, window.poll...)
// comme des appels au serveur local. app.js est ainsi identique sous Windows.
const shimJS = `(function () {
  var names = ["ready", "poll", "pickFile", "pickFolder", "startScan", "stopScan", "openFile",
               "revealFile", "exportReport", "saveSettings", "setDarkTitleBar", "clearResults"];
  names.forEach(function (n) {
    window[n] = function () {
      var args = Array.prototype.slice.call(arguments);
      return fetch("/api/" + n, {
        method: "POST", credentials: "same-origin", cache: "no-store",
        headers: { "Content-Type": "application/json" }, body: JSON.stringify(args)
      }).then(function (r) { return r.json(); })
        .then(function (j) { if (j.error) throw j.error; return j.result; });
    };
  });
})();
`

// ---------- actions du système ----------

type unixHost struct{}

func openBrowser(url string) {
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, url)
	if err := cmd.Start(); err == nil {
		go cmd.Wait()
	}
}

// absPath : chemin absolu, pour qu'un nom commençant par « - » ne soit jamais lu comme une option.
func absPath(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil || !strings.HasPrefix(p, "/") {
		return "", errors.New("chemin invalide")
	}
	return p, nil
}

func (unixHost) open(p string) error {
	p, err := absPath(p)
	if err != nil {
		return err
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, p)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (unixHost) reveal(p string) {
	p, err := absPath(p)
	if err != nil {
		return
	}
	_, statErr := os.Stat(p)
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "darwin" && statErr == nil:
		cmd = exec.Command("open", "-R", p) // Finder, fichier sélectionné
	case runtime.GOOS == "darwin":
		cmd = exec.Command("open", filepath.Dir(p))
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(p))
	}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

var errNoPicker = errors.New("aucun sélecteur de fichiers disponible : saisissez le chemin dans le champ Cible")

const macPick = `on run argv
	tell current application
		activate
		if item 1 of argv is "folder" then
			return POSIX path of (choose folder with prompt "Choisir un dossier à analyser")
		else
			return POSIX path of (choose file with prompt "Choisir un document ou une archive à analyser" of type {"com.adobe.pdf", "org.openxmlformats.wordprocessingml.document", "public.zip-archive", "public.archive", "pdf", "docx", "docm", "dotx", "zip", "7z", "rar", "tar", "tgz", "gz", "bz2", "xz"})
		end if
	end tell
end run`

const macSave = `on run argv
	tell current application
		activate
		return POSIX path of (choose file name with prompt "Exporter les résultats" default name (item 1 of argv) default location (path to downloads folder))
	end tell
end run`

func (unixHost) pickPath(folder bool) (string, error) {
	kind := "file"
	if folder {
		kind = "folder"
	}
	if runtime.GOOS == "darwin" {
		p, err := osascript(macPick, kind)
		if err != nil {
			return "", errNoPicker
		}
		if len(p) > 1 {
			p = strings.TrimSuffix(p, "/")
		}
		return p, nil
	}
	if z, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--title=Choisir un document ou une archive à analyser",
			"--file-filter=Documents et archives | *.pdf *.PDF *.docx *.docm *.dotx *.zip *.7z *.rar *.tar *.tgz *.gz *.bz2 *.xz"}
		if folder {
			args = []string{"--file-selection", "--directory", "--title=Choisir un dossier à analyser"}
		}
		return dialog(z, args...)
	}
	if k, err := exec.LookPath("kdialog"); err == nil {
		home, _ := os.UserHomeDir()
		if folder {
			return dialog(k, "--title", "Choisir un dossier à analyser", "--getexistingdirectory", home)
		}
		return dialog(k, "--title", "Choisir un fichier à analyser", "--getopenfilename", home, "*.pdf *.docx *.docm *.dotx *.zip *.7z *.rar *.tar *.tgz *.gz *.bz2 *.xz|Documents et archives")
	}
	return "", errNoPicker
}

func (unixHost) savePath(name, ext, kind string) (string, error) {
	switch {
	case runtime.GOOS == "darwin":
		if p, err := osascript(macSave, name); err == nil {
			return p, nil
		}
	default:
		dl := downloadsDir()
		if z, err := exec.LookPath("zenity"); err == nil {
			return dialog(z, "--file-selection", "--save", "--confirm-overwrite",
				"--title=Exporter les résultats", "--filename="+filepath.Join(dl, name))
		}
		if k, err := exec.LookPath("kdialog"); err == nil {
			return dialog(k, "--title", "Exporter les résultats", "--getsavefilename", filepath.Join(dl, name), "*."+ext+"|"+kind)
		}
	}
	// Pas de dialogue disponible : rapport enregistré dans Téléchargements.
	return filepath.Join(downloadsDir(), name), nil
}

func downloadsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	for _, d := range []string{"Downloads", "Téléchargements"} {
		if st, err := os.Stat(filepath.Join(home, d)); err == nil && st.IsDir() {
			return filepath.Join(home, d)
		}
	}
	return home
}

// documentsDir : dossier Documents de l'utilisateur (dossier XDG sous Linux).
func documentsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	if runtime.GOOS == "linux" {
		if out, err := exec.Command("xdg-user-dir", "DOCUMENTS").Output(); err == nil {
			if d := strings.TrimSpace(string(out)); d != "" && d != home && filepath.IsAbs(d) {
				return d
			}
		}
	}
	return filepath.Join(home, "Documents")
}

// osascript exécute un script AppleScript ; les valeurs passent en arguments
// (jamais insérées dans le texte du script). Annulation : "", nil.
func osascript(script string, args ...string) (string, error) {
	cmd := exec.Command("osascript", append([]string{"-e", script}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if strings.Contains(stderr.String(), "-128") { // « User canceled »
			return "", nil
		}
		return "", fmt.Errorf("%v : %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// dialog lance zenity ou kdialog ; un code de sortie 1 signifie « annulé ».
func dialog(bin string, args ...string) (string, error) {
	out, err := exec.Command(bin, args...).Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
