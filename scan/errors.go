package scan

import (
	"drfinder/extract"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
)

// ReadError est une erreur de lecture présentée à l'utilisateur : un message
// clair en français, et le détail technique d'origine à part.
type ReadError struct {
	Msg    string
	Detail string
}

func (e *ReadError) Error() string { return e.Msg }

// Detail renvoie le détail technique d'une erreur, s'il y en a un.
func Detail(err error) string {
	var re *ReadError
	if errors.As(err, &re) {
		return re.Detail
	}
	return ""
}

// friendly traduit les erreurs des bibliothèques en messages compréhensibles.
func friendly(err error, path string, size int64) error {
	if err == nil {
		return nil
	}
	var re *ReadError
	if errors.As(err, &re) {
		return err
	}
	if errors.Is(err, extract.ErrArchivePassword) {
		return &ReadError{Msg: "Archive protégée par mot de passe : contenu illisible"}
	}
	d := err.Error()
	low := strings.ToLower(d)
	isPDF := strings.EqualFold(filepath.Ext(path), ".pdf")
	isArchive := IsArchive(path) && !IsDocument(path)
	msg := "Lecture impossible"
	switch {
	case size == 0:
		msg = "Fichier vide"
	case errors.Is(err, fs.ErrPermission) || strings.Contains(low, "access is denied") || strings.Contains(low, "accès refusé"):
		msg = "Accès refusé : droits insuffisants sur ce fichier"
	case errors.Is(err, fs.ErrNotExist):
		msg = "Fichier introuvable (déplacé ou supprimé pendant l'analyse)"
	case strings.Contains(low, "being used by another process"):
		msg = "Fichier verrouillé par une autre application"
	case isArchive && (strings.Contains(low, "encrypt") || strings.Contains(low, "password") || strings.Contains(low, "mot de passe")):
		msg = "Archive protégée par mot de passe : contenu illisible"
	case isArchive && strings.Contains(low, "multi-volume"):
		msg = "Archive en plusieurs volumes incomplète : un volume manque à côté de ce fichier"
	case isArchive:
		msg = "Archive endommagée, ou format de compression non pris en charge"
	case strings.Contains(low, "encrypt") || strings.Contains(low, "password"):
		msg = "Document protégé par mot de passe : contenu illisible"
	case isPDF && strings.Contains(low, "invalid header"):
		msg = "Ce fichier n'est pas un PDF valide"
	case isPDF:
		msg = "PDF endommagé : structure illisible, même après tentative de réparation"
	case strings.Contains(low, "zip"):
		msg = "Document Word endommagé, ou ancien format .doc renommé en .docx"
	}
	return &ReadError{Msg: msg, Detail: d}
}
