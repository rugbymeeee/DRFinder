// DRFinder : recherche des marquages de protection dans les fichiers PDF et DOCX,
// texte ou image : classifications (Secret, Très Secret), mention Diffusion
// Restreinte et niveaux de confidentialité industrielle (C1 à C3).
// Version ligne de commande ; l'interface graphique est dans cmd/drfinder-gui.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"drfinder/scan"
)

const version = "1.3.0"

func main() {
	var o scan.Options
	var jsonOut, quiet bool
	var csvPath, pdfPath string
	fl := flag.NewFlagSet("drfinder", flag.ExitOnError)
	fl.BoolVar(&o.NoOCR, "no-ocr", false, "ne pas analyser les images (beaucoup plus rapide)")
	fl.BoolVar(&o.OCRAlways, "ocr-always", false, "analyser les images même si un marquage texte a déjà été trouvé")
	fl.BoolVar(&o.WithDR, "dr", false, "détecter aussi le sigle « DR » seul (faux positifs possibles)")
	fl.BoolVar(&o.NoArchive, "no-archives", false, "ne pas ouvrir les archives (zip, 7z, rar, tar)")
	fl.BoolVar(&o.NoIndus, "no-industrial", false, "ne pas signaler les niveaux de confidentialité industrielle C1 à C3")
	fl.BoolVar(&jsonOut, "json", false, "sortie JSON sur la sortie standard")
	fl.BoolVar(&quiet, "q", false, "n'afficher que les fichiers marqués")
	fl.StringVar(&csvPath, "csv", "", "écrire les résultats dans ce fichier CSV")
	fl.StringVar(&pdfPath, "pdf", "", "écrire un rapport PDF (nom du poste, cible, marquages et extraits) dans ce fichier")
	fl.StringVar(&o.Patterns, "patterns", "", "fichier de motifs supplémentaires (une regex par ligne, ou LIBELLE=regex)")
	fl.IntVar(&o.Workers, "workers", runtime.NumCPU(), "nombre de fichiers traités en parallèle")
	fl.Int64Var(&o.MaxMB, "max-size", 200, "taille max d'un fichier en Mo (au-delà : ignoré)")
	fl.Usage = func() {
		fmt.Fprintf(os.Stderr, "DRFinder %s — recherche de marquages (Très Secret, Secret, Diffusion Restreinte, C1 à C3) dans les PDF/DOCX, archives comprises\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage : drfinder [options] <fichier ou dossier>...\n\nOptions :\n")
		fl.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nCode retour : 0 = rien trouvé, 1 = marquage trouvé, 2 = erreur\n")
	}
	// Autorise les options avant ou après le chemin.
	var flagArgs, paths []string
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagArgs = append(flagArgs, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") {
				if f := fl.Lookup(name); f != nil {
					if _, isBool := f.Value.(interface{ IsBoolFlag() bool }); !isBool && i+1 < len(args) {
						i++
						flagArgs = append(flagArgs, args[i])
					}
				}
			}
		} else {
			paths = append(paths, a)
		}
	}
	fl.Parse(flagArgs)

	interactive := false
	if len(paths) == 0 {
		// Lancé par double-clic : on demande le chemin.
		interactive = true
		fmt.Print("Chemin du fichier ou dossier à analyser : ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		line = strings.Trim(strings.TrimSpace(line), `"'`)
		if line == "" {
			fl.Usage()
			pause()
			os.Exit(2)
		}
		paths = []string{line}
	}
	code := run(o, paths, jsonOut, quiet, csvPath, pdfPath)
	if interactive {
		pause()
	}
	os.Exit(code)
}

