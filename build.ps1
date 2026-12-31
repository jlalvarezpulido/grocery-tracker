# Cross-compile the Linux binary and gather everything to copy to the VM in .\dist
#   .\build.ps1                      # linux/amd64, no data
#   .\build.ps1 -IncludeData         # also ship a snapshot of .\dev.db
#   .\build.ps1 -Arch arm64 -IncludeData -DataPath C:\path\to\grocery.db
param(
    [string]$Arch = "amd64",
    [switch]$IncludeData,
    [string]$DataPath = ".\dev.db"
)
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

go test ./...
if ($LASTEXITCODE -ne 0) { throw "tests failed" }

New-Item -ItemType Directory -Force dist | Out-Null
Remove-Item dist\grocery.db -ErrorAction SilentlyContinue  # never ship stale data by accident

$env:GOOS = "linux"; $env:GOARCH = $Arch; $env:CGO_ENABLED = "0"
try {
    go build -trimpath -ldflags "-s -w" -o dist/grocery-tracker .
    if ($LASTEXITCODE -ne 0) { throw "build failed" }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
}
Copy-Item deploy/* dist/ -Force

if ($IncludeData) {
    if (-not (Test-Path $DataPath)) { throw "no database at $DataPath" }
    # Consistent snapshot (VACUUM INTO), safe while the local app is running.
    $snap = Join-Path dist "snapshot"
    Remove-Item $snap -Recurse -ErrorAction SilentlyContinue
    go run . backup -db $DataPath -dir $snap -keep 1
    if ($LASTEXITCODE -ne 0) { throw "snapshot failed" }
    Move-Item (Get-ChildItem $snap -Filter "grocery-*.db" | Select-Object -First 1).FullName dist\grocery.db
    Remove-Item $snap -Recurse
    $counts = go run . count -db dist\grocery.db
    Remove-Item dist\grocery.db-wal, dist\grocery.db-shm -ErrorAction SilentlyContinue
    Write-Host "Including data: $counts"
}

Write-Host "Built dist/ (linux/$Arch). Deploy with:"
Write-Host "  .\deploy.ps1 -Target user@VM-IP -Lan 192.168.1.0/24$(if ($IncludeData) {' -IncludeData'})"
