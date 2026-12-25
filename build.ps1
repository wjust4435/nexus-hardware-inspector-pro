$ErrorActionPreference = 'Stop'
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'

Write-Host "Building NEXUS_Hardware_Inspector_Pro.exe (amd64)..."
$env:GOARCH = 'amd64'
go build -ldflags="-s -w -H=windowsgui" -o NEXUS_Hardware_Inspector_Pro.exe .

Write-Host "Building NEXUS_Hardware_Inspector_Pro_ARM64.exe (arm64)..."
$env:GOARCH = 'arm64'
go build -ldflags="-s -w -H=windowsgui" -o NEXUS_Hardware_Inspector_Pro_ARM64.exe .

Write-Host "Build complete!"
