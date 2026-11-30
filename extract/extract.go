// Package extract récupère texte et images des documents PDF et DOCX.
package extract

// Chunk est un morceau de texte localisé (page, en-tête...).
type Chunk struct {
	Where string // ex. "page 3", "en-tête", "corps"
	Text  string
}

// Image est une image embarquée, prête à être passée à l'OCR.
type Image struct {
	Where string
	Ext   string // png, jpg, tif...
	Data  []byte
}

// MinImageSide : les images plus petites (icônes, puces) sont ignorées.
const MinImageSide = 50

// MaxImages par document, pour borner le coût de l'OCR.
const MaxImages = 200
