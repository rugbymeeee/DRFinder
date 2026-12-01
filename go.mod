module drfinder

go 1.27.4

require (
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	github.com/ledongthuc/pdf v0.0.0-20261125152515-e8918f005efa
	github.com/pdfcpu/pdfcpu v0.16.4
	golang.org/x/image v0.47.0
	golang.org/x/sys v0.49.0
	golang.org/x/text v0.44.0
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/hhrutter/tiff v1.0.7 // indirect
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	github.com/mattn/go-runewidth v0.0.31 // indirect
	github.com/xdg-go/stringprep v1.0.4 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/crypto v0.58.0 // indirect
)

replace github.com/jchv/go-webview2 => ./third_party/go-webview2
