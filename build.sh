#!/bin/sh
# Construit les binaires autonomes dans dist/ :
#   drfinder        ligne de commande Linux
#   drfinder.exe    ligne de commande Windows
#   DRFinder.exe    interface graphique Windows (WebView2)
# Icône, manifeste et version de DRFinder.exe : cmd/drfinder-gui/rsrc_windows_amd64.syso,
# régénéré depuis winres/ par : cd winres && go run github.com/tc-hib/go-winres@v0.3.3 make --in winres.json --out ../cmd/drfinder-gui/rsrc
# -p 2 limite la compilation à 2 tâches pour ne pas saturer le poste.
set -e
cd "$(dirname "$0")"
mkdir -p dist
export CGO_ENABLED=0
GOOS=linux   GOARCH=amd64 go build -p 2 -trimpath -ldflags "-s -w" -o dist/drfinder .
GOOS=windows GOARCH=amd64 go build -p 2 -trimpath -ldflags "-s -w" -o dist/drfinder.exe .
GOOS=windows GOARCH=amd64 go build -p 2 -trimpath -ldflags "-s -w -H windowsgui" -o dist/DRFinder.exe ./cmd/drfinder-gui
cp packaging/LISEZMOI.txt dist/
ls -lh dist
