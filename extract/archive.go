package extract

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"path"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
	"github.com/ulikunitz/xz"
)

// Formats d'archive reconnus (d'après le nom du fichier).
const (
	ArchiveZip  = "zip"
	Archive7z   = "7z"
	ArchiveRar  = "rar"
	ArchiveTar  = "tar"
	ArchiveTgz  = "tar.gz"
	ArchiveTbz2 = "tar.bz2"
	ArchiveTxz  = "tar.xz"
)

// ArchiveKind renvoie le format d'archive d'après le nom, ou "" si ce n'est
// pas une archive. Les documents Office (.docx...) sont des zip, mais pas des archives.
func ArchiveKind(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".zip"):
		return ArchiveZip
	case strings.HasSuffix(n, ".7z"):
		return Archive7z
	case strings.HasSuffix(n, ".rar"):
		return ArchiveRar
	case strings.HasSuffix(n, ".tar"):
		return ArchiveTar
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return ArchiveTgz
	case strings.HasSuffix(n, ".tar.bz2"), strings.HasSuffix(n, ".tbz2"), strings.HasSuffix(n, ".tbz"):
		return ArchiveTbz2
	case strings.HasSuffix(n, ".tar.xz"), strings.HasSuffix(n, ".txz"):
		return ArchiveTxz
	}
	return ""
}

// ArchiveEntry est un fichier contenu dans une archive.
type ArchiveEntry struct {
	Name      string // chemin dans l'archive, séparateur « / »
	Size      int64  // taille décompressée annoncée (-1 : inconnue)
	Encrypted bool   // protégé par mot de passe
	// Open lit le contenu. Pour les formats séquentiels (rar, tar), il n'est
	// valable que pendant l'appel de la fonction de parcours.
	Open func() (io.ReadCloser, error)
}

// ErrStopWalk arrête le parcours d'une archive sans erreur.
var ErrStopWalk = errors.New("parcours interrompu")

// ErrArchivePassword : archive entièrement chiffrée (liste des fichiers comprise).
var ErrArchivePassword = errors.New("archive protégée par mot de passe")

// WalkArchive parcourt les fichiers d'une archive et appelle fn pour chacun
// (les dossiers sont ignorés). diskPath, s'il est connu, permet de lire les
// archives RAR en plusieurs volumes (.part1.rar, .part2.rar...).
func WalkArchive(kind string, src Source, diskPath string, fn func(ArchiveEntry) error) (err error) {
	defer func() {
		if errors.Is(err, ErrStopWalk) {
			err = nil
		}
	}()
	switch kind {
	case ArchiveZip:
		return walkZip(src, fn)
	case Archive7z:
		return walk7z(src, fn)
	case ArchiveRar:
		return walkRar(src, diskPath, fn)
	case ArchiveTar, ArchiveTgz, ArchiveTbz2, ArchiveTxz:
		return walkTar(kind, src, fn)
	}
	return errors.New("format d'archive non pris en charge")
}

func walkZip(src Source, fn func(ArchiveEntry) error) error {
	zr, err := zip.NewReader(src, src.Size())
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		size := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > 1<<62 {
			size = -1
		}
		if err := fn(ArchiveEntry{Name: f.Name, Size: size, Encrypted: f.Flags&0x1 != 0, Open: f.Open}); err != nil {
			return err
		}
	}
	return nil
}

func walk7z(src Source, fn func(ArchiveEntry) error) error {
	r, err := sevenzip.NewReader(src, src.Size())
	if err != nil {
		if isPasswordErr(err) || sevenzipHeaderEncrypted(src) {
			return ErrArchivePassword
		}
		return err
	}
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		size := int64(f.UncompressedSize)
		if f.UncompressedSize > 1<<62 {
			size = -1
		}
		if err := fn(ArchiveEntry{Name: f.Name, Size: size, Open: f.Open}); err != nil {
			return err
		}
	}
	return nil
}

func walkRar(src Source, diskPath string, fn func(ArchiveEntry) error) error {
	var r *rardecode.Reader
	if diskPath != "" {
		rc, err := rardecode.OpenReader(diskPath) // suit les volumes suivants sur le disque
		if err != nil {
			return rarErr(err)
		}
		defer rc.Close()
		r = &rc.Reader
	} else {
		if err := rewind(src); err != nil {
			return err
		}
		nr, err := rardecode.NewReader(src)
		if err != nil {
			return rarErr(err)
		}
		r = nr
	}
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return rarErr(err)
		}
		if h.IsDir {
			continue
		}
		size := h.UnPackedSize
		if h.UnKnownSize {
			size = -1
		}
		e := ArchiveEntry{Name: h.Name, Size: size, Encrypted: h.Encrypted,
			Open: func() (io.ReadCloser, error) { return io.NopCloser(r), nil }}
		if err := fn(e); err != nil {
			return err
		}
	}
}

func rarErr(err error) error {
	if errors.Is(err, rardecode.ErrArchiveEncrypted) {
		return ErrArchivePassword
	}
	return err
}

func walkTar(kind string, src Source, fn func(ArchiveEntry) error) error {
	if err := rewind(src); err != nil {
		return err
	}
	var in io.Reader = src
	switch kind {
	case ArchiveTgz:
		gz, err := gzip.NewReader(src)
		if err != nil {
			return err
		}
		defer gz.Close()
		in = gz
	case ArchiveTbz2:
		in = bzip2.NewReader(src)
	case ArchiveTxz:
		xr, err := xz.NewReader(src)
		if err != nil {
			return err
		}
		in = xr
	}
	tr := tar.NewReader(in)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA { // ni dossier ni lien
			continue
		}
		e := ArchiveEntry{Name: h.Name, Size: h.Size,
			Open: func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }}
		if err := fn(e); err != nil {
			return err
		}
	}
}

// sevenzipHeaderEncrypted : la liste des fichiers d'un 7z est-elle chiffrée ?
// La bibliothèque renvoie alors une erreur générique ; on lit l'en-tête :
// un en-tête codé (0x17) qui utilise le codeur AES (06 F1 07 01).
func sevenzipHeaderEncrypted(src Source) bool {
	var sig [32]byte
	if _, err := src.ReadAt(sig[:], 0); err != nil || string(sig[:6]) != "7z\xbc\xaf\x27\x1c" {
		return false
	}
	off := int64(binary.LittleEndian.Uint64(sig[12:20]))
	size := int64(binary.LittleEndian.Uint64(sig[20:28]))
	if off < 0 || size <= 0 || size > 1<<16 || 32+off+size > src.Size() {
		return false
	}
	hdr := make([]byte, size)
	if _, err := src.ReadAt(hdr, 32+off); err != nil {
		return false
	}
	return hdr[0] == 0x17 && bytes.Contains(hdr, []byte{0x06, 0xF1, 0x07, 0x01})
}

func isPasswordErr(err error) bool {
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "password") || strings.Contains(low, "encrypt")
}

// CleanEntryName rend un nom d'entrée affichable : séparateurs « / », sans
// caractères de contrôle ni « ./ » de tête (le nom n'est jamais utilisé pour
// écrire sur le disque).
func CleanEntryName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		if r == '\\' {
			return '/'
		}
		return r
	}, name)
	name = strings.TrimLeft(path.Clean("/"+name), "/")
	if name == "" || name == "." {
		return "(sans nom)"
	}
	return name
}
