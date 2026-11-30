package extract

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"sort"
	"strings"
)

// DOCX lit un fichier .docx (zip). Le texte des filigranes WordArt/VML est inclus.
func DOCX(file string, wantImages bool) (chunks []Chunk, imgs []Image, err error) {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return nil, nil, err
	}
	defer zr.Close()

	files := append([]*zip.File(nil), zr.File...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	for _, f := range files {
		name := f.Name
		var where string
		switch {
		case name == "word/document.xml":
			where = "corps"
		case strings.HasPrefix(name, "word/header") && strings.HasSuffix(name, ".xml"):
			where = "en-tête"
		case strings.HasPrefix(name, "word/footer") && strings.HasSuffix(name, ".xml"):
			where = "pied de page"
		case name == "word/footnotes.xml" || name == "word/endnotes.xml":
			where = "notes"
		case name == "docProps/core.xml" || name == "docProps/custom.xml":
			where = "propriétés"
		case wantImages && strings.HasPrefix(name, "word/media/"):
			if len(imgs) >= MaxImages || f.UncompressedSize64 > 50<<20 {
				continue
			}
			ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
			if ext == "jpeg" {
				ext = "jpg"
			}
			switch ext {
			case "png", "jpg", "gif", "bmp", "tif", "tiff":
			default:
				continue // emf/wmf/svg non supportés par l'OCR
			}
			data, err := readZip(f)
			if err != nil {
				continue
			}
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil &&
				(cfg.Width < MinImageSide || cfg.Height < MinImageSide) {
				continue
			}
			imgs = append(imgs, Image{Where: "image " + path.Base(name), Ext: ext, Data: data})
			continue
		default:
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		txt := xmlText(rc)
		rc.Close()
		if txt != "" {
			chunks = append(chunks, Chunk{Where: where, Text: txt})
		}
	}
	return chunks, imgs, nil
}

func readZip(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 50<<20))
}

// xmlText concatène le texte d'un flux XML Word. Les runs (<w:t>) sont
// collés sans séparateur, les paragraphes séparés par un saut de ligne.
// L'attribut string de <v:textpath> (filigrane) est ajouté.
func xmlText(r io.Reader) string {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	var b strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t", "instrText", "delText":
				inText = true
			case "tab", "br", "cr":
				b.WriteByte(' ')
			case "textpath":
				for _, a := range t.Attr {
					if a.Name.Local == "string" {
						b.WriteString("\n" + a.Value + "\n")
					}
				}
			}
			if strings.HasPrefix(t.Name.Space, "http://purl.org/dc") || strings.Contains(t.Name.Space, "custom-properties") || strings.Contains(t.Name.Space, "core-properties") || strings.Contains(t.Name.Space, "docPropsVTypes") {
				inText = true
			}
		case xml.EndElement:
			// Propriétés (sujet, mots-clés...) : une ligne par champ, sinon
			// « SUJETMOTS-CLES » seraient collés.
			if inText && !strings.Contains(t.Name.Space, "wordprocessingml") {
				b.WriteByte('\n')
			}
			switch t.Name.Local {
			case "p", "tr":
				b.WriteByte('\n')
			case "tc":
				b.WriteByte(' ')
			}
			inText = false
		case xml.CharData:
			if inText {
				b.Write(t)
				b.WriteByte(0) // marqueur, retiré ci-dessous
			}
		}
	}
	// Runs adjacents : on colle (Word coupe souvent les mots en plusieurs runs).
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "\x00", ""))
}
