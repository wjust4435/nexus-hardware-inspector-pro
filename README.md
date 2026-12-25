# NEXUS Hardware Inspector Pro (v2.7.5)

[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue.svg)](https://www.gnu.org/licenses/gpl-3.0)
[![Platform: Windows x64 / ARM64](https://img.shields.io/badge/Platform-Windows%20x64%20%7C%20ARM64-0078D6.svg)](#building-from-source)
[![100% Air-Gapped Offline](https://img.shields.io/badge/Runtime-100%25%20Offline-bef264.svg)](#features)

> ⚠️ **Project Status & Archival Notice**  
> This repository contains a standalone, 100% air-gapped hardware inspection suite created with AI assistance as a side project. It is provided **"as-is"** for reference, inspection, and community use, and is **no longer under active development or maintenance**.  
>  
> *Note: This project is completely independent from the author's primary Rental ERP project.*

A standalone, **100% air-gapped offline**, anti-scam hardware diagnostics and buyer-verification suite for Windows laptops (**Intel/AMD x64** and **Qualcomm Snapdragon ARM64**). Built in Go + native x86-64 `CPUID` assembly + Windows Kernel/SMBIOS APIs with an embedded dark-mode web UI.

---

## Features

- **4-Layer Resilient Hardware Scan & 3-Way Cross-Verification**
  - **Layer 1 (Native Go / Kernel):** Direct x86-64 `CPUID` silicon brand check, raw SMBIOS (`GetSystemFirmwareTable('RSMB')` Types 0/1/2/17), `GlobalMemoryStatusEx`, `GetSystemPowerStatus`, `EnumDisplaySettingsW`, and direct `nvidia-smi`.
  - **Layer 2 (UTF-8 PowerShell CIM):** 64-bit Registry `qwMemorySize` VRAM, exact `C:` boot drive S.M.A.R.T. wear, EDID panel identification, BitLocker/KMS/MDM checks, Device Manager Error Code 43 / yellow-bang fault detection, and 30-day Windows Event Log forensics (BSOD `1001`, GPU TDR `4101`, `WHEA-Logger`, Kernel-Power `41`).
  - **Layer 3 & 4 (Automatic Failsafe Recovery):** Legacy WMI fallback and zero-PowerShell `reg.exe` emergency recovery.
- **Thermal Soak Stress Test & Benchmarks**
  - 2-minute default Thermal Soak (all-core native Go CPU burn + 1080p 8-pass WebGL2 GPU burn), live Thermal Soak Graph, `PROCHOT` throttle detection, AC-drain charger warning, and automatic 30-second post-stress cool-down paste check.
  - Free-space-guarded SSD Sequential (`FILE_FLAG_WRITE_THROUGH` + 4096-byte aligned `FILE_FLAG_NO_BUFFERING`) + 4K IOPS benchmark, low-RAM-safe 256MB/64MB RAM bit-flip test, 256MB/1GB WebGL2 GPU VRAM checksum test, and locale-independent Wi-Fi ping jitter burst.
- **A–Z Physical Hardware Suite (10 Live Checks)**
  - Touchpad click/bounce/drag/scroll, Safe Keyboard Lock & stuck-key detector, 9-pattern Display/Backlight Bleed/Color Banding/Ghosting fullscreen suite, 60Hz→12kHz speaker rattle sweep, microphone & webcam tests (auto-stopped on tab switch), Live USB/HDMI/Charger/Bluetooth watcher, Biometrics & 5×4 Touchscreen Digitizer grid, and a 6-item Physical Chassis Sign-Off.
- **Tamper-Evident SHA-256 Buyer Inspection Certificate**
  - Exports a printable HTML/PDF inspection certificate with a SHA-256 hash covering specs, red flags, Device Manager faults, stress/cool-down results, charger status, and physical sign-off.
- **1-Click Safe Fixes & Rollback**
  - Safe Windows stutter fixes (HAGS, DPC bloat pause, confirmed VBS toggle, Wi-Fi latency, High Perf power, shader cache) with automatic pre-tweak snapshot rollback (`%APPDATA%\NEXUS_Hardware_Inspector\fix_backup.json`).
- **Simple Mode & Optional AI Advisor**
  - Plain-English toggle for non-technical buyers, plus optional local Ollama or user-provided Gemini API key support.
- **Security**
  - Binds strictly to `127.0.0.1` on an ephemeral port with a 256-bit per-session `X-NEXUS-Token` CSRF guard and `Origin` verification on all sensitive endpoints.

---

## Repository Structure

```text
.
├── main.go                     # Local HTTP server, 4-layer scan engine, benchmarks, telemetry & safe fixes
├── smbios_windows.go           # Raw SMBIOS RSMB parser & Windows Kernel API wrappers
├── cpuid_amd64.go              # x86-64 CPUID brand reader (Go wrapper)
├── cpuid_amd64.s               # Native x86-64 CPUID assembly
├── cpuid_arm64.go              # ARM64 (Snapdragon X) processor reader
├── nexus_ui.html               # Embedded air-gapped frontend UI
├── tailwind.min.js             # Bundled offline Tailwind runtime
├── lucide.min.js               # Bundled offline Lucide icons
├── create_signing_key.ps1      # Creates local Code Signing Certificate (.pfx)
├── sign_release.ps1            # Signs compiled executables with Authenticode signature
├── build.ps1                   # Windows PowerShell build script
├── build.sh                    # Linux / macOS cross-compile script
├── LICENSE                     # GNU General Public License v3.0
├── GEMINI.md                   # AI Developer Instructions for this repository
└── README.md
```

---

## Building & Code Signing

Requires **Go 1.22+** (zero external Go module dependencies).

### 1. Compile Executables

**On Windows (PowerShell):**
```powershell
.\build.ps1
```

**On Linux / macOS (Cross-Compile for Windows):**
```bash
chmod +x build.sh
./build.sh
```

### 2. Code Signing Release Executables (Windows)

To create a local self-signed Authenticode certificate and sign the compiled binaries:

1. **Create the Signing Certificate:**
   ```powershell
   .\create_signing_key.ps1
   ```
   *Generates `NexusHardwareInspector_CodeSigning.pfx` and installs it to your local certificate store. All PFX keys are excluded from Git via `.gitignore`.*

2. **Sign the Compiled Executables:**
   ```powershell
   .\sign_release.ps1
   ```
   *Applies a digital Authenticode SHA-256 signature to `NEXUS_Hardware_Inspector_Pro.exe` and `NEXUS_Hardware_Inspector_Pro_ARM64.exe`.*

---

## Uploading to GitHub & GitLab (Independent Repository)

This project must be maintained in its own dedicated repositories named `nexus-hardware-inspector-pro` to avoid impacting the Rental ERP project.

### Step-by-Step Upload Instructions

1. **Initialize Git Repository locally:**
   ```powershell
   git init
   git add .
   git commit -m "Initial commit: NEXUS Hardware Inspector Pro v2.7.5"
   git branch -M main
   ```

2. **Add Remote Repositories:**
   * **GitHub:** Create a new repository on GitHub named `nexus-hardware-inspector-pro`.
   * **GitLab:** Create a new repository on GitLab named `nexus-hardware-inspector-pro`.

   Run the following commands in PowerShell:
   ```powershell
   # Add GitHub remote
   git remote add github https://github.com/YOUR_USERNAME/nexus-hardware-inspector-pro.git

   # Add GitLab remote
   git remote add gitlab https://gitlab.com/YOUR_USERNAME/nexus-hardware-inspector-pro.git
   ```

3. **Push Code to GitHub and GitLab:**
   ```powershell
   # Push to GitHub
   git push -u github main

   # Push to GitLab
   git push -u gitlab main
   ```

---

## License

This project is free software licensed under the **GNU General Public License v3.0 (GPL-3.0-or-later)**. See the [LICENSE](LICENSE) file for the full text.
