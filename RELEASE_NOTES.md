# NEXUS Hardware Inspector Pro v2.7.5 Release Notes

Official release for **NEXUS Hardware Inspector Pro v2.7.5**, licensed under GNU General Public License v3.0.

### ✨ Highlights & Features
- **4-Layer Resilient Hardware Scan:** Direct x86-64 `CPUID` silicon brand check, raw SMBIOS (`GetSystemFirmwareTable('RSMB')` Types 0/1/2/17), UTF-8 PowerShell CIM, WMI fallback, and zero-PowerShell `reg.exe` recovery.
- **Thermal Soak Stress Test & Benchmarks:** All-core native Go CPU burn + WebGL2 GPU burn, live Thermal Soak Graph, `PROCHOT` throttle detection, and cool-down paste check.
- **Physical Hardware Suite:** 10 live checks including Touchpad, Keyboard Lock, 9-pattern Display Bleed suite, 60Hz-12kHz speaker rattle sweep, Webcam, Microphone, Digitizer grid, and Physical Chassis sign-off.
- **SHA-256 Buyer Inspection Certificate:** Exports tamper-evident HTML/PDF certificate signed with SHA-256 hash.
- **1-Click Safe Fixes & Pre-Tweak Snapshot Rollback:** Automatic pre-tweak snapshot (`%APPDATA%\NEXUS_Hardware_Inspector\fix_backup.json`) before system tweaks.
- **100% Air-Gapped Security:** Local loopback `127.0.0.1` binding with 256-bit `X-NEXUS-Token` CSRF protection.

---

### 📦 Release Binaries
- `NEXUS_Hardware_Inspector_Pro.exe` – Windows 64-bit (Intel / AMD x64)
- `NEXUS_Hardware_Inspector_Pro_ARM64.exe` – Windows ARM64 (Qualcomm Snapdragon X)
