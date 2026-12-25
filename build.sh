#!/usr/bin/env bash
set -euo pipefail

echo "Building NEXUS_Hardware_Inspector_Pro.exe (amd64)..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o NEXUS_Hardware_Inspector_Pro.exe .

echo "Building NEXUS_Hardware_Inspector_Pro_ARM64.exe (arm64)..."
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -ldflags="-s -w -H=windowsgui" -o NEXUS_Hardware_Inspector_Pro_ARM64.exe .

echo "Build complete!"
