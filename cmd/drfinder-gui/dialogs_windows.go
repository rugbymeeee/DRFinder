//go:build windows

package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Boîtes de dialogue natives Windows (IFileOpenDialog / IFileSaveDialog),
// appelées directement par COM : pas de dépendance supplémentaire.

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	procCoCreate      = ole32.NewProc("CoCreateInstance")
	procCoInit        = ole32.NewProc("CoInitializeEx")
	procCoUninit      = ole32.NewProc("CoUninitialize")
	procCoTaskMemFree = ole32.NewProc("CoTaskMemFree")

	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	clsidFileSaveDialog = windows.GUID{Data1: 0xC0B4E2F3, Data2: 0xBA21, Data3: 0x4773, Data4: [8]byte{0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}}
	iidIFileSaveDialog  = windows.GUID{Data1: 0x84BCCD23, Data2: 0x5FDE, Data3: 0x4CDB, Data4: [8]byte{0xAE, 0xA4, 0xAF, 0x64, 0xB8, 0x3D, 0x78, 0xAB}}
)

const (
	fosOverwritePrompt = 0x2
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800
	fosFileMustExist   = 0x1000
	sigdnFileSysPath   = 0x80058000
	hrCancelled        = 0x800704C7
	clsctxInprocServer = 0x1
	coinitApartment    = 0x2
)

// Indices dans la vtable d'IFileDialog (IUnknown 0-2, IModalWindow::Show 3).
const (
	vtRelease             = 2
	vtShow                = 3
	vtSetFileTypes        = 4
	vtSetOptions          = 9
	vtGetOptions          = 10
	vtSetFileName         = 15
	vtSetTitle            = 17
	vtGetResult           = 20
	vtSetDefaultExtension = 22
	vtItemGetDisplayName  = 5 // IShellItem
)

type comObject struct{ vtbl *[32]uintptr }

func (o *comObject) call(idx int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[idx], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

type filterSpec struct{ name, spec *uint16 }

// Filter décrit un type de fichier proposé (« Documents », « *.pdf;*.docx »).
type Filter struct{ Name, Spec string }

// DialogOptions règle une boîte de dialogue.
type DialogOptions struct {
	Title      string
	Folder     bool // choisir un dossier
	Save       bool // boîte « Enregistrer sous »
	FileName   string
	DefaultExt string
	Filters    []Filter
}

// ShowDialog affiche la boîte de dialogue et renvoie le chemin choisi ("" si annulé).
// Elle s'exécute sur son propre thread COM : l'interface reste réactive.
func ShowDialog(owner uintptr, o DialogOptions) (string, error) {
	type res struct {
		path string
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		p, err := showDialog(owner, o)
		ch <- res{p, err}
	}()
	r := <-ch
	return r.path, r.err
}

func showDialog(owner uintptr, o DialogOptions) (string, error) {
	if hr, _, _ := procCoInit.Call(0, coinitApartment); int32(hr) >= 0 {
		defer procCoUninit.Call()
	}
	clsid, iid := &clsidFileOpenDialog, &iidIFileOpenDialog
	if o.Save {
		clsid, iid = &clsidFileSaveDialog, &iidIFileSaveDialog
	}
	var dlg *comObject
	if hr, _, _ := procCoCreate.Call(uintptr(unsafe.Pointer(clsid)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&dlg))); hr != 0 || dlg == nil {
		return "", errors.New("impossible d'ouvrir la boîte de dialogue Windows")
	}
	defer dlg.call(vtRelease)

	var opts uint32
	dlg.call(vtGetOptions, uintptr(unsafe.Pointer(&opts)))
	opts |= fosForceFileSystem | fosPathMustExist
	if o.Folder {
		opts |= fosPickFolders
	} else if o.Save {
		opts |= fosOverwritePrompt
	} else {
		opts |= fosFileMustExist
	}
	dlg.call(vtSetOptions, uintptr(opts))

	var keep []*uint16 // garde les chaînes UTF-16 en vie pendant l'appel
	str := func(s string) uintptr {
		p, _ := windows.UTF16PtrFromString(s)
		keep = append(keep, p)
		return uintptr(unsafe.Pointer(p))
	}
	if o.Title != "" {
		dlg.call(vtSetTitle, str(o.Title))
	}
	var specs []filterSpec
	if len(o.Filters) > 0 && !o.Folder {
		for _, f := range o.Filters {
			n, _ := windows.UTF16PtrFromString(f.Name)
			s, _ := windows.UTF16PtrFromString(f.Spec)
			specs = append(specs, filterSpec{n, s})
		}
		dlg.call(vtSetFileTypes, uintptr(len(specs)), uintptr(unsafe.Pointer(&specs[0])))
	}
	if o.Save {
		if o.FileName != "" {
			dlg.call(vtSetFileName, str(o.FileName))
		}
		if o.DefaultExt != "" {
			dlg.call(vtSetDefaultExtension, str(o.DefaultExt))
		}
	}

	hr := dlg.call(vtShow, owner)
	runtime.KeepAlive(keep)
	runtime.KeepAlive(specs)
	if uint32(hr) == hrCancelled {
		return "", nil
	}
	if hr != 0 {
		return "", errors.New("la boîte de dialogue a échoué")
	}
	var item *comObject
	if hr := dlg.call(vtGetResult, uintptr(unsafe.Pointer(&item))); hr != 0 || item == nil {
		return "", errors.New("aucun élément sélectionné")
	}
	defer item.call(vtRelease)
	var p *uint16
	if hr := item.call(vtItemGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&p))); hr != 0 || p == nil {
		return "", errors.New("chemin illisible")
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return windows.UTF16PtrToString(p), nil
}
