# DRFinder

DRFinder recherche les marquages de protection dans les documents **PDF** et **DOCX**, y compris ceux rangés dans des **archives** (ZIP, 7z, RAR, TAR). Le marquage peut être du texte (corps, en-tête, pied de page, filigrane, propriétés) ou une **image** (tampon, en-tête en image, document scanné).

L'outil fonctionne sous **Windows**, **macOS** et **Linux**, depuis une clé USB, sans installation.

## Niveaux reconnus

| Niveau | Famille | Libellés détectés |
|---|---|---|
| **Très Secret** | Classification (secret de la défense nationale) | TRÈS SECRET, TOP SECRET ; ancienne mention TRÈS SECRET DÉFENSE |
| **Secret** | Classification (secret de la défense nationale) | SECRET, NATO/EU SECRET, NATO/EU CONFIDENTIAL ; anciennes mentions SECRET DÉFENSE et CONFIDENTIEL DÉFENSE |
| **Diffusion Restreinte** | Mention de protection (pas une classification) | DIFFUSION RESTREINTE, SPÉCIAL FRANCE, NATO/EU RESTRICTED, RESTRICTED, OFFICIAL SENSITIVE, FOUO ; sigle DR en option |
| **C3, C2, C1** | Confidentialité industrielle | voir ci-dessous ; C0 (public) n'est pas signalé |
| **Autre** | Mention générique | CONFIDENTIEL, CONFIDENTIAL |

Depuis la réforme de 2021, il ne reste que deux niveaux de classification : Secret et Très Secret. Les anciennes mentions restent détectées, car les archives en contiennent encore. Elles sont rangées dans le niveau qui les remplace et marquées « ancienne ».

Un mot seul (SECRET, CONFIDENTIEL, RESTRICTED…) n'est retenu qu'en MAJUSCULES, comme un vrai marquage.

Un « C2 » apparaît souvent ailleurs (annexe C2, référence C1-2024…). Un niveau C1 à C3 n'est donc retenu que dans quatre cas :
- il est **annoncé** : « Confidentialité : C2 », « Classification C3 », « Niveau C1 » ;
- il est **qualifié** : « C2 – Confidentiel », « C1 Usage interne » ;
- il est **seul sur sa ligne**, comme dans un tampon ou une ligne d'en-tête ;
- il se trouve dans un **en-tête, un pied de page ou les propriétés** d'un document Word, sans être collé à un nombre.

Pour désactiver ces niveaux : option `--no-industrial`, ou interrupteur « Niveaux C1–C3 » dans l'interface.

## Exécutables

`build.sh` produit les exécutables dans `dist/`, rangés par système :

| Fichier | Rôle |
|---|---|
| `Windows/DRFinder.exe` | Interface graphique. Nécessite WebView2, présent sur Windows 10 à jour et Windows 11. |
| `Windows/drfinder.exe` | Ligne de commande |
| `Mac/DRFinder.command` | Interface (double-clic). Elle s'ouvre dans le navigateur du Mac. |
| `Mac/drfinder` | Ligne de commande. Choisit seul la version Apple Silicon ou Intel (dans `Mac/bin/`). |
| `Linux/drfinder`, `Linux/drfinder-gui` | Ligne de commande ; interface dans le navigateur |

Chaque programme est un fichier unique, sans installation ni dépendance. Sur Mac, il faut **macOS 13 (Ventura) ou plus récent**.

## Interface

C'est une console d'analyse :
- la cible et les options tiennent sur une ligne ;
- une synthèse donne la répartition des fichiers par niveau, en deux familles :
  - **Défense nationale** : Très Secret, Secret, Diffusion Restreinte ;
  - **Industriel** : C3, C2, C1 ;
- un tableau triable et filtrable liste les fichiers ;
- un panneau détaille les occurrences : extrait, page ou en-tête, texte ou image ;
- **chaque analyse produit un rapport PDF**, même sans marquage ou si elle est arrêtée (voir plus bas) ; les résultats s'exportent aussi en PDF, CSV ou JSON ;
- la fenêtre s'ouvre en format compact (860×580). **Agrandir** ou **F11** la passent en plein écran, Échap en sort. En fenêtre étroite, le détail d'un fichier s'affiche par-dessus le tableau (× ou Échap pour le fermer) ;
- **Effacer** remet tout à zéro (résultats, filtres, cible). Si les résultats n'ont pas été enregistrés, un second clic confirme ;
- sous Windows, un dossier ou un fichier **glissé dans la fenêtre** devient la cible. Pendant le survol, le champ Cible s'allume. Cela demande un runtime WebView2 113 ou plus récent ; sinon, on peut toujours glisser l'élément sur l'icône de `DRFinder.exe`.

