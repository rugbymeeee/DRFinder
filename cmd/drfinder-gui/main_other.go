//go:build !windows

// L'interface graphique n'existe que sous Windows (WebView2).
// Sous Linux, utilisez la version ligne de commande : drfinder.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "DRFinder GUI est réservé à Windows. Sous Linux, utilisez : drfinder <chemin>")
	os.Exit(2)
}
