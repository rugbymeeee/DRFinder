#!/bin/sh
# DRFinder pour macOS : double-cliquez sur ce fichier.
# L'interface s'ouvre dans votre navigateur ; fermez la fenêtre du Terminal pour quitter.
cd "$(dirname "$0")" || exit 1
case "$(uname -m)" in
  arm64) bin=bin/drfinder-gui-arm64 ;;   # Mac Apple Silicon (M1, M2...)
  *)     bin=bin/drfinder-gui-intel ;;   # Mac Intel
esac
# Fichiers copiés depuis un téléchargement : macOS les met en quarantaine.
xattr -dr com.apple.quarantine . 2>/dev/null
[ -x "$bin" ] || chmod +x "$bin" 2>/dev/null
exec "./$bin" "$@"
