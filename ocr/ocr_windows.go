//go:build windows

package ocr

import (
	"bufio"
	"encoding/base64"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
)

// Script PowerShell : charge Windows.Media.Ocr une seule fois puis traite
// les chemins reçus ligne par ligne sur stdin. Chaque résultat se termine par <<END>>.
const psScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
[Console]::InputEncoding = [Text.Encoding]::UTF8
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
[Console]::Out.WriteLine('READY')
$max = [Windows.Media.Ocr.OcrEngine]::MaxImageDimension
while ($null -ne ($line = [Console]::In.ReadLine())) {
  try {
    $p = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($line))
    $f = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync($p)) ([Windows.Storage.StorageFile])
    $s = Await ($f.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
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
    [Console]::Out.WriteLine(($r.Lines | ForEach-Object { $_.Text }) -join ' ')
    $b.Dispose(); $s.Dispose()
  } catch { [Console]::Out.WriteLine('') }
  [Console]::Out.WriteLine('<<END>>')
}
`

type winOCR struct {
	mu  sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

// New démarre un unique processus PowerShell hébergeant le moteur OCR Windows.
func New(_ int) (Engine, error) {
	u := utf16.Encode([]rune(psScript))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		b[2*i], b[2*i+1] = byte(v), byte(v>>8)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	// CREATE_NO_WINDOW : aucune console ne s'ouvre, même depuis l'interface graphique.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &winOCR{cmd: cmd, in: in, out: bufio.NewReaderSize(outPipe, 1<<16)}
	for {
		line, err := w.out.ReadString('\n')
		if err != nil {
			w.Close()
			return nil, errors.New("moteur OCR Windows indisponible (Windows 10+ requis)")
		}
		switch strings.TrimSpace(line) {
		case "READY":
			return w, nil
		case "NOENGINE":
			w.Close()
			return nil, errors.New("aucune langue OCR installée dans Windows (Paramètres > Langue)")
		}
	}
}

func (w *winOCR) Recognize(p string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Chemin en base64 : aucun souci d'encodage console avec les accents.
	if _, err := io.WriteString(w.in, base64.StdEncoding.EncodeToString([]byte(p))+"\n"); err != nil {
		return "", err
	}
	var sb strings.Builder
	for {
		line, err := w.out.ReadString('\n')
		if err != nil {
			return sb.String(), err
		}
		if strings.TrimSpace(line) == "<<END>>" {
			return sb.String(), nil
		}
		sb.WriteString(line)
	}
}

func (w *winOCR) Close() {
	w.in.Close()
	w.cmd.Wait()
}
