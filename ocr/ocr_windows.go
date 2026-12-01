//go:build windows

package ocr

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Script PowerShell : charge Windows.Media.Ocr une seule fois, puis lit une
// requête par ligne sur stdin et répond une ligne par requête :
//
//	M:<image en base64>   image transmise en mémoire (cas normal, rien sur le disque)
//	F:<chemin en base64>  image dans un fichier (secours)
//
// Réponse : le texte lu en base64, <<MEMFAIL>> si la lecture en mémoire a
// échoué (le programme réessaie alors par fichier), <<ERR>> si l'image est illisible.
//
// Le script est passé en clair (-Command), sans -EncodedCommand ni
// -ExecutionPolicy Bypass : ces options sont typiques des logiciels malveillants
// et bloquées ou signalées par les antivirus d'entreprise (EDR). La politique
// d'exécution ne s'applique d'ailleurs qu'aux fichiers .ps1, pas à -Command.
// Le script ne doit contenir aucun guillemet double (passage en ligne de commande).
const psScript = `$ErrorActionPreference = 'Stop'
if ($ExecutionContext.SessionState.LanguageMode -ne 'FullLanguage') { [Console]::Out.WriteLine('CLM'); exit 1 }
[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1' })[0]
function Await($op, $t) { $task = $asTask.MakeGenericMethod($t).Invoke($null, @($op)); $task.Wait(-1) | Out-Null; $task.Result }
[Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime] | Out-Null
[Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType = WindowsRuntime] | Out-Null
[Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics, ContentType = WindowsRuntime] | Out-Null
[Windows.Globalization.Language, Windows.Globalization, ContentType = WindowsRuntime] | Out-Null
$eng = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage((New-Object Windows.Globalization.Language 'fr'))
if (-not $eng) { $eng = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages() }
if (-not $eng) { [Console]::Out.WriteLine('NOENGINE'); exit 1 }
$mem = $null -ne [System.IO.WindowsRuntimeStreamExtensions].GetMethod('AsRandomAccessStream', [type[]]@([System.IO.Stream]))
if ($mem) { [Console]::Out.WriteLine('READY MEM') } else { [Console]::Out.WriteLine('READY') }
$max = [Windows.Media.Ocr.OcrEngine]::MaxImageDimension
while ($null -ne ($line = [Console]::In.ReadLine())) {
  $s = $null; $b = $null; $isMem = $line.StartsWith('M:')
  try {
    $bytes = [Convert]::FromBase64String($line.Substring(2))
    if ($isMem) {
      $s = [System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream((New-Object System.IO.MemoryStream(,$bytes)))
    } else {
      $f = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync([Text.Encoding]::UTF8.GetString($bytes))) ([Windows.Storage.StorageFile])
      $s = Await ($f.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
    }
    $d = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($s)) ([Windows.Graphics.Imaging.BitmapDecoder])
    if ($d.PixelWidth -gt $max -or $d.PixelHeight -gt $max) {
      $scale = [Math]::Min($max / $d.PixelWidth, $max / $d.PixelHeight)
      $tr = New-Object Windows.Graphics.Imaging.BitmapTransform
      $tr.ScaledWidth = [uint32]($d.PixelWidth * $scale); $tr.ScaledHeight = [uint32]($d.PixelHeight * $scale)
      $b = Await ($d.GetSoftwareBitmapAsync([Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8, [Windows.Graphics.Imaging.BitmapAlphaMode]::Premultiplied, $tr, [Windows.Graphics.Imaging.ExifOrientationMode]::RespectExifOrientation, [Windows.Graphics.Imaging.ColorManagementMode]::DoNotColorManage)) ([Windows.Graphics.Imaging.SoftwareBitmap])
    } else {
      $b = Await ($d.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
    }
    $r = Await ($eng.RecognizeAsync($b)) ([Windows.Media.Ocr.OcrResult])
    $txt = ($r.Lines | ForEach-Object { $_.Text }) -join ([string][char]10)
    [Console]::Out.WriteLine([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes([string]$txt)))
  } catch {
    if ($isMem) { [Console]::Out.WriteLine('<<MEMFAIL>>') } else { [Console]::Out.WriteLine('<<ERR>>') }
  } finally {
    if ($b) { $b.Dispose() }
    if ($s) { $s.Dispose() }
  }
}
`

var (
	errMemFail    = errors.New("lecture en mémoire impossible")
	errUnreadable = errors.New("image illisible par l'OCR Windows")
)

const (
	startTimeout = 60 * time.Second // démarrage à froid de PowerShell, antivirus compris
	imageTimeout = 90 * time.Second // une image : au-delà, le moteur est relancé
)

