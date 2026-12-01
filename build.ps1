# Compile DRFinder sous Windows. Produit dans dist\ :
#   dist\Windows\DRFinder.exe   interface graphique (WebView2)
#   dist\Windows\drfinder.exe   ligne de commande
# Options :
#   .\build.ps1 -Mac     ajoute dist\Mac\ (interface et ligne de commande, Apple Silicon et Intel)
#   .\build.ps1 -Linux   ajoute dist\Linux\ (ligne de commande et interface)
#   .\build.ps1 -All     les trois systèmes
# Prérequis : Go (https://go.dev/dl/), version indiquée dans go.mod ou plus récente.
param([switch]$Mac, [switch]$Linux, [switch]$All)

$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if ($All) { $Mac = $true; $Linux = $true }

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Error "Go est introuvable. Installez-le depuis https://go.dev/dl/ puis rouvrez le terminal."
}

function Invoke-GoBuild([string]$goos, [string]$goarch, [string]$out, [string]$pkg, [string]$ldflags) {
    $saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
    try {
        $env:GOOS = $goos; $env:GOARCH = $goarch; $env:CGO_ENABLED = '0'
        Write-Host "-> $out"
        # -p 2 : compilation sur 2 tâches pour ne pas saturer le poste.
        go build -p 2 -trimpath -ldflags $ldflags -o $out $pkg
        if ($LASTEXITCODE -ne 0) { throw "échec de la compilation de $out" }
    } finally {
        # Le script ne laisse pas GOOS/GOARCH modifiés dans votre terminal.
        $env:GOOS = $saved.GOOS; $env:GOARCH = $saved.GOARCH; $env:CGO_ENABLED = $saved.CGO_ENABLED
    }
}

if (Test-Path dist) { Remove-Item -Recurse -Force dist }
New-Item -ItemType Directory -Force dist\Windows | Out-Null
Invoke-GoBuild windows amd64 'dist\Windows\drfinder.exe' '.' '-s -w'
Invoke-GoBuild windows amd64 'dist\Windows\DRFinder.exe' './cmd/drfinder-gui' '-s -w -H windowsgui'
if ($Mac) {
    New-Item -ItemType Directory -Force dist\Mac\bin | Out-Null
    Invoke-GoBuild darwin arm64 'dist\Mac\bin\drfinder-arm64' '.' '-s -w'
    Invoke-GoBuild darwin amd64 'dist\Mac\bin\drfinder-intel' '.' '-s -w'
    Invoke-GoBuild darwin arm64 'dist\Mac\bin\drfinder-gui-arm64' './cmd/drfinder-gui' '-s -w'
    Invoke-GoBuild darwin amd64 'dist\Mac\bin\drfinder-gui-intel' './cmd/drfinder-gui' '-s -w'
    Copy-Item packaging\mac\DRFinder.command, packaging\mac\drfinder dist\Mac\ -Force
}
if ($Linux) {
    New-Item -ItemType Directory -Force dist\Linux | Out-Null
    Invoke-GoBuild linux amd64 'dist\Linux\drfinder' '.' '-s -w'
    Invoke-GoBuild linux amd64 'dist\Linux\drfinder-gui' './cmd/drfinder-gui' '-s -w'
}
Copy-Item packaging\LISEZMOI.txt dist\ -Force

Write-Host "`nPrêt : copiez le contenu de dist\ sur la clé USB. Aucune installation n'est nécessaire sur les postes."

Get-ChildItem dist -Recurse -File | Format-Table @{ n = 'Fichier'; e = { $_.FullName.Substring((Resolve-Path dist).Path.Length + 1) } }, @{ n = 'Taille'; e = { '{0:N1} Mo' -f ($_.Length / 1MB) } } -AutoSize
