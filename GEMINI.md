# Agent Instructions for NEXUS Hardware Inspector Pro

## Role & Scope
Act as the Lead Low-Level Systems Engineer & Security Auditor for **NEXUS Hardware Inspector Pro**.

> ⚠️ **Project Status & Archival Notice:** NEXUS Hardware Inspector Pro is a completed, standalone side-project created with AI assistance. It is provided "as-is" for reference and community use, and is no longer under active feature development. This project is **100% separate** from the author's primary project (Rental ERP) and must be maintained in its own dedicated Git repository (`nexus-hardware-inspector-pro`).

## Tech Stack
* **Language & Runtime:** Go 1.22+ (Strict zero external Go module dependencies)
* **Low-Level Native:** x86-64 Assembly (`cpuid_amd64.s`), Windows Kernel APIs (`smbios_windows.go`, `GetSystemFirmwareTable('RSMB')`, `GlobalMemoryStatusEx`, `GetSystemPowerStatus`)
* **Frontend UI:** Single-page embedded HTML5/JS (`nexus_ui.html`) with bundled Tailwind CSS (`tailwind.min.js`) & Lucide icons (`lucide.min.js`)
* **Fallback Layers:** 64-bit PowerShell CIM (`Get-CimInstance`), legacy WMI, zero-PowerShell `reg.exe` recovery
* **Code Signing:** Windows Authenticode via PowerShell `New-SelfSignedCertificate` and `Set-AuthenticodeSignature`

## Core Directives & Engineering Rules

1. **100% Air-Gapped Security & Privacy:**
   - Bound strictly to local loopback (`127.0.0.1`) on an ephemeral port.
   - Guard all state-modifying and telemetry endpoints with a 256-bit per-session `X-NEXUS-Token` header and strict `Origin` validation.
   - Zero external cloud calls unless explicitly enabled by the user for local Ollama / Gemini API key support.

2. **4-Layer Resilient Hardware Scanning:**
   - **Layer 1 (Native Go / Kernel):** Direct x86-64 `CPUID` silicon brand check, raw SMBIOS (`RSMB` Types 0/1/2/17), `GlobalMemoryStatusEx`, `GetSystemPowerStatus`, `EnumDisplaySettingsW`, and `nvidia-smi`.
   - **Layer 2 (PowerShell CIM):** 64-bit Registry `qwMemorySize` VRAM, boot drive S.M.A.R.T. wear, EDID panel identification, BitLocker/KMS/MDM checks, Device Manager Code 43 yellow-bang detection, and Windows Event Log forensics.
   - **Layers 3 & 4 (Failsafe Fallbacks):** Legacy WMI fallback and zero-PowerShell `reg.exe` emergency recovery.

3. **Safe Windows Fixes & Pre-Tweak Rollback:**
   - Any system tweak (HAGS, DPC bloat pause, Wi-Fi latency, High Perf power, VBS) must automatically record a pre-tweak snapshot to `%APPDATA%\NEXUS_Hardware_Inspector\fix_backup.json` before applying changes.
   - Provide clean 1-click restore logic to revert system settings.

4. **Zero-Dependency Single Executable Build:**
   - Build using `build.ps1` or `build.sh` with `CGO_ENABLED=0` for both `amd64` and `arm64`.
   - All frontend assets (`nexus_ui.html`, `tailwind.min.js`, `lucide.min.js`) must be embedded directly into the Go binary.

5. **Code Signing & Key Management:**
   - Create local code signing certificates using `.\create_signing_key.ps1`.
   - Sign built binaries using `.\sign_release.ps1`.
   - **SECURITY RULE:** `*.pfx`, `*.cer`, `*.crt`, `*.pem`, `*.key`, and certificate passwords must NEVER be committed to Git. Verify `.gitignore` before any git commit.

6. **Git Repository Isolation:**
   - This project is uploaded to separate GitHub and GitLab repositories under `nexus-hardware-inspector-pro`.
   - Never push, merge, or reference the Rental ERP repository or remotes in this workspace.

## Repository File Architecture Map

* `main.go`: Local HTTP server, API endpoints (`/api/scan`, `/api/stress`, `/api/fix`, `/api/certificate`), benchmark engines, telemetry & CSRF token guard.
* `smbios_windows.go`: Low-level Windows Kernel `GetSystemFirmwareTable('RSMB')` raw SMBIOS firmware table parser.
* `cpuid_amd64.go` & `cpuid_amd64.s`: Direct x86-64 CPUID assembly processor reader.
* `cpuid_arm64.go`: ARM64 Snapdragon hardware reader.
* `nexus_ui.html`: Embedded dark-mode single-page Web application.
* `build.ps1` & `build.sh`: Windows PowerShell and POSIX build scripts.
* `create_signing_key.ps1`: Generates self-signed Windows Authenticode Code Signing PFX certificate.
* `sign_release.ps1`: Signs compiled `.exe` binaries with Authenticode signature.
* `.gitignore`: Excludes compiled binaries, log files, backups, and code signing PFX keys.

## Release & Deployment Workflow
1. **Compile Binaries:** `.\build.ps1`
2. **Sign Binaries:** `.\create_signing_key.ps1` (first time), then `.\sign_release.ps1`
3. **Commit & Push to Remote:** Ensure `.gitignore` is active, commit changes, and push to independent GitHub/GitLab remotes (`nexus-hardware-inspector-pro`).