La lecture du chemin des éléments déposés vient d'une copie modifiée de `go-webview2`, dans `third_party/go-webview2` (voir `DRFINDER.md`).

L'onglet **Paramètres** (`Ctrl+,`, ou `⌘,` sur Mac) permet de choisir :
- **le thème** : *Sombre* (par défaut), *Clair*, *Selon le système* ou *Siemens* (charte « Deep Blue ») ;
- **l'utilisation du processeur** : *Économe* (¼ des cœurs), *Équilibrée* (½, par défaut) ou *Maximale* (tous).

Le même onglet rappelle aussi le référentiel des niveaux.

**Sous macOS et Linux**, la même page s'affiche dans le navigateur. Elle est servie par DRFinder à une adresse locale (`127.0.0.1`, port aléatoire), protégée ainsi :
- une clé aléatoire de 256 bits, conservée dans un cookie `HttpOnly` et `SameSite=Strict` ;
- un contrôle des en-têtes `Host` et `Origin` ;
- une politique de sécurité du contenu (CSP) stricte.

Elle n'est pas joignable depuis le réseau. Fermer la fenêtre du Terminal arrête DRFinder.

Les réglages sont enregistrés dans le profil de l'utilisateur :
- Windows : `%LOCALAPPDATA%\DRFinder` ;
- macOS : `~/Library/Application Support/DRFinder` ;
- Linux : `~/.config/DRFinder`.

Lancé depuis une clé USB, DRFinder les enregistre plutôt à côté du programme.

## Archives

Les documents contenus dans les archives **ZIP, 7z, RAR** (y compris en plusieurs volumes) et **TAR** (`.tar`, `.tar.gz`, `.tgz`, `.tar.bz2`, `.tar.xz`) sont analysés comme les autres. Chacun apparaît sur sa propre ligne, sous la forme `archive.zip › dossier/document.pdf`.

- **Lecture en mémoire :** rien n'est extrait sur le disque.
- **Archives imbriquées :** elles sont ouvertes jusqu'à 3 niveaux.
- **Garde-fous contre les archives piégées :** au plus 100 Mo par document décompressé, 10 000 documents et 4 Go décompressés par archive.
- **Mot de passe :** une archive ou un document protégé est signalé en erreur.
- **Interface :** « Ouvrir » et « Explorateur » agissent sur l'archive.
- **Désactivation :** dans Paramètres > Archives, ou avec l'option `--no-archives`.

## Ligne de commande

```
drfinder <fichier ou dossier> [--no-ocr] [--ocr-always] [--dr] [--no-industrial] [--no-archives] [-q] [--csv out.csv] [--pdf rapport.pdf] [--json] [--patterns motifs.txt]
```

Chaque ligne indique le niveau, le fichier, le libellé, l'emplacement et un extrait. Les exports CSV et JSON contiennent aussi le niveau et l'indication « ancienne mention ».

Code de retour : `0` rien trouvé, `1` marquage trouvé, `2` erreur.

## Lecture des images (OCR)

