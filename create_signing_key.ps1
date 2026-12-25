# PowerShell Script: Create a Self-Signed Code Signing Certificate for NEXUS Hardware Inspector Pro
# Run this script in PowerShell to generate and install a local Code Signing Certificate in C:\src

param (
    [string]$TargetDir = "C:\src",
    [string]$CertName = "NexusHardwareInspector_CodeSigning"
)

$ErrorActionPreference = 'Stop'

Write-Host "=========================================================" -ForegroundColor Cyan
Write-Host " NEXUS Hardware Inspector Pro - Code Signing Key Setup" -ForegroundColor Cyan
Write-Host "=========================================================" -ForegroundColor Cyan

if (-not (Test-Path $TargetDir)) {
    New-Item -ItemType Directory -Path $TargetDir -Force | Out-Null
}

$pfxFile = Join-Path $TargetDir "$CertName.pfx"
$cerFile = Join-Path $TargetDir "$CertName.cer"

$certSubject = "CN=NEXUS Hardware Inspector Pro Release, O=NEXUS OpenSource, C=US"

# Prompt user interactively for password
Write-Host "`n[*] Setting up password for PFX certificate..." -ForegroundColor Yellow
$password = Read-Host -Prompt "Enter a password to protect $pfxFile" -AsSecureString

if (-not $password) {
    Write-Host "[!] No password entered. Generating a secure random password..." -ForegroundColor Yellow
    $plainPassword = [System.Guid]::NewGuid().ToString("N")
    $password = ConvertTo-SecureString $plainPassword -AsPlainText -Force
    Write-Host "[+] Generated PFX Password: $plainPassword" -ForegroundColor Green
    Write-Host "    Save this password securely! You will need it to import the PFX elsewhere." -ForegroundColor Yellow
}

Write-Host "`n[1/2] Creating Self-Signed Code Signing Certificate..." -ForegroundColor Cyan
$cert = New-SelfSignedCertificate `
    -Subject $certSubject `
    -Type CodeSigningCert `
    -KeySpec Signature `
    -KeyLength 3072 `
    -KeyAlgorithm RSA `
    -HashAlgorithm SHA256 `
    -CertStoreLocation "Cert:\CurrentUser\My" `
    -NotAfter (Get-Date).AddYears(5)

Write-Host "[+] Certificate Created! Thumbprint: $($cert.Thumbprint)" -ForegroundColor Green

Write-Host "`n[2/2] Exporting PFX and CER files to ${TargetDir}..." -ForegroundColor Cyan
Export-PfxCertificate -Cert $cert -FilePath $pfxFile -Password $password | Out-Null
Export-Certificate -Cert $cert -FilePath $cerFile | Out-Null

# Optional: Add to TrustedPublisher without blocking dialog if possible
try {
    $pubStore = Get-Item "Cert:\CurrentUser\TrustedPublisher" -ErrorAction SilentlyContinue
    if ($pubStore) {
        $pubStore.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
        $pubStore.Add($cert)
        $pubStore.Close()
    }
} catch {
    # Ignore store open errors
}

Write-Host "`n=========================================================" -ForegroundColor Cyan
Write-Host " SUCCESS! Code Signing Key files created in ${TargetDir}:" -ForegroundColor Green
Write-Host "   - PFX Certificate: $pfxFile"
Write-Host "   - CER Certificate: $cerFile"
Write-Host " Note: PFX files are excluded in .gitignore and should never be committed to Git." -ForegroundColor Yellow
Write-Host " You can now run .\sign_release.ps1 to sign your compiled binaries." -ForegroundColor Cyan
Write-Host "=========================================================" -ForegroundColor Cyan
