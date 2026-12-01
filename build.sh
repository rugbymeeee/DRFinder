#!/bin/sh
# Construit les binaires autonomes dans dist/, un dossier par système :
#   dist/Windows/  DRFinder.exe (interface, WebView2)   drfinder.exe (ligne de commande)
#   dist/Mac/      DRFinder.command (lanceur de l'interface, double-clic)
#                  drfinder (lanceur ligne de commande) et les binaires arm64 / intel
#   dist/Linux/    drfinder (ligne de commande)   drfinder-gui (interface dans le navigateur)
# Icône, manifeste et version de DRFinder.exe : cmd/drfinder-gui/rsrc_windows_amd64.syso,
# régénéré depuis winres/ par : cd winres && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out ../cmd/drfinder-gui/rsrc
# -p 2 limite la compilation à 2 tâches pour ne pas saturer le poste.
set -e
cd "$(dirname "$0")"
rm -rf dist
mkdir -p dist/Windows dist/Mac/bin dist/Linux
export CGO_ENABLED=0
b() { GOOS=$1 GOARCH=$2 go build -p 2 -trimpath -ldflags "-s -w $5" -o "$3" "$4"; echo "-> $3"; }

b windows amd64 dist/Windows/drfinder.exe .
b windows amd64 dist/Windows/DRFinder.exe ./cmd/drfinder-gui "-H windowsgui"
b darwin  arm64 dist/Mac/bin/drfinder-arm64 .
b darwin  amd64 dist/Mac/bin/drfinder-intel .
b darwin  arm64 dist/Mac/bin/drfinder-gui-arm64 ./cmd/drfinder-gui
b darwin  amd64 dist/Mac/bin/drfinder-gui-intel ./cmd/drfinder-gui
b linux   amd64 dist/Linux/drfinder .
b linux   amd64 dist/Linux/drfinder-gui ./cmd/drfinder-gui

cp packaging/mac/DRFinder.command packaging/mac/drfinder dist/Mac/
chmod +x dist/Mac/DRFinder.command dist/Mac/drfinder dist/Mac/bin/* dist/Linux/*
cp packaging/LISEZMOI.txt dist/
ls -lhR dist