Rien n'est embarqué : DRFinder utilise le moteur du système.
- **Windows 10/11** : OCR natif `Windows.Media.Ocr`, via un unique processus PowerShell caché, lancé par son chemin absolu, avec le script en clair (ni `-EncodedCommand`, ni `-ExecutionPolicy Bypass`, que les antivirus d'entreprise signalent). Si la stratégie du poste bloque PowerShell (mode de langage restreint), DRFinder l'indique et analyse quand même le texte.
- **macOS** : moteur Vision intégré au système, via un unique processus `osascript`. Si Vision manque, `tesseract` sert de secours s'il est installé (Homebrew).
- **Linux** : `tesseract` (`apt install tesseract-ocr tesseract-ocr-fra`).

Chaque image passe par plusieurs étapes, et la lecture s'arrête dès qu'un marquage est trouvé :
1. l'image brute ;
2. l'image en niveaux de gris, débruitée et agrandie ;
3. l'encre de couleur isolée, puis redressée (tampon posé sur le texte) ;
4. des rotations, pour les petites images uniquement.

Le moteur ne démarre qu'à la première image, et une image déjà lue (logo répété) n'est pas relue.

Les images sont transmises **en mémoire** au moteur : aucun fragment des documents analysés n'est écrit sur le disque. Un fichier temporaire, supprimé aussitôt, ne sert qu'en secours, si le moteur ne sait pas lire depuis la mémoire.

## Robustesse

Un document piégé ou très endommagé ne peut pas arrêter l'analyse :
- **mémoire** : les images de plus de 200 mégapixels sont ignorées, celles de plus de 50 mégapixels ne sont pas prétraitées, les images d'un document sont plafonnées à 256 Mo, et le texte d'un document Word à 64 Mo par partie (bombes zip) ;
- **blocage** : un fichier dont la lecture n'avance plus pendant 3 minutes est abandonné et signalé en erreur, et « Arrêter » n'attend pas un fichier bloqué ;
- **moteur OCR** : relancé automatiquement s'il s'arrête ou ne répond plus.

## Rapport PDF

À la fin de chaque analyse, l'interface enregistre un rapport PDF :
- **Emplacement :** dans le dossier `Rapports`, à côté du programme quand il est lancé depuis une clé USB ; sinon dans `Documents/DRFinder/Rapports`.
- **Nom du fichier :** `DRFinder_<poste>_<date>_<heure>.pdf`.
- **Ouverture :** la notification de fin d'analyse et le lien « Rapport PDF » de la barre d'état l'ouvrent.
- **Contenu :**
  - **Identification :** nom du poste, utilisateur, système, version, cible, horaires, durée, options, statut (terminée, interrompue, échec) ;
  - **Synthèse :** fichiers analysés, marqués, non lus, et nombre de marquages par niveau ;
  - **Tableau des marquages :** fichier (chemin complet, y compris dans une archive), niveau, marquage, ancienne mention, emplacement, source et extrait ;
  - **Liste des fichiers non analysés**, à vérifier à la main.
- **Bandeau :** en haut et en bas de chaque page, il indique le niveau le plus élevé dont le rapport cite des extraits.
- **Ligne de commande :** l'option `--pdf rapport.pdf` produit le même rapport.

Le rapport n'est lisible que par son propriétaire (droits 600 sous macOS et Linux). Comme il cite les mentions trouvées, DRFinder le signale lui-même s'il est analysé à son tour.

Les rapports (PDF, CSV, JSON) citent les chemins et des extraits des documents analysés : ils doivent être protégés au même niveau que ces documents.

## Compilation

Prérequis : [Go](https://go.dev/dl/), version indiquée dans `go.mod` ou plus récente. Aucun compilateur C n'est nécessaire : tout se compile depuis n'importe quel système.

**Sous Windows** : double-cliquez `build.bat`, ou dans PowerShell :

```
.\build.ps1            # dist\Windows\
.\build.ps1 -Mac       # ajoute dist\Mac\
.\build.ps1 -All       # Windows, Mac et Linux
```

**Sous Linux ou macOS** :

```
./build.sh             # dist/Windows, dist/Mac, dist/Linux
```

Tests : `go test ./...`. L'échantillon `testdata/echantillon` (34 documents et 8 archives) s'analyse en quelques secondes ; les résultats attendus sont dans `attendus.csv`.

L'icône, le manifeste et la version de `DRFinder.exe` sont dans `cmd/drfinder-gui/rsrc_windows_amd64.syso`, généré depuis `winres/` (voir `build.sh`).

## Organisation

- `detect/` : niveaux, motifs et normalisation du texte ;
- `extract/` : texte et images des PDF et DOCX ;
- `ocr/` : moteurs OCR (Windows, macOS, tesseract) et prétraitement des images ;
- `scan/` : orchestration, partagée par la ligne de commande et l'interface ;
- `cmd/drfinder-gui/` : interface. `app.go` est commun aux deux hôtes : `main_windows.go` (WebView2) et `main_unix.go` (navigateur, pour macOS et Linux) ;
- `packaging/` : LISEZMOI de la clé USB et lanceurs Mac ;
- `tools/testgen/` : générateurs de jeux de test (`gen_tests.py`, `gen_manual.py`, `gen_niveaux.py`, `gen_archives.py`) et `score.py`.
