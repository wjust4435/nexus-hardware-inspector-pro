# PowerShell Script: Sign Compiled Executables for NEXUS Hardware Inspector Pro
# Uses PowerShell's Set-AuthenticodeSignature with local Certificate Store or PFX file.

param (
    [string]$KeyDir = "C:\src",
    [string]$CertName = "NexusHardwareInspector_CodeSigning"
)

$ErrorActionPreference = 'Stop'

Write-Host "=========================================================" -ForegroundColor Cyan
Write-Host " NEXUS Hardware Inspector Pro - Executable Code Signing" -ForegroundColor Cyan
Write-Host "=========================================================" -ForegroundColor Cyan

$executables = @(
    "NEXUS_Hardware_Inspector_Pro.exe",
    "NEXUS_Hardware_Inspector_Pro_ARM64.exe"
)

# Find Code Signing Certificate in Cert:\CurrentUser\My
$cert = Get-ChildItem -Path "Cert:\CurrentUser\My" -CodeSigningCert |
        Where-Object { $_.Subject -match "NEXUS Hardware Inspector Pro" } |
        Select-Object -First 1

if (-not $cert) {
    # Check PFX file in C:\src or custom directory
    $pfxPath = Join-Path $KeyDir "$CertName.pfx"
    if (Test-Path $pfxPath) {
        $password = Read-Host -Prompt "Enter password for $pfxPath" -AsSecureString
        $cert = Get-PfxCertificate -FilePath $pfxPath
    }
}

if (-not $cert) {
    # Fallback to any valid Code Signing Cert
    $cert = Get-ChildItem -Path "Cert:\CurrentUser\My" -CodeSigningCert | Select-Object -First 1
}

if (-not $cert) {
    Write-Host "[!] No Code Signing Certificate found!" -ForegroundColor Red
    Write-Host "    Please run .\create_signing_key.ps1 to generate a certificate in $KeyDir." -ForegroundColor Yellow
    exit 1
}

Write-Host "[+] Using Certificate: $($cert.Subject) (Thumbprint: $($cert.Thumbprint))" -ForegroundColor Green

foreach ($exe in $executables) {
    $exePath = Join-Path $PSScriptRoot $exe
    if (Test-Path $exePath) {
        Write-Host "`nSigning ${exe} ..." -ForegroundColor Cyan
        $result = Set-AuthenticodeSignature -FilePath $exePath -Certificate $cert -HashAlgorithm SHA256
        if ($result.Status -eq "Valid") {
            Write-Host "[+] Successfully signed ${exe}!" -ForegroundColor Green
        } else {
            Write-Host "[!] Signing status for ${exe}: $($result.Status) - $($result.StatusMessage)" -ForegroundColor Yellow
        }
    } else {
        Write-Host "[!] Executable not found: ${exe}. Build it first using .\build.ps1" -ForegroundColor Yellow
    }
}

Write-Host "`n=========================================================" -ForegroundColor Cyan
Write-Host " Signing process completed!" -ForegroundColor Green
Write-Host "=========================================================" -ForegroundColor Cyan