type winOCR struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	in       io.WriteCloser
	out      *bufio.Reader
	mem      bool // transmission en mémoire disponible
	memFails int  // échecs en mémoire rattrapés par fichier, d'affilée
}

// New démarre un unique processus PowerShell hébergeant le moteur OCR Windows.
func New(_ int) (Engine, error) {
	w := &winOCR{}
	if err := w.start(); err != nil {
		return nil, err
	}
	return w, nil
}

// powershellPath : chemin absolu, jamais une recherche dans le PATH.
func powershellPath() string {
	if dir, err := windows.GetSystemDirectory(); err == nil && dir != "" {
		return filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`)
	}
	return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
}

func (w *winOCR) start() error {
	if strings.Contains(psScript, `"`) {
		return errors.New("script OCR invalide") // garde-fou : voir le commentaire de psScript
	}
	cmd := exec.Command(powershellPath(), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", psScript)
	// CREATE_NO_WINDOW : aucune console ne s'ouvre, même depuis l'interface graphique.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("moteur OCR Windows indisponible : %v", err)
	}
	w.cmd, w.in, w.out = cmd, in, bufio.NewReaderSize(outPipe, 1<<16)

	ready := make(chan string, 1)
	go func(r *bufio.Reader) {
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				ready <- ""
				return
			}
			switch l := strings.TrimSpace(line); l {
			case "READY", "READY MEM", "NOENGINE", "CLM":
				ready <- l
				return
			}
		}
	}(w.out)
	var state string
	select {
	case state = <-ready:
	case <-time.After(startTimeout):
		state = "TIMEOUT"
	}
	switch state {
	case "READY", "READY MEM":
		w.mem = state == "READY MEM"
		return nil
	}
	w.stop()
	switch state {
	case "NOENGINE":
		return errors.New("aucune langue OCR installée dans Windows (Paramètres > Langue)")
	case "CLM":
		return errors.New("la stratégie de sécurité du poste (PowerShell en mode restreint) bloque la lecture des images")
	case "TIMEOUT":
		return errors.New("moteur OCR Windows : pas de réponse (bloqué par la stratégie de sécurité du poste ?)")
	}
	return errors.New("moteur OCR Windows indisponible (Windows 10+ requis, PowerShell autorisé)")
}

func (w *winOCR) stop() {
	if w.cmd == nil {
		return
	}
	w.in.Close()
	done := make(chan struct{})
	go func(c *exec.Cmd) { c.Wait(); close(done) }(w.cmd)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		w.cmd.Process.Kill()
		<-done
	}
	w.cmd, w.in, w.out = nil, nil, nil
}

func (w *winOCR) Recognize(data []byte, ext string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd == nil { // processus tombé ou relancé après un blocage
		if err := w.start(); err != nil {
			return "", err
		}
	}
	if w.mem {
		txt, err := w.ask("M:" + base64.StdEncoding.EncodeToString(data))
		if err != errMemFail {
			if err == nil {
				w.memFails = 0
			}
			return txt, err
		}
	}
	// Secours : fichier temporaire, supprimé aussitôt après la lecture.
	txt, err := withTempFile(data, ext, func(p string) (string, error) {
		return w.ask("F:" + base64.StdEncoding.EncodeToString([]byte(p)))
	})
	if w.mem && err == nil {
		// La mémoire a échoué mais le fichier a marché : après 3 fois d'affilée,
		// on considère la lecture en mémoire comme non prise en charge sur ce poste.
		if w.memFails++; w.memFails >= 3 {
			w.mem = false
		}
	}
	return txt, err
}

// ask envoie une requête et lit la réponse. Si le moteur ne répond pas à
// temps, il est arrêté ; il sera relancé à l'image suivante.
func (w *winOCR) ask(req string) (string, error) {
	if w.cmd == nil {
		if err := w.start(); err != nil {
			return "", err
		}
	}
	proc := w.cmd.Process
	timer := time.AfterFunc(imageTimeout, func() { proc.Kill() })
	defer timer.Stop()
	if _, err := io.WriteString(w.in, req+"\n"); err != nil {
		w.stop()
		return "", err
	}
	line, err := w.out.ReadString('\n')
	if err != nil {
		w.stop()
		return "", errors.New("le moteur OCR Windows s'est arrêté")
	}
	switch line = strings.TrimSpace(line); line {
	case "<<MEMFAIL>>":
		return "", errMemFail
	case "<<ERR>>":
		return "", errUnreadable
	}
	txt, err := base64.StdEncoding.DecodeString(line)
	return string(txt), err
}

func (w *winOCR) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}
