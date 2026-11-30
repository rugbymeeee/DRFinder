package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strings"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// PDFText extrait le texte page par page.
func PDFText(file string) (chunks []Chunk, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF illisible (texte): %v", r)
		}
	}()
	f, r, err := pdf.Open(file)
	if err != nil {
		// Table de références (xref) abîmée : fréquent après un transfert qui a
		// converti les fins de ligne (Git sous Windows, FTP en mode texte, e-mail).
		// pdfcpu sait la reconstruire : on réécrit le PDF en mémoire, puis on relit.
		r2, rerr := repairPDF(file)
		if rerr != nil {
			return nil, err // l'erreur d'origine est la plus parlante
		}
		r = r2
	} else {
		defer f.Close()
	}
	n := r.NumPage()
	for i := 1; i <= n; i++ {
		txt, perr := pageText(r.Page(i))
		if perr != nil || strings.TrimSpace(txt) == "" {
			continue
		}
		chunks = append(chunks, Chunk{Where: fmt.Sprintf("page %d", i), Text: txt})
	}
	// Métadonnées (titre, sujet, mots-clés)
	if info := r.Trailer().Key("Info"); !info.IsNull() {
		var meta []string
		for _, k := range []string{"Title", "Subject", "Keywords"} {
			if v := info.Key(k).Text(); v != "" {
				meta = append(meta, v)
			}
		}
		if len(meta) > 0 {
			chunks = append(chunks, Chunk{Where: "propriétés", Text: strings.Join(meta, "\n")})
		}
	}
	return chunks, nil
}

func pageText(p pdf.Page) (s string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if p.V.IsNull() {
		return "", nil
	}
	return p.GetPlainText(nil)
}

var pdfConf = func() *model.Configuration {
	api.DisableConfigDir() // ne rien écrire dans le profil utilisateur
	c := model.NewDefaultConfiguration()
	c.ValidationMode = model.ValidationRelaxed
	return c
}()

// PDFImages extrait les images embarquées (tampons, pages scannées).
func PDFImages(file string) (imgs []Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PDF illisible (images): %v", r)
		}
	}()
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	errStop := errors.New("stop")
	err = api.ExtractImages(context.Background(), f, nil, func(img model.Image, _ bool, _ int) error {
		if len(imgs) >= MaxImages {
			return errStop
		}
		if img.IsImgMask || img.Thumb || img.Reader == nil {
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(img.Reader, 80<<20))
		if rerr != nil || len(data) == 0 {
			return nil
		}
		// pdfcpu ne renseigne pas toujours Width/Height : on lit l'en-tête de l'image.
		if cfg, _, cerr := image.DecodeConfig(bytes.NewReader(data)); cerr == nil &&
			(cfg.Width < MinImageSide || cfg.Height < MinImageSide) {
			return nil
		}
		ext := strings.ToLower(img.FileType)
		if ext == "jpeg" {
			ext = "jpg"
		}
		imgs = append(imgs, Image{Where: fmt.Sprintf("page %d (image)", img.PageNr), Ext: ext, Data: data})
		return nil
	}, pdfConf)
	if errors.Is(err, errStop) {
		err = nil
	}
	return imgs, err
}

// repairPDF reconstruit un PDF à la structure abîmée et renvoie un lecteur sur
// la version réparée, en mémoire. Le fichier d'origine n'est jamais modifié.
func repairPDF(file string) (r *pdf.Reader, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("réparation impossible : %v", p)
		}
	}()
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ctx, err := api.ReadContext(context.Background(), f, pdfConf)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := api.WriteContext(context.Background(), ctx, &buf); err != nil {
		return nil, err
	}
	return pdf.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
}