func pause() {
	fmt.Print("\nAppuyez sur Entrée pour quitter...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

func run(o scan.Options, paths []string, jsonOut, quiet bool, csvPath, pdfPath string) int {
	start := time.Now()
	total := 0
	var all []scan.Finding
	var errs []scan.FileError
	nFiles, nMarked := 0, 0
	err := scan.Run(context.Background(), o, paths, scan.Hooks{
		Total: func(n int) { total = n },
		OCRStatus: func(ok bool, msg string) {
			if !ok {
				fmt.Fprintln(os.Stderr, "Avertissement :", msg)
			}
		},
		Result: func(r scan.Result) {
			nFiles++
			switch {
			case r.Err != nil:
				d := scan.Detail(r.Err)
				errs = append(errs, scan.FileError{File: r.Path, Error: r.Err.Error(), Detail: d})
				if !jsonOut {
					if d != "" {
						fmt.Fprintf(os.Stderr, "[ERREUR] %s : %v (%s)\n", r.Path, r.Err, d)
					} else {
						fmt.Fprintf(os.Stderr, "[ERREUR] %s : %v\n", r.Path, r.Err)
					}
				}
			case len(r.Findings) > 0:
				nMarked++
				all = append(all, r.Findings...)
				if !jsonOut {
					for _, f := range r.Findings {
						old := ""
						if f.Legacy {
							old = ", ancienne mention"
						}
						fmt.Printf("[%s] %s  —  %s%s  —  %s (%s)  « %s »\n", f.Level, f.File, f.Label, old, f.Where, f.Source, f.Excerpt)
					}
				}
			default:
				if !jsonOut && !quiet {
					fmt.Printf("[aucun] %s\n", r.Path)
				}
			}
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		return 2
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].File < all[j].File })

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		rep := scan.Report{Findings: all, Errors: errs}
		if rep.Findings == nil {
			rep.Findings = []scan.Finding{}
		}
		if rep.Errors == nil {
			rep.Errors = []scan.FileError{}
		}
		enc.Encode(rep)
	} else {
		fmt.Printf("\n%d fichier(s) analysé(s), %d marqué(s), %d erreur(s) — %s\n",
			nFiles, nMarked, len(errs), time.Since(start).Round(time.Millisecond))
	}
	if csvPath != "" {
		if err := scan.WriteCSV(csvPath, all); err != nil {
			fmt.Fprintln(os.Stderr, "Erreur CSV :", err)
			return 2
		}
	}
	if pdfPath != "" {
		if err := scan.WritePDF(pdfPath, pdfInfo(o, paths, start, total, nFiles), scan.Report{Findings: all, Errors: errs}); err != nil {
			fmt.Fprintln(os.Stderr, "Erreur PDF :", err)
			return 2
		}
		if !jsonOut {
			fmt.Println("Rapport PDF :", pdfPath, "— il cite des extraits des documents : protégez-le au même niveau.")
		}
	}
	if nMarked > 0 {
		return 1
	}
	if len(errs) > 0 && nFiles == len(errs) {
		return 2
	}
	return 0
}

// pdfInfo : identification de l'analyse pour le rapport PDF.
func pdfInfo(o scan.Options, paths []string, start time.Time, total, done int) scan.PDFInfo {
	host, _ := os.Hostname()
	name := os.Getenv("USERNAME")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	targets := make([]string, len(paths))
	for i, p := range paths {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		targets[i] = p
	}
	var opts []string
	switch {
	case o.NoOCR:
		opts = append(opts, "images non analysées (OCR désactivé)")
	case o.OCRAlways:
		opts = append(opts, "OCR des images systématique")
	default:
		opts = append(opts, "OCR des images")
	}
	if o.NoArchive {
		opts = append(opts, "archives non ouvertes")
	} else {
		opts = append(opts, "archives ouvertes")
	}
	if !o.NoIndus {
		opts = append(opts, "niveaux C1 à C3")
	}
	if o.WithDR {
		opts = append(opts, "sigle DR seul")
	}
	if o.Patterns != "" {
		opts = append(opts, "motifs supplémentaires : "+o.Patterns)
	}
	return scan.PDFInfo{
		Host: host, User: name, OS: runtime.GOOS + "/" + runtime.GOARCH, Version: version + " (ligne de commande)",
		Target: strings.Join(targets, " ; "), Start: start, End: time.Now(), Options: opts, Total: total, Done: done,
	}
}
