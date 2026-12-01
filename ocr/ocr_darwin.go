//go:build darwin

package ocr

import (
	"bufio"
	"encoding/base64"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Script JavaScript for Automation (osascript) : il utilise le moteur de
// reconnaissance de texte intégré à macOS (framework Vision, macOS 10.15+ ;
// français à partir de macOS 11) via le pont Objective-C. Il reçoit les images
// elles-mêmes, en base64, une par ligne sur stdin (rien n'est écrit sur le
// disque) et répond une ligne base64 par image.
const jxaScript = `
ObjC.import("Foundation");
function out(s) {
  $.NSFileHandle.fileHandleWithStandardOutput.writeData($(s + "\n").dataUsingEncoding($.NSUTF8StringEncoding));
}
function b64(s) {
  return $(s).dataUsingEncoding($.NSUTF8StringEncoding).base64EncodedStringWithOptions(0).js;
}
function recognize(b64data) {
  var data = $.NSData.alloc.initWithBase64EncodedStringOptions($(b64data), 0);
  var handler = $.VNImageRequestHandler.alloc.initWithDataOptions(data, $({}));
  var req = $.VNRecognizeTextRequest.alloc.init;
  req.recognitionLevel = 0; // précis
  req.usesLanguageCorrection = true;
  try { req.recognitionLanguages = $(["fr-FR", "en-US"]); } catch (e) {}
  if (!handler.performRequestsError($([req]), null)) return "";
  var res = req.results, lines = [];
  for (var i = 0; i < res.count; i++) {
    var c = res.objectAtIndex(i).topCandidates(1);
    if (c.count > 0) lines.push(c.objectAtIndex(0).string.js);
  }
  return lines.join("\n");
}
function run() {
  try {
    ObjC.import("Vision");
    if (typeof $.VNRecognizeTextRequest === "undefined" || !$.VNRecognizeTextRequest.alloc) throw "absent";
  } catch (e) { out("NOENGINE"); return; }
  out("READY");
  // Une requête par ligne : « M: » suivi de l'image en base64 (ASCII pur :
  // un bloc lu ne coupe jamais un caractère). Les morceaux d'une longue ligne
  // sont accumulés puis joints une seule fois.
  var stdin = $.NSFileHandle.fileHandleWithStandardInput, parts = [];
  for (;;) {
    var data = stdin.availableData;
    if (data.length == 0) return; // fin : le programme a fermé l'entrée
    var s = $.NSString.alloc.initWithDataEncoding(data, $.NSUTF8StringEncoding).js, i;
    while ((i = s.indexOf("\n")) >= 0) {
      parts.push(s.slice(0, i)); s = s.slice(i + 1);
      var line = parts.join(""); parts = [];
      var text = "";
      try { text = recognize(line.slice(2)); } catch (e) { text = ""; }
      out(b64(text));
    }
    if (s.length) parts.push(s);
  }
}
`

// Le processus osascript est relancé régulièrement : le pont Objective-C ne
// libère pas toute la mémoire des images tant qu'il tourne.
const visionRecycle = 150

type visionOCR struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	used int
}

// New démarre le moteur OCR de macOS (Vision). S'il est indisponible, tesseract
// est utilisé s'il a été installé (Homebrew).
func New(workers int) (Engine, error) {
	v := &visionOCR{}
	err := v.start()
	if err == nil {
		return v, nil
	}
	if t, terr := newTesseract(workers); terr == nil {
		return t, nil
	}
	return nil, err
}

func (v *visionOCR) start() error {
	cmd := exec.Command("osascript", "-l", "JavaScript", "-e", jxaScript)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("moteur OCR de macOS indisponible (osascript introuvable)")
	}
	v.cmd, v.in, v.out, v.used = cmd, in, bufio.NewReaderSize(outPipe, 1<<16), 0

	ready := make(chan string, 1)
	go func() {
		line, _ := v.out.ReadString('\n')
		ready <- strings.TrimSpace(line)
	}()
	select {
	case r := <-ready:
		if r == "READY" {
			return nil
		}
		v.stop()
		if r == "NOENGINE" {
			return errors.New("moteur OCR de macOS indisponible (macOS 10.15 ou plus récent requis)")
		}
		return errors.New("moteur OCR de macOS indisponible")
	case <-time.After(30 * time.Second):
		v.stop()
		return errors.New("moteur OCR de macOS : pas de réponse")
	}
}

func (v *visionOCR) stop() {
	if v.in != nil {
		v.in.Close()
	}
	if v.cmd != nil {
		done := make(chan struct{})
		go func() { v.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			v.cmd.Process.Kill()
			<-done
		}
	}
	v.cmd, v.in, v.out = nil, nil, nil
}

func (v *visionOCR) Recognize(data []byte, _ string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cmd == nil || v.used >= visionRecycle {
		v.stop()
		if err := v.start(); err != nil {
			return "", err
		}
	}
	v.used++
	// Pas de réponse à temps : le moteur est arrêté, puis relancé à l'image suivante.
	proc := v.cmd.Process
	timer := time.AfterFunc(90*time.Second, func() { proc.Kill() })
	defer timer.Stop()
	if _, err := io.WriteString(v.in, "M:"+base64.StdEncoding.EncodeToString(data)+"\n"); err != nil {
		v.stop()
		return "", err
	}
	line, err := v.out.ReadString('\n')
	if err != nil {
		v.stop() // processus tombé : il sera relancé à l'image suivante
		return "", err
	}
	txt, err := base64.StdEncoding.DecodeString(strings.TrimSpace(line))
	return string(txt), err
}

func (v *visionOCR) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stop()
}
