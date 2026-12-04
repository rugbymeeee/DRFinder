# Copie modifiée de github.com/jchv/go-webview2

Version d'origine : `v0.0.0-20260205173254-56598839c808` (licence MIT, voir `LICENSE`).
Branchée par la directive `replace` de `go.mod`. Le dossier `cmd/` (exemples) a été retiré.

Seule modification : la lecture des chemins des fichiers et des dossiers déposés dans la
fenêtre. La page les envoie avec `chrome.webview.postMessageWithAdditionalObjects`, et le
programme les reçoit par `SetFileDropHandler`.

- `pkg/edge/filedrop.go` (nouveau) : collection d'objets et `ICoreWebView2File`, d'après
  github.com/wailsapp/go-webview2 (MIT). La page n'envoie ces objets que si
  `postMessageWithAdditionalObjects` existe, c'est-à-dire avec un runtime 113 ou plus récent.
- `pkg/edge/corewebview2.go` : entrée `GetAdditionalObjects` ajoutée à la table des
  arguments de message.
- `pkg/edge/chromium.go` : champs `FileDropMessage` (préfixe du message) et
  `FileDropCallback`, et leur traitement dans `MessageReceived`.
- `common.go`, `webview.go` : méthode `SetFileDropHandler`.
