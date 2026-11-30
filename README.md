# DRFinder

Recherche les marquages de classification dans les documents **PDF** et **DOCX**, que le marquage soit du texte (corps, en-tête, pied de page, filigrane, propriétés) ou une **image** (tampon, en-tête image, document scanné).

Marquages reconnus :
- **français** : Diffusion Restreinte, Confidentiel (Défense), Secret Défense, Très Secret, Spécial France, Non Protégé ;
- **anglais** : Restricted, Confidential, Secret, Top Secret, NATO/EU, Official-Sensitive, FOUO.

Un mot seul (SECRET, CONFIDENTIEL, RESTRICTED…) n'est retenu qu'en MAJUSCULES, comme un vrai marquage.

## Exécutables

| Fichier | Rôle |
|---|---|
| `DRFinder.exe` | Interface graphique Windows. Nécessite WebView2, présent sur Windows 10 à jour et Windows 11. |
| `drfinder.exe` | Ligne de commande Windows |
| `drfinder` | Ligne de commande Linux |

Chaque exécutable est un fichier unique, sans installation.

## Interface Windows

Console d'analyse : cible et options sur une ligne, synthèse avec la répartition par niveau (Secret, Confidentiel, Restreint), tableau triable et filtrable, détail des occurrences (extrait, page ou en-tête, texte ou image), export CSV/JSON.

L'onglet **Paramètres** (`Ctrl+,`) permet de choisir :
- **le thème** : *Sombre* (par défaut), *Clair*, *Selon Windows* ou *Siemens* (charte « Deep Blue ») ;
- **l'utilisation du processeur** : *Économe* (¼ des cœurs), *Équilibrée* (½, par défaut) ou *Maximale* (tous).

Les réglages et les options d'analyse sont mémorisés dans `%LOCALAPPDATA%\DRFinder\settings.json`.

## Ligne de commande

```
drfinder <fichier ou dossier> [--no-ocr] [--ocr-always] [--dr] [-q] [--csv out.csv] [--json] [--patterns motifs.txt]
```

Code de retour : `0` rien trouvé, `1` marquage trouvé, `2` erreur.

## Lecture des images (OCR)

Rien n'est embarqué : DRFinder utilise le moteur de l'OS.
- **Windows 10/11** : OCR natif `Windows.Media.Ocr`, via un unique processus PowerShell caché.
- **Linux** : `tesseract` (`apt install tesseract-ocr tesseract-ocr-fra`).

Chaque image passe par plusieurs étapes, et la lecture s'arrête dès qu'un marquage est trouvé :
1. l'image brute ;
2. l'image en niveaux de gris, débruitée et agrandie ;
3. l'encre de couleur isolée, puis redressée (tampon posé sur le texte) ;
4. des rotations, pour les petites images uniquement.

Le moteur ne démarre qu'à la première image, et une image déjà lue (logo répété) n'est pas relue.

## Compilation

Prérequis : [Go](https://go.dev/dl/), version indiquée dans `go.mod` ou plus récente. Aucun compilateur C n'est nécessaire.

**Sous Windows** : double-cliquez `build.bat`, ou dans PowerShell :

```
.\build.ps1            # dist\DRFinder.exe et dist\drfinder.exe
.\build.ps1 -Linux     # ajoute dist\drfinder (Linux)
```

**Sous Linux** :

```
./build.sh             # dist/drfinder, dist/drfinder.exe, dist/DRFinder.exe
```

Tests : `go test ./...`

L'icône, le manifeste et la version de `DRFinder.exe` sont dans `cmd/drfinder-gui/rsrc_windows_amd64.syso`, généré depuis `winres/` (voir `build.sh`).

## Organisation

- `detect/` : motifs et normalisation du texte ;
- `extract/` : texte et images des PDF et DOCX ;
- `ocr/` : moteurs OCR et prétraitement des images ;
- `scan/` : orchestration, partagée par la ligne de commande et l'interface ;
- `cmd/drfinder-gui/` : interface Windows ;
- `tools/testgen/` : générateur du jeu de test FR/EN (`python3 gen_tests.py`, puis `gen_manual.py`) et `score.py`.
