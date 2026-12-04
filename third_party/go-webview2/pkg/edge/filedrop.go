//go:build windows

// Ajout DRFinder : lecture des chemins des fichiers déposés dans la page.
// Définitions reprises de github.com/wailsapp/go-webview2 (licence MIT),
// fork de ce même module.

package edge

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type iCoreWebView2ObjectCollectionViewVtbl struct {
	_IUnknownVtbl
	GetCount        ComProc
	GetValueAtIndex ComProc
}

type iCoreWebView2ObjectCollectionView struct {
	vtbl *iCoreWebView2ObjectCollectionViewVtbl
}

type iCoreWebView2FileVtbl struct {
	_IUnknownVtbl
	GetPath ComProc
}

type iCoreWebView2File struct {
	vtbl *iCoreWebView2FileVtbl
}

// Les objets joints aux messages (GetAdditionalObjects) existent depuis le
// runtime WebView2 113. La page ne les envoie que si la fonction JavaScript
// chrome.webview.postMessageWithAdditionalObjects existe, c'est-à-dire avec un
// runtime qui les prend en charge : un message de dépôt implique leur présence.

// droppedPaths renvoie les chemins des fichiers (et dossiers) joints au message.
// La page n'y joint que des objets File : la collection ne contient que des
// ICoreWebView2File.
func droppedPaths(args *iCoreWebView2WebMessageReceivedEventArgs) (paths []string) {
	var coll *iCoreWebView2ObjectCollectionView
	hr, _, _ := args.vtbl.GetAdditionalObjects.Call(uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&coll)))
	if windows.Handle(hr) != windows.S_OK || coll == nil {
		return nil
	}
	defer coll.vtbl.Release.Call(uintptr(unsafe.Pointer(coll)))
	var n uint32
	hr, _, _ = coll.vtbl.GetCount.Call(uintptr(unsafe.Pointer(coll)), uintptr(unsafe.Pointer(&n)))
	if windows.Handle(hr) != windows.S_OK {
		return nil
	}
	for i := uint32(0); i < n && i < 64; i++ {
		var f *iCoreWebView2File
		hr, _, _ = coll.vtbl.GetValueAtIndex.Call(uintptr(unsafe.Pointer(coll)), uintptr(i), uintptr(unsafe.Pointer(&f)))
		if windows.Handle(hr) != windows.S_OK || f == nil {
			continue
		}
		var p *uint16
		hr, _, _ = f.vtbl.GetPath.Call(uintptr(unsafe.Pointer(f)), uintptr(unsafe.Pointer(&p)))
		if windows.Handle(hr) == windows.S_OK && p != nil {
			paths = append(paths, windows.UTF16PtrToString(p))
			windows.CoTaskMemFree(unsafe.Pointer(p))
		}
		f.vtbl.Release.Call(uintptr(unsafe.Pointer(f)))
	}
	return paths
}
