# Compile DRFinder sous Windows. Produit dans dist\ :
#   DRFinder.exe   interface graphique (WebView2)
#   drfinder.exe   ligne de commande
# Option : .\build.ps1 -Linux  ajoute dist\drfinder (ligne de commande Linux).
# Prérequis : Go (https://go.dev/dl/), version indiquée dans go.mod ou plus récente.
param([switch]$Linux)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Error "Go est introuvable. Installez-le depuis https://go.dev/dl/ puis rouvrez le terminal."
}

function Invoke-GoBuild([string]$goos, [string]$out, [string]$pkg, [string]$ldflags) {
    $saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
    try {
        $env:GOOS = $goos; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
        Write-Host "-> $out"
        # -p 2 : compilation sur 2 tâches pour ne pas saturer le poste.
        go build -p 2 -trimpath -ldflags $ldflags -o $out $pkg
        if ($LASTEXITCODE -ne 0) { throw "échec de la compilation de $out" }
    } finally {
        # Le script ne laisse pas GOOS/GOARCH modifiés dans votre terminal.
        $env:GOOS = $saved.GOOS; $env:GOARCH = $saved.GOARCH; $env:CGO_ENABLED = $saved.CGO_ENABLED
    }
}

New-Item -ItemType Directory -Force dist | Out-Null
Invoke-GoBuild windows 'dist\drfinder.exe' '.' '-s -w'
Invoke-GoBuild windows 'dist\DRFinder.exe' './cmd/drfinder-gui' '-s -w -H windowsgui'
if ($Linux) { Invoke-GoBuild linux 'dist\drfinder' '.' '-s -w' }
Copy-Item packaging\LISEZMOI.txt dist\ -Force

Write-Host "`nPrêt : copiez le contenu de dist\ sur la clé USB. Aucune installation n'est nécessaire sur les PC."

Get-ChildItem dist | Format-Table Name, @{ n = 'Taille'; e = { '{0:N1} Mo' -f ($_.Length / 1MB) } } -AutoSize
