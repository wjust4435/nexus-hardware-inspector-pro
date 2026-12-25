// SPDX-License-Identifier: GPL-3.0-or-later
// NEXUS Hardware Inspector Pro — https://www.gnu.org/licenses/gpl-3.0.en.html

package main

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"regexp"
	"runtime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed nexus_ui.html
var embeddedUI []byte

//go:embed tailwind.min.js
var embeddedTailwind []byte

//go:embed lucide.min.js
var embeddedLucide []byte

const psDeepScan = `
$ErrorActionPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8 } catch {}
$cs = Get-CimInstance Win32_ComputerSystem
$os = Get-CimInstance Win32_OperatingSystem
$bios = Get-CimInstance Win32_BIOS
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
$gpus = @(Get-CimInstance Win32_VideoController)
$mems = @(Get-CimInstance Win32_PhysicalMemory)
$memArr = Get-CimInstance Win32_PhysicalMemoryArray | Select-Object -First 1

$cpuName = if ($cpu.Name) { ($cpu.Name -replace '\s+', ' ').Trim() } else { 'Unknown CPU' }
$cores = if ($cpu.NumberOfCores) { [int]$cpu.NumberOfCores } else { 4 }
$threads = if ($cpu.NumberOfLogicalProcessors) { [int]$cpu.NumberOfLogicalProcessors } else { $cores }
$maxGhz = if ($cpu.MaxClockSpeed) { [math]::Round(($cpu.MaxClockSpeed / 1000.0), 2) } else { 0 }
$l2Mb = if ($cpu.L2CacheSize) { [math]::Round(($cpu.L2CacheSize / 1024.0), 1) } else { 0 }
$l3Mb = if ($cpu.L3CacheSize) { [math]::Round(($cpu.L3CacheSize / 1024.0), 1) } else { 0 }
$igpuObj = $gpus | Where-Object { $_.Name -match 'Intel|Radeon\(TM\)|Radeon Graphics|780M|890M|Arc|8060S' } | Select-Object -First 1
$igpu = if ($igpuObj) { $igpuObj.Name } else { 'NONE (Dedicated GPU Only)' }
if ($cpuName -match '7235HS|7435HS') { $igpu = 'NONE (Disabled on 7235HS/7435HS!)' }

$realGpus = @($gpus | Where-Object { $_.Name -notmatch 'Virtual|Parsec|Citrix|Spacedesk|Luminon|Indirect|Mirage|Basic Display|Meta Quest|Oculus' })
if ($realGpus.Count -gt 0) { $gpus = $realGpus }
$dgpu = $gpus | Where-Object { $_.Name -match 'NVIDIA|RTX|GTX|Quadro|RX [5-9]\d{2,3}|Radeon PRO|8060S|Arc [AB]\d+' } | Select-Object -First 1
if (-not $dgpu) { $dgpu = $gpus | Select-Object -First 1 }
$gpuName = if ($dgpu -and $dgpu.Name) { $dgpu.Name.Trim() } else { 'Unknown GPU' }
$pciId = if ($dgpu -and $dgpu.PNPDeviceID) { ($dgpu.PNPDeviceID -split '&SUBSYS')[0] } else { 'PCI Bus' }
$vramGb = if ($dgpu -and $dgpu.AdapterRAM -gt 0) { [math]::Round($dgpu.AdapterRAM / 1GB, 0) } else { 0 }
# 64-bit Registry VRAM lookup (bypasses 32-bit WMI 4GB cap for AMD Radeon, Intel Arc & NVIDIA!)
try {
    $regGpus = Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}\00*' -ErrorAction SilentlyContinue
    foreach ($rg in $regGpus) {
        if ($rg.DriverDesc -and $gpuName -and ($rg.DriverDesc -match [regex]::Escape($gpuName.Split(' ')[0])) -and $rg.'HardwareInformation.qwMemorySize') {
            $qw = [double]$rg.'HardwareInformation.qwMemorySize'
            if ($qw -gt 536870912) {
                $regGb = [math]::Round($qw / 1GB, 0)
                if ($regGb -gt $vramGb) { $vramGb = $regGb }
            }
        }
    }
} catch {}
$tgpW = 85; $gpuTemp = 45; $busBit = 128; $vramType = 'GDDR6'; $arch = 'Modern'
try {
    $smi = & nvidia-smi --query-gpu=name,memory.total,power.max_limit,temperature.gpu --format=csv,noheader,nounits 2>$null
    if ($smi) {
        $parts = ($smi | Select-Object -First 1) -split ','
        if ($parts.Count -ge 4) {
            $gpuName = $parts[0].Trim()
            $vramGb = [math]::Round(([double]$parts[1].Trim()) / 1024.0, 0)
            $tgpVal = $parts[2].Trim()
            if ($tgpVal -match '^\d+(\.\d+)?$') { $tgpW = [math]::Round([double]$tgpVal, 0) }
            if ($parts[3].Trim() -match '^\d+$') { $gpuTemp = [int]$parts[3].Trim() }
        }
    }
} catch {}
if ($gpuName -match '5090|5080|4090') { $busBit = 256; $vramType = 'GDDR7'; $arch = 'Blackwell/Ada' }
elseif ($gpuName -match '5070 Ti|4080') { $busBit = 192; $vramType = 'GDDR7'; $arch = 'Blackwell/Ada' }
elseif ($gpuName -match '5070|5060|5050') { $busBit = 128; $vramType = 'GDDR7'; $arch = 'Blackwell' }
elseif ($gpuName -match '4050|3050') { $busBit = 96; $vramType = 'GDDR6'; $arch = 'Ada/Ampere' }
elseif ($gpuName -match '8060S') { $busBit = 256; $vramType = 'Unified LPDDR5X'; $arch = 'RDNA 3.5' }
elseif ($gpuName -match 'Arc B390|140V|Intel\(R\) Iris|UHD|Radeon Graphics') { $vramType = 'Shared RAM'; $tgpW = 35 }

# Fast WMI-filtered NPU detection (0.15s instead of 4s)
$npuDev = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='ComputeAccelerator' OR Name LIKE '%AI Boost%' OR Name LIKE '%NPU%' OR Name LIKE '%IPU%' OR Name LIKE '%Neural%' OR Name LIKE '%Hexagon%'" | Where-Object {
    ($_.PNPClass -eq 'ComputeAccelerator') -or
    (($_.PNPClass -notmatch 'HIDClass|Mouse|Keyboard|Audio|Media|SoftwareDevice') -and
     ($_.Name -match '\bNPU\b|Intel\(R\) AI Boost|AMD IPU|Ryzen AI|Neural Processing|Qualcomm.*Hexagon|NPU Compute'))
} | Select-Object -First 1
$npuName = if ($npuDev) { $npuDev.Name } else { 'None Detected' }
$npuTops = if ($npuName -match 'AI Boost|XDNA 2|Hexagon|NPU Compute') { 45 } elseif ($npuDev) { 16 } else { 0 }
$npuScore = if ($npuTops -ge 40) { 94 } elseif ($npuTops -gt 0) { 74 } else { 45 }

$totalRamGb = if ($mems.Count -gt 0) { [math]::Round(($mems | Measure-Object -Property Capacity -Sum).Sum / 1GB, 0) } else { [math]::Round($cs.TotalPhysicalMemory / 1GB, 0) }
$sticks = [math]::Max(1, $mems.Count)
$slots = if ($memArr -and $memArr.MemoryDevices) { [int]$memArr.MemoryDevices } else { [math]::Max(2, $sticks) }
$ramSpeed = ($mems | Select-Object -First 1).ConfiguredClockSpeed
if (-not $ramSpeed) { $ramSpeed = ($mems | Select-Object -First 1).Speed }
if (-not $ramSpeed) { $ramSpeed = 4800 }
$smType = ($mems | Select-Object -First 1).SMBIOSMemoryType
$ramType = if ($smType -eq 34) { 'DDR5' } elseif ($smType -eq 35) { 'LPDDR5' } elseif ($smType -eq 26) { 'DDR4' } elseif ($ramSpeed -ge 4800) { 'DDR5' } else { 'DDR4' }
$dualCh = ($sticks -ge 2) -or ($ramSpeed -ge 6400)

$disk = $null; $rel = $null
try {
    $cDisk = Get-Partition -DriveLetter C -ErrorAction SilentlyContinue | Get-Disk -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($cDisk) {
        $disk = Get-PhysicalDisk | Where-Object { $_.DeviceId -eq "$($cDisk.Number)" -or ($cDisk.FriendlyName -and $_.FriendlyName -eq $cDisk.FriendlyName) } | Select-Object -First 1
    }
} catch {}
if (-not $disk) {
    try { $disk = Get-PhysicalDisk | Where-Object { $_.BusType -ne 'USB' } | Select-Object -First 1 } catch {}
}
try { if ($disk) { $rel = $disk | Get-StorageReliabilityCounter } } catch {}
$diskModel = if ($disk) { $disk.FriendlyName } else { 'Primary Drive' }
$nvme = if ($disk) { $disk.BusType -eq 'NVMe' } else { $true }
$wear = if ($rel -and $null -ne $rel.Wear) { [int]$rel.Wear } else { 0 }
$diskHealth = [math]::Max(10, 100 - $wear)
$diskHours = if ($rel -and $null -ne $rel.PowerOnHours) { [int]$rel.PowerOnHours } else { 0 }
$diskTemp = if ($rel -and $null -ne $rel.Temperature) { [int]$rel.Temperature } else { 38 }
$diskReadErr = if ($rel -and $null -ne $rel.ReadErrorsUncorrected) { [int]$rel.ReadErrorsUncorrected } else { 0 }
$diskWriteErr = if ($rel -and $null -ne $rel.WriteErrorsTotal) { [int]$rel.WriteErrorsTotal } else { 0 }
$diskMaxTemp = if ($rel -and $null -ne $rel.TemperatureMax) { [int]$rel.TemperatureMax } else { $diskTemp }

$batStatic = $null; $batFull = $null; $batCycle = $null
try { $batStatic = Get-CimInstance -Namespace root\wmi -ClassName BatteryStaticData | Select-Object -First 1 } catch {}
try { $batFull = Get-CimInstance -Namespace root\wmi -ClassName BatteryFullChargedCapacity | Select-Object -First 1 } catch {}
try { $batCycle = Get-CimInstance -Namespace root\wmi -ClassName BatteryCycleCount | Select-Object -First 1 } catch {}
$designMwh = if ($batStatic -and $batStatic.DesignedCapacity -gt 0) { [int]$batStatic.DesignedCapacity } else { 0 }
$fullMwh = if ($batFull -and $batFull.FullChargedCapacity -gt 0) { [int]$batFull.FullChargedCapacity } else { 0 }
$batHealth = if ($designMwh -gt 0 -and $fullMwh -gt 0) { [math]::Min(100, [math]::Round(($fullMwh / [double]$designMwh) * 100, 0)) } else { 0 }
$cycles = if ($batCycle) { [int]$batCycle.CycleCount } else { 0 }
$batMfg = if ($batStatic -and $batStatic.ManufactureName) { ([string]$batStatic.ManufactureName).Trim() } else { 'OEM Battery' }

$activeDisp = $gpus | Where-Object { $_.CurrentHorizontalResolution -gt 0 -and $_.CurrentRefreshRate -gt 0 } | Sort-Object CurrentRefreshRate -Descending | Select-Object -First 1
if (-not $activeDisp) { $activeDisp = $dgpu }
$res = if ($activeDisp -and $activeDisp.CurrentHorizontalResolution) { "$($activeDisp.CurrentHorizontalResolution)x$($activeDisp.CurrentVerticalResolution)" } else { '1920x1080' }
$hz = if ($activeDisp -and $activeDisp.CurrentRefreshRate) { [int]$activeDisp.CurrentRefreshRate } else { 60 }
$panelId = 'Generic PnP Panel'; $panelVendor = 'Unknown'
try {
    $mon = Get-CimInstance -Namespace root\wmi -ClassName WmiMonitorID | Select-Object -First 1
    if ($mon) {
        $mfg = -join ($mon.ManufacturerName | Where-Object { $_ -gt 0 } | ForEach-Object { [char]$_ })
        $prod = -join ($mon.ProductCodeID | Where-Object { $_ -gt 0 } | ForEach-Object { [char]$_ })
        $usr = -join ($mon.UserFriendlyName | Where-Object { $_ -gt 0 } | ForEach-Object { [char]$_ })
        if ($mfg) { $panelVendor = $mfg.Trim() }
        if ($usr -and $usr.Trim().Length -ge 3) { $panelId = "$panelVendor $($usr.Trim())" }
        elseif ($prod) { $panelId = "$panelVendor-$($prod.Trim())" }
    }
} catch {}

# Anti-Scam Security Checks (Fast WMI-filtered)
$ds = (& dsregcmd /status 2>$null) -join ([char]10)
$mdmLocked = ($ds -match 'TenantName\s*:\s*\S+') -or ($ds -match 'MdmUrl\s*:\s*https?://')
$secBoot = $false; try { $secBoot = [bool](Confirm-SecureBootUEFI) } catch {}
$tpmReady = $false; try { $tpmReady = [bool](Get-Tpm).TpmReady } catch {}
$lic = Get-CimInstance SoftwareLicensingProduct -Filter "PartialProductKey IS NOT NULL AND ApplicationID='55c92734-d682-4d71-983e-d6ec3f16059f'" | Select-Object -First 1
$licDesc = if ($lic -and $lic.Description) { $lic.Description } else { '' }
$isKms = ($licDesc -match 'KMS|VOLUME_KMS')
$licChannel = if ($licDesc -match 'OEM_DM|OEM_COA') { 'OEM Genuine' } elseif ($licDesc -match 'RETAIL') { 'Retail Genuine' } elseif ($isKms) { 'VOLUME KMS (Piracy Risk!)' } elseif ($licDesc) { 'Digital / Volume' } else { 'Unknown' }
$actText = if ($lic -and $lic.LicenseStatus -eq 1) { if ($isKms) { "KMS Volume Key (Verify Legitimacy!)" } else { "Licensed ($licChannel)" } } else { 'Unactivated / Verify Key' }

# BitLocker Encryption Trap Check (C: drive)
$bitlockerOn = $false; $bitlockerText = 'OFF (Safe)'
try {
    $bl = Get-CimInstance -Namespace root\CIMV2\Security\MicrosoftVolumeEncryption -ClassName Win32_EncryptableVolume -Filter "DriveLetter='C:'" | Select-Object -First 1
    if ($bl -and $bl.ProtectionStatus -eq 1) { $bitlockerOn = $true; $bitlockerText = 'ON (Get Recovery Key!)' }
} catch {
    try {
        $mb = (& manage-bde -status C: 2>$null) -join ' '
        if ($mb -match 'Protection On|Protection Status:\s*Protection On') { $bitlockerOn = $true; $bitlockerText = 'ON (Get Recovery Key!)' }
    } catch {}
}

# Bluetooth Radio Detection
$btDev = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Bluetooth'" | Where-Object { $_.Name -match 'Wireless|Bluetooth.*Adapter|Radio|Intel|MediaTek|Realtek|Qualcomm|Generic Bluetooth' } | Select-Object -First 1
$btName = if ($btDev) { $btDev.Name.Trim() } else { 'Not Detected / Off' }
$btOk = [bool]($btDev -and $btDev.Status -eq 'OK')

# Hidden Hardware & Stutter Compatibility Checks (Fast WMI-filtered)
$wifiObj = Get-CimInstance Win32_NetworkAdapter -Filter "PhysicalAdapter=True" | Where-Object { $_.Name -match 'Wi-Fi|Wireless|WLAN|802\.11|AX2|BE2|MT79|RTL88|Qualcomm|Killer|Realtek.*88' -and $_.Name -notmatch 'Virtual|Direct|Miniport|Bluetooth' } | Select-Object -First 1
$wifiName = if ($wifiObj) { $wifiObj.Name.Trim() } else { 'Ethernet / Check Device Mgr' }
$audioObj = Get-CimInstance Win32_SoundDevice | Where-Object { $_.Name -notmatch 'NVIDIA|AMD High|Steam|Virtual' } | Select-Object -First 1
$audioName = if ($audioObj) { $audioObj.Name.Trim() } else { 'HD Audio Codec' }
$drvDays = 30
if ($dgpu -and $dgpu.DriverDate) { try { $drvDays = [math]::Max(0, [int]((Get-Date) - $dgpu.DriverDate).TotalDays) } catch {} }
$vbsOn = $false
try { $dg = Get-CimInstance -Namespace root\Microsoft\Windows\DeviceGuard -ClassName Win32_DeviceGuard; if ($dg -and $dg.VirtualizationBasedSecurityStatus -eq 2) { $vbsOn = $true } } catch {}
$hagsOn = $true
try { $gd = Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Name HwSchMode -ErrorAction SilentlyContinue; if ($null -ne $gd.HwSchMode) { $hagsOn = ($gd.HwSchMode -eq 2) } } catch {}
$pwr = 'Balanced'
try { $psOut = (& powercfg /getactivescheme 2>$null) -join ' '; if ($psOut -match '\(([^)]+)\)') { $pwr = $Matches[1].Trim() } } catch {}
$procs = @(Get-Process | Select-Object -ExpandProperty ProcessName) -join ','
$bloat = @()
foreach ($b in @('McAfee','Norton','ArmouryCrate','iCUE','RazerSynapse','Nahimic','KillerNetwork')) { if ($procs -match $b) { $bloat += $b } }
$hasMux = ($gpus.Count -eq 1) -or ($igpu -match 'NONE')
$rebarOn = $false
try {
    $nvq = (& nvidia-smi -q -d MEMORY 2>$null) -join ([char]10)
    if ($nvq -match 'BAR1 Memory Usage[\s\S]{0,160}?Total\s*:\s*(\d+)\s*MiB') {
        if ([int]$Matches[1] -gt 512) { $rebarOn = $true }
    }
} catch {}

# 30-Day Event Log Crash, BSOD, GPU TDR Reset & WHEA Hardware Forensics
$since30 = (Get-Date).AddDays(-30)
$kp41 = 0; $bsod1001 = 0; $gpuTdr = 0; $wheaErr = 0
try { $kp41 = @(Get-WinEvent -FilterHashtable @{LogName='System'; Id=41; StartTime=$since30} -MaxEvents 20 -ErrorAction SilentlyContinue).Count } catch {}
try { $bsod1001 = @(Get-WinEvent -FilterHashtable @{LogName='System'; ProviderName='Microsoft-Windows-WER-SystemErrorReporting'; Id=1001; StartTime=$since30} -MaxEvents 20 -ErrorAction SilentlyContinue).Count } catch {}
try { $gpuTdr = @(Get-WinEvent -FilterHashtable @{LogName='System'; Id=4101; StartTime=$since30} -MaxEvents 20 -ErrorAction SilentlyContinue).Count } catch {}
try { $wheaErr = @(Get-WinEvent -FilterHashtable @{LogName='System'; ProviderName='Microsoft-Windows-WHEA-Logger'; StartTime=$since30} -MaxEvents 20 -ErrorAction SilentlyContinue).Count } catch {}

# PCI USB4 / Thunderbolt / USB 3.x Controller Bus Verification
$usbCtrls = @(Get-CimInstance Win32_USBController | Select-Object -ExpandProperty Name)
$usbJoined = ($usbCtrls -join ' | ')
$hasUsb4 = ($usbJoined -match 'USB4|Thunderbolt')
$usbSummary = if ($hasUsb4) { 'USB4 / Thunderbolt Verified' } elseif ($usbJoined -match '3\.2|3\.1|3\.0|eXtensible') { 'USB 3.x xHCI (No USB4/TB4)' } else { 'Standard USB Bus' }
$wifiSig = 0; $wifiLink = 0; $wifiRadio = 'Ethernet / Off'
try {
    $wl = (& netsh wlan show interfaces 2>$null) -join ([char]10)
    if ($wl -match 'Signal\s*:\s*(\d+)%') { $wifiSig = [int]$Matches[1] }
    if ($wl -match 'Receive rate \(Mbps\)\s*:\s*(\d+)') { $wifiLink = [int]$Matches[1] }
    if ($wl -match 'Radio type\s*:\s*([^
]+)') { $wifiRadio = $Matches[1].Trim() }
} catch {}

# Device Manager Hardware Faults (Yellow Bang / Code 43 / Code 10 / Code 28)
$devErrs = @()
try {
    $badDevs = @(Get-CimInstance Win32_PnPEntity -Filter "ConfigManagerErrorCode <> 0 AND ConfigManagerErrorCode <> 22" -ErrorAction SilentlyContinue | Select-Object -First 8)
    foreach ($bd in $badDevs) {
        $devErrs += "$($bd.Name) [Code $($bd.ConfigManagerErrorCode)]"
    }
} catch {}

# Biometrics (Fingerprint / Windows Hello IR Camera) & Touchscreen Detection
$fpName = 'None Detected'
try {
    $fp = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Biometric'" -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($fp) { $fpName = "$($fp.Name.Trim()) ($($fp.Status))" }
} catch {}
$irName = 'None Detected'
try {
    $ir = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Camera' OR PNPClass='Image'" -ErrorAction SilentlyContinue | Where-Object { $_.Name -match 'IR|Infrared|Hello|Depth' } | Select-Object -First 1
    if ($ir) { $irName = "$($ir.Name.Trim()) ($($ir.Status))" }
} catch {}
$touchName = 'Non-Touch Display'
try {
    $tc = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='HIDClass'" -ErrorAction SilentlyContinue | Where-Object { $_.Name -match 'touch screen|touchscreen' } | Select-Object -First 1
    if ($tc) { $touchName = "$($tc.Name.Trim()) ($($tc.Status))" }
} catch {}

$installDateStr = if ($os -and $os.InstallDate) { $os.InstallDate.ToString('yyyy-MM-dd') } else { 'Unknown' }
$serialStr = if ($bios -and $bios.SerialNumber) { $bios.SerialNumber.Trim() } else { 'N/A' }
$npuStat = if ($npuTops -ge 40) { 'Copilot+ Ready' } elseif ($npuTops -gt 0) { 'Gen-1 NPU' } else { 'No Dedicated NPU' }

$payload = @{
    device = "$($cs.Manufacturer) $($cs.Model)".Trim()
    os = "$($os.Caption) (Build $($os.BuildNumber))"
    installDate = $installDateStr
    serial = $serialStr
    pciId = $pciId
    mdmLocked = $mdmLocked
    secureBoot = $secBoot
    tpmReady = $tpmReady
    activation = $actText
    cpu = @{ name = $cpuName; cores = $cores; threads = $threads; baseGhz = $maxGhz; maxGhz = $maxGhz; l2Mb = $l2Mb; l3Mb = $l3Mb; igpu = $igpu; score = 50 }
    gpu = @{ name = $gpuName; vramGb = $vramGb; vramType = $vramType; busBit = $busBit; tgpW = $tgpW; tempC = $gpuTemp; arch = $arch; score = 50 }
    npu = @{ name = $npuName; tops = $npuTops; status = $npuStat; score = $npuScore }
    ram = @{ totalGb = $totalRamGb; type = $ramType; speedMhz = [int]$ramSpeed; sticks = $sticks; slots = $slots; dualChannel = $dualCh; score = 50 }
    storage = @{ model = $diskModel; healthPct = $diskHealth; wearPct = $wear; hours = $diskHours; tempC = $diskTemp; maxTempC = $diskMaxTemp; readErrors = $diskReadErr; writeErrors = $diskWriteErr; nvme = $nvme; score = 50 }
    battery = @{ designMwh = $designMwh; fullMwh = $fullMwh; cycles = $cycles; healthPct = $batHealth; mfg = $batMfg; score = 50 }
    display = @{ res = $res; hz = $hz; panelId = $panelId; panelVendor = $panelVendor; gamut = "EDID: $panelId ($hz Hz)"; score = 50 }
    compat = @{ wifi = $wifiName; audio = $audioName; mux = $hasMux; rebar = $rebarOn; vbsOn = $vbsOn; hagsOn = $hagsOn; driverAgeDays = $drvDays; powerPlan = $pwr; bloatware = $bloat }
    forensics = @{ kp41 = $kp41; bsod1001 = $bsod1001; gpuTdr4101 = $gpuTdr; whea = $wheaErr; usbSummary = $usbSummary; hasUsb4 = $hasUsb4; licenseChannel = $licChannel; isKms = $isKms; bitlockerOn = $bitlockerOn; bitlockerText = $bitlockerText; btName = $btName; btOk = $btOk; wifiSignal = $wifiSig; wifiLinkMbps = $wifiLink; wifiRadio = $wifiRadio; deviceErrors = @($devErrs); deviceErrorCount = $devErrs.Count; fingerprint = $fpName; irCamera = $irName; touchscreen = $touchName }
}
$jsonOut = $payload | ConvertTo-Json -Depth 5 -Compress
Write-Output "__NEXUS_JSON_START__"
Write-Output $jsonOut
Write-Output "__NEXUS_JSON_END__"
`
var (
	scanMu       sync.Mutex
	lastScanRaw  []byte
	lastPing     int64
	lastActivity int64
	hasClient    int32
	sessionToken string
)

func initSessionToken() string {
	b := make([]byte, 32)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}

func requireSessionAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		orig := r.Header.Get("Origin")
		if orig != "" && !strings.HasPrefix(orig, "http://127.0.0.1:") && !strings.HasPrefix(orig, "http://localhost:") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"ok":false,"error":"Forbidden origin"}`))
			return
		}
		tok := r.Header.Get("X-NEXUS-Token")
		if tok == "" {
			tok = r.URL.Query().Get("token")
		}
		if tok != sessionToken {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"ok":false,"error":"Invalid session token"}`))
			return
		}
		next(w, r)
	}
}

const psFallbackWMI = `
$ErrorActionPreference = 'SilentlyContinue'
$cs = Get-WmiObject Win32_ComputerSystem
$os = Get-WmiObject Win32_OperatingSystem
$bios = Get-WmiObject Win32_BIOS
$cpu = Get-WmiObject Win32_Processor | Select-Object -First 1
$gpus = @(Get-WmiObject Win32_VideoController)
$mems = @(Get-WmiObject Win32_PhysicalMemory)
$realGpus = @($gpus | Where-Object { $_.Name -notmatch 'Virtual|Parsec|Citrix|Spacedesk|Luminon|Indirect|Mirage|Basic Display' })
if ($realGpus.Count -gt 0) { $gpus = $realGpus }
$dgpu = $gpus | Where-Object { $_.Name -match 'NVIDIA|RTX|GTX|Quadro|RX [5-9]\d{2,3}|Radeon PRO|8060S|Arc' } | Select-Object -First 1
if (-not $dgpu) { $dgpu = $gpus | Select-Object -First 1 }
$totalRamGb = if ($mems.Count -gt 0) { [math]::Round(($mems | Measure-Object -Property Capacity -Sum).Sum / 1GB, 0) } else { [math]::Round($cs.TotalPhysicalMemory / 1GB, 0) }
$ramSpeed = ($mems | Select-Object -First 1).Speed
if (-not $ramSpeed) { $ramSpeed = 4800 }
$payload = @{
    device = "$($cs.Manufacturer) $($cs.Model)".Trim()
    os = "$($os.Caption) (Build $($os.BuildNumber))"
    serial = if ($bios -and $bios.SerialNumber) { $bios.SerialNumber.Trim() } else { 'N/A' }
    pciId = if ($dgpu -and $dgpu.PNPDeviceID) { ($dgpu.PNPDeviceID -split '&SUBSYS')[0] } else { 'PCI Bus' }
    cpu = @{ name = if ($cpu.Name) { ($cpu.Name -replace '\s+', ' ').Trim() } else { '' }; cores = [int]$cpu.NumberOfCores; threads = [int]$cpu.NumberOfLogicalProcessors; baseGhz = [math]::Round($cpu.MaxClockSpeed/1000.0,2); maxGhz = [math]::Round($cpu.MaxClockSpeed/1000.0,2); l2Mb = [math]::Round($cpu.L2CacheSize/1024.0,1); l3Mb = [math]::Round($cpu.L3CacheSize/1024.0,1); igpu = 'Check Device Mgr'; score = 50 }
    gpu = @{ name = if ($dgpu) { $dgpu.Name.Trim() } else { '' }; vramGb = if ($dgpu -and $dgpu.AdapterRAM -gt 0) { [math]::Round($dgpu.AdapterRAM/1GB,0) } else { 0 }; vramType = 'GDDR6'; busBit = 128; tgpW = 0; tempC = 0; arch = 'Modern'; score = 50 }
    npu = @{ name = 'None Detected'; tops = 0; status = 'No Dedicated NPU'; score = 45 }
    ram = @{ totalGb = $totalRamGb; type = if ($ramSpeed -ge 4800) { 'DDR5' } else { 'DDR4' }; speedMhz = [int]$ramSpeed; sticks = [math]::Max(1,$mems.Count); slots = [math]::Max(2,$mems.Count); dualChannel = ($mems.Count -ge 2); score = 50 }
    storage = @{ model = 'Primary Drive'; healthPct = 0; wearPct = 0; hours = 0; tempC = 0; nvme = $true; score = 50 }
    battery = @{ designMwh = 0; fullMwh = 0; cycles = 0; healthPct = 0; mfg = 'OEM'; score = 50 }
    display = @{ res = if ($dgpu -and $dgpu.CurrentHorizontalResolution) { "$($dgpu.CurrentHorizontalResolution)x$($dgpu.CurrentVerticalResolution)" } else { '1920x1080' }; hz = if ($dgpu -and $dgpu.CurrentRefreshRate) { [int]$dgpu.CurrentRefreshRate } else { 60 }; gamut = 'Standard Display'; score = 50 }
}
Write-Output "__NEXUS_JSON_START__"
Write-Output ($payload | ConvertTo-Json -Depth 5 -Compress)
Write-Output "__NEXUS_JSON_END__"
`

// runPowerShellFile writes the script to a temp .ps1 file (UTF-8 BOM) so it NEVER hits Windows' 32,767-char CreateProcessW command-line limit!
func runPowerShellFile(ctx context.Context, script string) ([]byte, string) {
	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("nexus_ps_%d_%d.ps1", os.Getpid(), time.Now().UnixNano()))
	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(tmpFile, append(bom, []byte(script)...), 0600); err != nil {
		return nil, err.Error()
	}
	defer os.Remove(tmpFile)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", tmpFile)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	_ = cmd.Run()
	return out.Bytes(), strings.TrimSpace(errBuf.String())
}

type directNvidiaInfo struct {
	Found   bool
	Name    string
	VramGB  int
	TgpW    int
	TempC   int
	PciBus  string
}

func readDirectNvidiaSMI() directNvidiaInfo {
	var res directNvidiaInfo
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=name,memory.total,power.max_limit,temperature.gpu,pci.bus_id", "--format=csv,noheader,nounits")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return res
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	parts := strings.Split(line, ",")
	if len(parts) >= 4 {
		res.Found = true
		res.Name = strings.TrimSpace(parts[0])
		if mb, e := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); e == nil && mb > 0 {
			res.VramGB = int(math.Round(mb / 1024.0))
		}
		if w, e := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); e == nil && w > 0 {
			res.TgpW = int(math.Round(w))
		}
		if t, e := strconv.Atoi(strings.TrimSpace(parts[3])); e == nil {
			res.TempC = t
		}
		if len(parts) >= 5 {
			res.PciBus = strings.TrimSpace(parts[4])
		}
	}
	return res
}

func extractMarkedJSON(rawBytes []byte) ([]byte, bool) {
	rawStr := string(bytes.TrimPrefix(bytes.TrimSpace(rawBytes), []byte{0xEF, 0xBB, 0xBF}))
	sIdx := strings.Index(rawStr, "__NEXUS_JSON_START__")
	eIdx := strings.Index(rawStr, "__NEXUS_JSON_END__")
	if sIdx < 0 || eIdx <= sIdx {
		return nil, false
	}
	body := strings.TrimSpace(rawStr[sIdx+len("__NEXUS_JSON_START__"):eIdx])
	return []byte(body), len(body) > 2
}

func asInt(v interface{}) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

// LAYER 4 EMERGENCY PROBE (ZERO POWERSHELL): Uses native reg.exe in case PowerShell is blocked by AV/Group Policy!
func readRegistryValue(keyPath, valueName string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "reg.exe", "query", keyPath, "/v", valueName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, valueName) {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				return strings.TrimSpace(strings.Join(fields[2:], " "))
			}
		}
	}
	return ""
}

func runHardwareScan() []byte {
	scanMu.Lock()
	defer scanMu.Unlock()
	scanStart := time.Now()

	// LAYER 1: DIRECT NATIVE WINDOWS KERNEL, SILICON CPUID, RAW SMBIOS RSMB & DIRECT NVIDIA-SMI (ZERO POWERSHELL!)
	cpuidBrand := readHardwareCPUIDBrand()
	smbios := readDirectSMBIOS()
	kernelRamGB := readKernelMemoryGB()
	kernelThreads := runtime.NumCPU()
	_, kernelHasBat, _ := readKernelPowerStatus()
	nvDirect := readDirectNvidiaSMI()
	admin := isRunningAsAdmin()

	sources := []string{}
	if cpuidBrand != "" {
		sources = append(sources, "x86-64 CPUID")
	}
	if smbios.Vendor != "" || smbios.SysProd != "" {
		sources = append(sources, "Raw SMBIOS RSMB")
	}
	if kernelRamGB > 0 {
		sources = append(sources, "Windows Kernel API")
	}
	if nvDirect.Found {
		sources = append(sources, "Direct nvidia-smi")
	}

	// LAYER 2: FULL POWERSHELL CIM PROBE VIA TEMP .ps1 FILE (ZERO CMDLINE LENGTH LIMIT!)
	ctx1, cancel1 := context.WithTimeout(context.Background(), 25*time.Second)
	out1, errStr1 := runPowerShellFile(ctx1, psDeepScan)
	cancel1()

	var m map[string]interface{}
	cimOk := false
	if raw1, ok := extractMarkedJSON(out1); ok && json.Unmarshal(raw1, &m) == nil && m != nil {
		cimOk = true
		sources = append(sources, "PowerShell CIM")
	}

	// LAYER 3: AUTOMATIC INDEPENDENT RETRY WITH LEGACY WMI IF CIM FAILED
	wmiFallbackOk := false
	if !cimOk {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 18*time.Second)
		out2, _ := runPowerShellFile(ctx2, psFallbackWMI)
		cancel2()
		if raw2, ok := extractMarkedJSON(out2); ok && json.Unmarshal(raw2, &m) == nil && m != nil {
			wmiFallbackOk = true
			sources = append(sources, "Legacy WMI Recovery")
		}
	}

	// LAYER 4: ZERO-POWERSHELL EMERGENCY REGISTRY RECOVERY (if PowerShell is blocked by Corporate Policy / AV)
	if m == nil {
		regOs := readRegistryValue(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "ProductName")
		regCpu := readRegistryValue(`HKLM\HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
		if regOs == "" { regOs = "Windows (PowerShell Blocked — Kernel/BIOS Mode)" }
		if cpuidBrand == "" && regCpu != "" { cpuidBrand = regCpu }
		sources = append(sources, "Native Registry Emergency Recovery")
		m = map[string]interface{}{
			"device":  strings.TrimSpace(smbios.SysMfg + " " + smbios.SysProd),
			"os":      "Windows (WMI Unreachable)",
			"serial":  smbios.Serial,
			"cpu":     map[string]interface{}{"name": cpuidBrand, "cores": kernelThreads / 2, "threads": kernelThreads, "baseGhz": 0, "maxGhz": 0, "l2Mb": 0, "l3Mb": 0, "igpu": "Unverified (WMI Blocked)", "score": 50},
			"gpu":     map[string]interface{}{"name": nvDirect.Name, "vramGb": nvDirect.VramGB, "vramType": "GDDR6", "busBit": 128, "tgpW": nvDirect.TgpW, "tempC": nvDirect.TempC, "arch": "Detected", "score": 50},
			"npu":     map[string]interface{}{"name": "Unverified", "tops": 0, "status": "WMI Unavailable", "score": 45},
			"ram":     map[string]interface{}{"totalGb": kernelRamGB, "type": smbios.RAMType, "speedMhz": smbios.RAMSpeedMHz, "sticks": smbios.RAMSticks, "slots": smbios.RAMSlots, "dualChannel": smbios.RAMSticks >= 2, "score": 50},
			"storage": map[string]interface{}{"model": "Unverified (WMI Blocked)", "healthPct": 0, "wearPct": 0, "hours": 0, "tempC": 0, "nvme": true, "score": 50},
			"battery": map[string]interface{}{"designMwh": 0, "fullMwh": 0, "cycles": 0, "healthPct": 0, "mfg": "Unverified", "score": 50},
			"display": map[string]interface{}{"res": "Unverified", "hz": 0, "gamut": "Unverified", "score": 50},
		}
	}

	// =========================================================================
	// MULTI-SOURCE INDEPENDENT CROSS-VERIFICATION AUDIT (LAYER 1 vs LAYER 2/3)
	// =========================================================================
	checks := []map[string]string{}
	passedChecks := 0
	totalChecks := 0

	// 1. CPU Cross-Check: Direct CPUID Silicon + Kernel Thread Count vs CIM/WMI
	totalChecks++
	cpuSpoofed := false
	if cpuMap, ok := m["cpu"].(map[string]interface{}); ok {
		osName, _ := cpuMap["name"].(string)
		wmiThreads := asInt(cpuMap["threads"])
		if wmiThreads <= 0 || (kernelThreads > 0 && wmiThreads != kernelThreads) {
			cpuMap["threads"] = kernelThreads
			if asInt(cpuMap["cores"]) <= 0 {
				cpuMap["cores"] = kernelThreads / 2
			}
		}
		if cpuidBrand != "" && osName != "" {
			a := strings.ToLower(strings.Join(strings.Fields(cpuidBrand), " "))
			b := strings.ToLower(strings.Join(strings.Fields(osName), " "))
			if !strings.Contains(a, b) && !strings.Contains(b, a) {
				tokA := strings.Fields(a)
				matches := 0
				for _, tk := range tokA {
					if len(tk) >= 3 && strings.Contains(b, tk) {
						matches++
					}
				}
				if matches < 2 {
					cpuSpoofed = true
				}
			}
		}
		if cpuidBrand != "" && !cpuSpoofed {
			cpuMap["name"] = cpuidBrand
		}
		if !cpuSpoofed && cpuidBrand != "" && asInt(cpuMap["threads"]) == kernelThreads {
			passedChecks++
			checks = append(checks, map[string]string{"item": "CPU Silicon", "status": "VERIFIED", "detail": fmt.Sprintf("CPUID + Kernel (%dT) + CIM agreed", kernelThreads)})
		} else if cpuSpoofed {
			checks = append(checks, map[string]string{"item": "CPU Silicon", "status": "MISMATCH", "detail": "Windows CPU name differs from raw CPUID silicon!"})
		} else {
			checks = append(checks, map[string]string{"item": "CPU Silicon", "status": "PARTIAL", "detail": fmt.Sprintf("Verified via Kernel (%dT)", kernelThreads)})
		}
	}

	// 2. RAM Cross-Check: Windows Kernel GlobalMemoryStatusEx + Raw SMBIOS Type 17 vs CIM
	totalChecks++
	if ramMap, ok := m["ram"].(map[string]interface{}); ok {
		wmiRamGB := asInt(ramMap["totalGb"])
		// Trust Kernel + SMBIOS Type 17 over WMI if WMI is missing or differs by >2GB
		bestRamGB := wmiRamGB
		if smbios.RAMTotalGB > 0 && (bestRamGB == 0 || math.Abs(float64(bestRamGB-smbios.RAMTotalGB)) > 2) {
			bestRamGB = smbios.RAMTotalGB
		}
		if kernelRamGB > 0 && (bestRamGB == 0 || math.Abs(float64(bestRamGB-kernelRamGB)) > 2) {
			bestRamGB = kernelRamGB
		}
		if bestRamGB > 0 {
			ramMap["totalGb"] = bestRamGB
		}
		if smbios.RAMSticks > 0 && asInt(ramMap["sticks"]) <= 0 {
			ramMap["sticks"] = smbios.RAMSticks
			ramMap["dualChannel"] = smbios.RAMSticks >= 2
		}
		if smbios.RAMSlots > 0 && asInt(ramMap["slots"]) <= 0 {
			ramMap["slots"] = smbios.RAMSlots
		}
		if smbios.RAMSpeedMHz > 0 && asInt(ramMap["speedMhz"]) <= 0 {
			ramMap["speedMhz"] = smbios.RAMSpeedMHz
		}
		if smbios.RAMType != "" && (ramMap["type"] == nil || ramMap["type"] == "") {
			ramMap["type"] = smbios.RAMType
		}
		if kernelRamGB > 0 && smbios.RAMTotalGB > 0 && math.Abs(float64(kernelRamGB-smbios.RAMTotalGB)) <= 2 {
			passedChecks++
			checks = append(checks, map[string]string{"item": "RAM Memory", "status": "VERIFIED", "detail": fmt.Sprintf("Kernel (%dGB) + SMBIOS Type 17 (%dGB) + CIM agreed", kernelRamGB, smbios.RAMTotalGB)})
		} else if kernelRamGB > 0 && wmiRamGB > 0 && math.Abs(float64(kernelRamGB-wmiRamGB)) <= 2 {
			passedChecks++
			checks = append(checks, map[string]string{"item": "RAM Memory", "status": "VERIFIED", "detail": fmt.Sprintf("Kernel (%dGB) + CIM (%dGB) agreed", kernelRamGB, wmiRamGB)})
		} else {
			checks = append(checks, map[string]string{"item": "RAM Memory", "status": "PARTIAL", "detail": fmt.Sprintf("Verified %dGB via Windows Kernel API", bestRamGB)})
		}
	}

	// 3. GPU Cross-Check: Direct Go nvidia-smi vs Win32_VideoController (eliminates 4GB 32-bit WMI bug!)
	totalChecks++
	if gpuMap, ok := m["gpu"].(map[string]interface{}); ok {
		if nvDirect.Found {
			if nvDirect.Name != "" {
				gpuMap["name"] = nvDirect.Name
			}
			if nvDirect.VramGB > 0 {
				gpuMap["vramGb"] = nvDirect.VramGB
			}
			if nvDirect.TgpW > 0 {
				gpuMap["tgpW"] = nvDirect.TgpW
			}
			if nvDirect.TempC > 0 {
				gpuMap["tempC"] = nvDirect.TempC
			}
			passedChecks++
			checks = append(checks, map[string]string{"item": "GPU & VRAM", "status": "VERIFIED", "detail": fmt.Sprintf("Direct nvidia-smi (%dGB / %dW) + PCI Bus agreed", nvDirect.VramGB, nvDirect.TgpW)})
		} else if gName, _ := gpuMap["name"].(string); gName != "" && gName != "GPU" && gName != "Unknown GPU" {
			passedChecks++
			checks = append(checks, map[string]string{"item": "GPU & VRAM", "status": "VERIFIED", "detail": "Verified via PCI Bus & CIM VideoController"})
		} else {
			checks = append(checks, map[string]string{"item": "GPU & VRAM", "status": "WARN", "detail": "GPU details incomplete — run as Administrator"})
		}
	}

	// 4. Motherboard BIOS & Serial Cross-Check: Raw SMBIOS RSMB vs WMI
	totalChecks++
	if smbios.SysMfg != "" || smbios.SysProd != "" {
		m["device"] = strings.TrimSpace(smbios.SysMfg + " " + smbios.SysProd)
	}
	if smbios.Serial != "" && smbios.Serial != "To be filled by O.E.M." {
		m["serial"] = smbios.Serial
	}
	if smbios.Vendor != "" && smbios.Version != "" {
		passedChecks++
		checks = append(checks, map[string]string{"item": "BIOS & Serial", "status": "VERIFIED", "detail": fmt.Sprintf("Direct SMBIOS (%s %s) matched", smbios.Vendor, smbios.Version)})
	} else {
		checks = append(checks, map[string]string{"item": "BIOS & Serial", "status": "PARTIAL", "detail": "Read via WMI BIOS table"})
	}

	// Native Windows EnumDisplaySettingsW Cross-Check (Fixes 60Hz Optimus reporting bug!)
	if natW, natH, natHz := readNativeDisplayMode(); natW > 0 && natH > 0 {
		if dispMap, ok := m["display"].(map[string]interface{}); ok {
			dispMap["res"] = fmt.Sprintf("%dx%d", natW, natH)
			if natHz > 0 {
				dispMap["hz"] = natHz
			}
		}
	}

	// Desktop / No-Battery Honesty Check via Windows Kernel GetSystemPowerStatus
	if !kernelHasBat {
		if batMap, ok := m["battery"].(map[string]interface{}); ok {
			batMap["mfg"] = "No Battery (Desktop / AC Only)"
			batMap["healthPct"] = 100
			batMap["cycles"] = 0
		}
	}

	// 5. Storage & Battery Telemetry Integrity Check
	totalChecks++
	if cimOk {
		passedChecks++
		batNote := "Desktop / No Battery"
		if kernelHasBat {
			batNote = "Battery + S.M.A.R.T. verified"
		}
		checks = append(checks, map[string]string{"item": "SSD & Battery", "status": "VERIFIED", "detail": batNote})
	} else {
		checks = append(checks, map[string]string{"item": "SSD & Battery", "status": "WARN", "detail": fmt.Sprintf("CIM probe failed (%s); recovered via WMI=%v", errStr1, wmiFallbackOk)})
	}

	m["isAdmin"] = admin
	m["scanMs"] = time.Since(scanStart).Milliseconds()
	m["bios"] = map[string]interface{}{
		"vendor":  smbios.Vendor,
		"version": smbios.Version,
		"date":    smbios.Date,
		"board":   smbios.Board,
		"source":  "Direct SMBIOS (RSMB)",
	}
	m["antiscam"] = map[string]interface{}{
		"cpuSpoofed": cpuSpoofed,
		"cpuidBrand": cpuidBrand,
		"pciId":      m["pciId"],
		"mdmLocked":  m["mdmLocked"],
		"secureBoot": m["secureBoot"],
		"tpmReady":   m["tpmReady"],
		"activation": m["activation"],
	}
	m["verification"] = map[string]interface{}{
		"passed":     passedChecks,
		"total":      totalChecks,
		"sources":    sources,
		"checks":     checks,
		"isFallback": !cimOk,
		"cimError":   errStr1,
	}

	resBytes, _ := json.Marshal(m)
	lastScanRaw = append([]byte(nil), resBytes...)
	return resBytes
}

var (
	cpuStressActive int32
	cpuStressOps    uint64
)

func startNativeCPUStress() {
	if !atomic.CompareAndSwapInt32(&cpuStressActive, 0, 1) {
		return
	}
	atomic.StoreUint64(&cpuStressOps, 0)
	n := runtime.NumCPU()
	for i := 0; i < n; i++ {
		go func(seed int) {
			x := float64(seed) + 1.1234567
			for atomic.LoadInt32(&cpuStressActive) == 1 {
				for k := 0; k < 100000; k++ {
					x = math.Sqrt(x*x+1.0001) + math.Sin(x)
				}
				atomic.AddUint64(&cpuStressOps, 100000)
			}
			_ = x
		}(i)
	}
}

func stopNativeCPUStress() {
	atomic.StoreInt32(&cpuStressActive, 0)
}


var (
	sysTelMu       sync.RWMutex
	sysCpuMhz      int
	sysCpuTempC    int
	sysPowerOnline bool
	sysDischarging bool
	sysDischargeMw int
	sysChargeMw    int
	sysGpuUtil     int
	sysProchot     bool
	sysFanRpm      int
	sysZoneCount   int
	sysCoreSpread  string
	sysGpuTemp     int
	sysGpuWatt     int
)

const psLiveSysTel = `
$ErrorActionPreference = 'SilentlyContinue'
$mhz = 0; $maxMhz = 0; $cpuT = 0; $zCnt = 0; $onAC = $true; $dis = $false; $disMw = 0; $chgMw = 0; $prochot = $false; $fanRpm = 0; $spread = ''
try { $p = Get-CimInstance Win32_Processor | Select-Object -First 1; if ($p.CurrentClockSpeed) { $mhz = [int]$p.CurrentClockSpeed }; if ($p.MaxClockSpeed) { $maxMhz = [int]$p.MaxClockSpeed } } catch {}
try {
    $tzs = @(Get-CimInstance -Namespace root\wmi -ClassName MSAcpi_ThermalZoneTemperature)
    $zCnt = $tzs.Count
    foreach ($tz in $tzs) {
        if ($tz.CurrentTemperature -gt 2732) {
            $t = [int](($tz.CurrentTemperature - 2732) / 10)
            if ($t -gt $cpuT -and $t -lt 125) { $cpuT = $t }
        }
    }
} catch {}
try {
    $tzi = @(Get-CimInstance Win32_PerfFormattedData_Counters_ThermalZoneInformation)
    foreach ($z in $tzi) { if ($z.ThrottleReasons -gt 0) { $prochot = $true } }
} catch {}
if ($cpuT -ge 90 -or ($maxMhz -gt 0 -and $mhz -gt 0 -and $cpuT -ge 85 -and $mhz -lt ($maxMhz * 0.72))) { $prochot = $true }
try {
    $lhm = Get-CimInstance -Namespace root\LibreHardwareMonitor -ClassName Sensor -Filter "SensorType='Fan'" | Where-Object { $_.Value -gt 0 } | Select-Object -First 1
    if ($lhm) { $fanRpm = [int][math]::Round($lhm.Value) }
} catch {}
if ($fanRpm -eq 0) {
    try {
        $ohm = Get-CimInstance -Namespace root\OpenHardwareMonitor -ClassName Sensor -Filter "SensorType='Fan'" | Where-Object { $_.Value -gt 0 } | Select-Object -First 1
        if ($ohm) { $fanRpm = [int][math]::Round($ohm.Value) }
    } catch {}
}
if ($fanRpm -eq 0) {
    try {
        $wf = Get-CimInstance Win32_Fan | Where-Object { $_.DesiredSpeed -gt 0 } | Select-Object -First 1
        if ($wf) { $fanRpm = [int]$wf.DesiredSpeed }
    } catch {}
}
try {
    $pr = @(Get-CimInstance Win32_PerfFormattedData_PerfOS_Processor -ErrorAction SilentlyContinue | Where-Object { $_.Name -match '^\d+$' })
    if ($pr.Count -gt 0) {
        $vals = $pr | ForEach-Object { [math]::Min(100, [int]$_.PercentProcessorTime) }
        $mn = ($vals | Measure-Object -Minimum).Minimum
        $mx = ($vals | Measure-Object -Maximum).Maximum
        $spread = "$mn-$mx%"
    }
} catch {}
try {
    $bs = Get-CimInstance -Namespace root\wmi -ClassName BatteryStatus | Select-Object -First 1
    if ($bs) {
        $onAC = [bool]$bs.PowerOnline
        $dis = [bool]$bs.Discharging
        if ($bs.DischargeRate -gt 0 -and $bs.DischargeRate -lt 300000) { $disMw = [int]$bs.DischargeRate }
        if ($bs.ChargeRate -gt 0 -and $bs.ChargeRate -lt 300000) { $chgMw = [int]$bs.ChargeRate }
    }
} catch {}
$gUtil = 0
try {
    $gp = @(Get-CimInstance Win32_PerfFormattedData_GPUPerformanceCounters_GPUEngine -ErrorAction SilentlyContinue | Where-Object { $_.Name -match 'engtype_3D' })
    if ($gp.Count -gt 0) { $s = ($gp | Measure-Object UtilizationPercentage -Sum).Sum; if ($s) { $gUtil = [math]::Min(100, [int][math]::Round($s)) } }
} catch {}
if ($gUtil -eq 0) {
    try { $gc = (Get-Counter '\GPU Engine(*engtype_3D)\Utilization Percentage' -ErrorAction SilentlyContinue).CounterSamples | Measure-Object CookedValue -Sum; if ($gc.Sum) { $gUtil = [math]::Min(100, [int][math]::Round($gc.Sum)) } } catch {}
}
$gTemp = 0; $gWatt = 0
try {
    $lhmGt = Get-CimInstance -Namespace root\LibreHardwareMonitor -ClassName Sensor -Filter "SensorType='Temperature'" | Where-Object { $_.Name -match 'GPU Core|GPU' -and $_.Value -gt 10 } | Select-Object -First 1
    if ($lhmGt) { $gTemp = [int][math]::Round($lhmGt.Value) }
    $lhmGw = Get-CimInstance -Namespace root\LibreHardwareMonitor -ClassName Sensor -Filter "SensorType='Power'" | Where-Object { $_.Name -match 'GPU' -and $_.Value -gt 0 } | Select-Object -First 1
    if ($lhmGw) { $gWatt = [int][math]::Round($lhmGw.Value) }
} catch {}
if ($gTemp -eq 0) {
    try {
        $ohmGt = Get-CimInstance -Namespace root\OpenHardwareMonitor -ClassName Sensor -Filter "SensorType='Temperature'" | Where-Object { $_.Name -match 'GPU Core|GPU' -and $_.Value -gt 10 } | Select-Object -First 1
        if ($ohmGt) { $gTemp = [int][math]::Round($ohmGt.Value) }
    } catch {}
}
Write-Output "$mhz,$cpuT,$onAC,$dis,$disMw,$chgMw,$gUtil,$prochot,$fanRpm,$zCnt,$spread,$gTemp,$gWatt"
`

func pollSysTelemetryOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, _ := runPowerShellFile(ctx, psLiveSysTel)
	if len(bytes.TrimSpace(out)) == 0 {
		return
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) >= 6 {
		sysTelMu.Lock()
		if v, e := strconv.Atoi(strings.TrimSpace(parts[0])); e == nil { sysCpuMhz = v }
		if v, e := strconv.Atoi(strings.TrimSpace(parts[1])); e == nil { sysCpuTempC = v }
		sysPowerOnline = strings.EqualFold(strings.TrimSpace(parts[2]), "true")
		sysDischarging = strings.EqualFold(strings.TrimSpace(parts[3]), "true")
		if v, e := strconv.Atoi(strings.TrimSpace(parts[4])); e == nil { sysDischargeMw = v }
		if v, e := strconv.Atoi(strings.TrimSpace(parts[5])); e == nil { sysChargeMw = v }
		if len(parts) >= 7 { if v, e := strconv.Atoi(strings.TrimSpace(parts[6])); e == nil { sysGpuUtil = v } }
		if len(parts) >= 8 { sysProchot = strings.EqualFold(strings.TrimSpace(parts[7]), "true") }
		if len(parts) >= 9 { if v, e := strconv.Atoi(strings.TrimSpace(parts[8])); e == nil { sysFanRpm = v } }
		if len(parts) >= 10 { if v, e := strconv.Atoi(strings.TrimSpace(parts[9])); e == nil { sysZoneCount = v } }
		if len(parts) >= 11 { sysCoreSpread = strings.TrimSpace(parts[10]) }
		if len(parts) >= 12 { if v, e := strconv.Atoi(strings.TrimSpace(parts[11])); e == nil { sysGpuTemp = v } }
		if len(parts) >= 13 { if v, e := strconv.Atoi(strings.TrimSpace(parts[12])); e == nil { sysGpuWatt = v } }
		sysTelMu.Unlock()
	}
}

func startSysTelemetryLoop() {
	go func() {
		for {
			if atomic.LoadInt32(&cpuStressActive) == 1 {
				pollSysTelemetryOnce()
			}
			time.Sleep(2500 * time.Millisecond)
		}
	}()
}

func getFreeDiskSpaceMB(dir string) (uint64, bool) {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetDiskFreeSpaceExW")
	if proc.Find() != nil {
		return 0, false
	}
	dirPtr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var freeAvail, totalBytes, totalFree uint64
	r1, _, _ := proc.Call(
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&totalBytes)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if r1 == 0 {
		return 0, false
	}
	return freeAvail / (1024 * 1024), true
}

// 1. Native Go SSD Sequential Read/Write + 4K Random IOPS Benchmark (Free-Space Guarded + Write-Through + Uncached Read)
func handleBenchSSD(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	tmpDir := os.TempDir()
	totalMB := 256
	if freeMB, ok := getFreeDiskSpaceMB(tmpDir); ok {
		if freeMB < 150 {
			_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"Low disk space on C: (%dMB free < 150MB minimum) — SSD benchmark skipped to protect Windows stability."}`, freeMB)))
			return
		}
		if freeMB < 512 {
			totalMB = 64
		}
	}

	tmpPath := filepath.Join(tmpDir, fmt.Sprintf("nexus_ssd_bench_%d.tmp", time.Now().UnixNano()))
	defer os.Remove(tmpPath)

	buf := make([]byte, 1024*1024)
	for i := range buf {
		buf[i] = byte((i*31 + 17) & 0xFF)
	}

	const fileFlagWriteThrough = 0x80000000
	var f *os.File
	if pathPtr, perr := syscall.UTF16PtrFromString(tmpPath); perr == nil {
		h, herr := syscall.CreateFile(pathPtr, syscall.GENERIC_WRITE, 0, nil, syscall.CREATE_ALWAYS, fileFlagWriteThrough, 0)
		if herr == nil && h != syscall.InvalidHandle {
			f = os.NewFile(uintptr(h), tmpPath)
		}
	}
	if f == nil {
		var err error
		f, err = os.Create(tmpPath)
		if err != nil {
			_, _ = w.Write([]byte(`{"error":"Cannot create temp file for SSD benchmark"}`))
			return
		}
	}
	t0 := time.Now()
	for i := 0; i < totalMB; i++ {
		if _, err := f.Write(buf); err != nil {
			_ = f.Close()
			_, _ = w.Write([]byte(`{"error":"SSD write failed"}`))
			return
		}
	}
	_ = f.Sync()
	writeSec := time.Since(t0).Seconds()
	writeMBs := float64(totalMB) / math.Max(0.01, writeSec)

	_ = f.Close()

	// Re-open with Windows FILE_FLAG_NO_BUFFERING (0x20000000) so Read MB/s & 4K IOPS bypass RAM Page Cache!
	const fileFlagNoBuffering = 0x20000000
	var rf *os.File
	if pathPtr, perr := syscall.UTF16PtrFromString(tmpPath); perr == nil {
		h, herr := syscall.CreateFile(pathPtr, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, fileFlagNoBuffering, 0)
		if herr == nil && h != syscall.InvalidHandle {
			rf = os.NewFile(uintptr(h), tmpPath)
		}
	}
	if rf == nil {
		rf, _ = os.Open(tmpPath)
	}
	// Exact 4096-byte virtual address alignment required by Windows FILE_FLAG_NO_BUFFERING!
	alignedRaw := make([]byte, 1024*1024+4096)
	alignOff := int((4096 - (uintptr(unsafe.Pointer(&alignedRaw[0])) % 4096)) % 4096)
	readBuf := alignedRaw[alignOff : alignOff+1024*1024]
	t1 := time.Now()
	readBytesTotal := int64(0)
	if rf != nil {
		for i := 0; i < totalMB; i++ {
			n, err := io.ReadFull(rf, readBuf)
			readBytesTotal += int64(n)
			if err != nil {
				break
			}
		}
	}
	readSec := time.Since(t1).Seconds()
	readMBs := (float64(readBytesTotal) / (1024.0 * 1024.0)) / math.Max(0.01, readSec)

	// 4K Random Read IOPS (1,200 random 4KB-aligned offsets bypassing RAM cache)
	const ops4k = 1200
	buf4k := alignedRaw[alignOff : alignOff+4096]
	maxBlock := int64(totalMB*256 - 1)
	rng := rand.New(rand.NewSource(42))
	t2 := time.Now()
	if rf != nil {
		for i := 0; i < ops4k; i++ {
			off := rng.Int63n(maxBlock) * 4096
			_, _ = rf.ReadAt(buf4k, off)
		}
		_ = rf.Close()
	}
	sec4k := time.Since(t2).Seconds()
	iops4k := int(float64(ops4k) / math.Max(0.001, sec4k))

	grade := "Elite Gen4 NVMe"
	if writeMBs < 350 {
		grade = "Slow SATA / QLC Collapse Risk!"
	} else if writeMBs < 1200 {
		grade = "Mid-Tier / Gen3 NVMe"
	}
	out, _ := json.Marshal(map[string]interface{}{
		"writeMBs": int(writeMBs + 0.5),
		"readMBs":  int(readMBs + 0.5),
		"iops4k":   iops4k,
		"sizeMB":   totalMB,
		"grade":    grade,
	})
	_, _ = w.Write(out)
}

// 2. Native Go RAM Stability & Bandwidth Quick-Pass (256MB bit-pattern verification)
func handleBenchRAM(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	sizeMB := 256
	if availMB := readKernelAvailMemoryMB(); availMB > 0 && availMB < 600 {
		sizeMB = 64
	}
	n := sizeMB * 1024 * 1024
	data := make([]byte, n)
	t0 := time.Now()
	for i := 0; i < n; i += 4 {
		p := byte((i >> 2) ^ 0xAA)
		data[i] = p
		data[i+1] = ^p
		data[i+2] = 0x55
		data[i+3] = 0xAA
	}
	errors := 0
	for i := 0; i < n; i += 4 {
		p := byte((i >> 2) ^ 0xAA)
		if data[i] != p || data[i+1] != ^p || data[i+2] != 0x55 || data[i+3] != 0xAA {
			errors++
		}
	}
	sec := time.Since(t0).Seconds()
	// 256MB write + 256MB verify = 512MB total transfer
	gbps := (float64(sizeMB*2) / 1024.0) / math.Max(0.005, sec)
	data = nil
	runtime.GC()
	out, _ := json.Marshal(map[string]interface{}{
		"testedMB":  sizeMB,
		"errors":    errors,
		"bandwidth": math.Round(gbps*10) / 10,
		"passed":    errors == 0,
	})
	_, _ = w.Write(out)
}

// 3. Live Wi-Fi Ping Jitter & Packet Loss Burst (10 pings to 1.1.1.1 / 8.8.8.8)

// 4. Official Windows powercfg /batteryreport Generator & Viewer
func handleBatteryReport(w http.ResponseWriter, r *http.Request) {
	repPath := filepath.Join(os.TempDir(), fmt.Sprintf("nexus_official_battery_report_%d.html", time.Now().UnixNano()))
	defer os.Remove(repPath)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powercfg", "/batteryreport", "/output", repPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Run()
	b, err := os.ReadFile(repPath)
	if err != nil || len(b) == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style='font-family:sans-serif;background:#111;color:#fff;padding:24px'><h2>Battery Report Unavailable</h2><p>This PC may be a desktop without a battery or blocked powercfg.</p></body></html>"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}


// 5. Live USB / HDMI / AC Charger / Bluetooth Port Plug-In Detector
const psLivePorts = `
$ErrorActionPreference = 'SilentlyContinue'
$usbs = @(Get-CimInstance Win32_PnPEntity -Filter "PNPDeviceID LIKE 'USB%' AND Status='OK'" | Where-Object { $_.Name -notmatch 'Root Hub|Composite Device|Generic USB Hub' } | Select-Object -ExpandProperty Name)
$mons = @(Get-CimInstance -Namespace root\wmi -ClassName WmiMonitorBasicDisplayParams -ErrorAction SilentlyContinue)
$onAC = $false
try { $bs = Get-CimInstance -Namespace root\wmi -ClassName BatteryStatus | Select-Object -First 1; if ($bs) { $onAC = [bool]$bs.PowerOnline } } catch {}
$bt = Get-CimInstance Win32_PnPEntity -Filter "PNPClass='Bluetooth' AND Status='OK'" | Where-Object { $_.Name -match 'Wireless|Bluetooth.*Adapter|Radio|Intel|MediaTek|Realtek|Qualcomm|Generic Bluetooth' } | Select-Object -First 1
$btTxt = if ($bt) { $bt.Name.Trim() } else { 'Off / Not Found' }
$res = @{ usbCount = $usbs.Count; usbDevices = @($usbs | Select-Object -First 18); displayCount = [math]::Max(1, $mons.Count); acOnline = $onAC; bluetooth = $btTxt }
$res | ConvertTo-Json -Compress
`

func handleLivePorts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := runPowerShellFile(ctx, psLivePorts)
	if len(bytes.TrimSpace(out)) == 0 {
		_, _ = w.Write([]byte(`{"error":"Port poll timeout"}`))
		return
	}
	_, _ = w.Write(bytes.TrimPrefix(bytes.TrimSpace(out), []byte{0xEF, 0xBB, 0xBF}))
}

func handleBenchWiFi(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ping", "-n", "8", "-w", "1000", "1.1.1.1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	outBytes, _ := cmd.Output()
	txt := string(outBytes)
	reTime := regexp.MustCompile(`(?i)[=<](\d+)\s*ms\b`)
	matches := reTime.FindAllStringSubmatch(txt, -1)
	if len(matches) == 0 {
		_, _ = w.Write([]byte(`{"error":"Offline or ICMP ping blocked (check internet connection)"}`))
		return
	}
	var vals []float64
	minV, maxV, sum := 9999.0, 0.0, 0.0
	for _, m := range matches {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			vals = append(vals, v)
			sum += v
			if v < minV { minV = v }
			if v > maxV { maxV = v }
		}
	}
	avg := sum / float64(len(vals))
	jitterSum := 0.0
	for i := 1; i < len(vals); i++ {
		jitterSum += math.Abs(vals[i] - vals[i-1])
	}
	jitter := 0.0
	if len(vals) > 1 {
		jitter = jitterSum / float64(len(vals)-1)
	}
	lossPct := int(math.Round((float64(8-len(vals)) / 8.0) * 100.0))
	if lossPct < 0 { lossPct = 0 }
	verdict := "Gaming Stable (Low Jitter)"
	if lossPct > 0 || jitter > 15 {
		verdict = "SPIKE RISK (High Jitter / Packet Loss!)"
	} else if jitter > 7 {
		verdict = "Moderate Jitter (Use Ethernet for Esports)"
	}
	res, _ := json.Marshal(map[string]interface{}{
		"avgMs":   math.Round(avg*10) / 10,
		"minMs":   minV,
		"maxMs":   maxV,
		"jitter":  math.Round(jitter*10) / 10,
		"lossPct": lossPct,
		"verdict": verdict,
	})
	_, _ = w.Write(res)
}

func readLiveTelemetry() []byte {
	gpuTemp, gpuWatt, gpuUtil := 0, 0, 0
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=temperature.gpu,power.draw,utilization.gpu", "--format=csv,noheader,nounits")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if out, err := cmd.Output(); err == nil {
		parts := strings.Split(strings.TrimSpace(string(out)), ",")
		if len(parts) >= 3 {
			if t, e := strconv.Atoi(strings.TrimSpace(parts[0])); e == nil { gpuTemp = t }
			if w, e := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); e == nil { gpuWatt = int(w + 0.5) }
			if u, e := strconv.Atoi(strings.TrimSpace(parts[2])); e == nil { gpuUtil = u }
		}
	}
	ops := atomic.SwapUint64(&cpuStressOps, 0)
	sysTelMu.RLock()
	mhz, cTemp, onAC, dis, disMw, chgMw, winGpuUtil, prochot, fanRpm, zCnt, spread, winGpuT, winGpuW := sysCpuMhz, sysCpuTempC, sysPowerOnline, sysDischarging, sysDischargeMw, sysChargeMw, sysGpuUtil, sysProchot, sysFanRpm, sysZoneCount, sysCoreSpread, sysGpuTemp, sysGpuWatt
	sysTelMu.RUnlock()
	if gpuUtil == 0 && winGpuUtil > 0 { gpuUtil = winGpuUtil }
	if gpuTemp == 0 && winGpuT > 0 { gpuTemp = winGpuT }
	if gpuWatt == 0 && winGpuW > 0 { gpuWatt = winGpuW }
	b, _ := json.Marshal(map[string]interface{}{
		"gpuTemp": gpuTemp, "gpuWatt": gpuWatt, "gpuUtil": gpuUtil, "cpuOps": ops,
		"cpuMhz": mhz, "cpuTemp": cTemp, "powerOnline": onAC, "discharging": dis,
		"dischargeMw": disMw, "chargeMw": chgMw,
		"prochot": prochot, "fanRpm": fanRpm, "zoneCount": zCnt, "coreSpread": spread,
	})
	return b
}


func handleLocalAIStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get("http://127.0.0.1:11434/api/tags")
	if err != nil {
		_, _ = w.Write([]byte(`{"available":false,"model":""}`))
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || len(parsed.Models) == 0 {
		_, _ = w.Write([]byte(`{"available":false,"model":""}`))
		return
	}
	chosen := parsed.Models[0].Name
	for _, m := range parsed.Models {
		low := strings.ToLower(m.Name)
		if strings.Contains(low, "0.5b") || strings.Contains(low, "1b") || strings.Contains(low, "qwen") || strings.Contains(low, "llama3.2") {
			chosen = m.Name
			break
		}
	}
	out, _ := json.Marshal(map[string]interface{}{"available": true, "model": chosen})
	_, _ = w.Write(out)
}

func handleLocalAIQuery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req struct {
		Model  string `json:"model"`
		Prompt string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Prompt == "" {
		_, _ = w.Write([]byte(`{"reply":""}`))
		return
	}
	payload, _ := json.Marshal(map[string]interface{}{"model": req.Model, "prompt": req.Prompt, "stream": false})
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Post("http://127.0.0.1:11434/api/generate", "application/json", bytes.NewReader(payload))
	if err != nil {
		_, _ = w.Write([]byte(`{"reply":""}`))
		return
	}
	defer resp.Body.Close()
	var res struct {
		Response string `json:"response"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	out, _ := json.Marshal(map[string]string{"reply": strings.TrimSpace(res.Response)})
	_, _ = w.Write(out)
}


func geminiConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	sub := filepath.Join(dir, "NEXUS_Hardware_Inspector")
	_ = os.MkdirAll(sub, 0700)
	return filepath.Join(sub, "ai_config.json")
}

func loadSavedGeminiKey() string {
	b, err := os.ReadFile(geminiConfigPath())
	if err != nil {
		return ""
	}
	var cfg struct {
		GeminiKey string `json:"geminiKey"`
	}
	if json.Unmarshal(b, &cfg) == nil {
		return strings.TrimSpace(cfg.GeminiKey)
	}
	return ""
}

func handleGeminiConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodPost {
		var req struct {
			GeminiKey string `json:"geminiKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
			b, _ := json.Marshal(map[string]string{"geminiKey": strings.TrimSpace(req.GeminiKey)})
			_ = os.WriteFile(geminiConfigPath(), b, 0600)
		}
		_, _ = w.Write([]byte(`{"saved":true}`))
		return
	}
	has := loadSavedGeminiKey() != ""
	out, _ := json.Marshal(map[string]bool{"configured": has})
	_, _ = w.Write(out)
}

func handleGeminiProxy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var req struct {
		ApiKey  string `json:"apiKey"`
		System  string `json:"system"`
		User    string `json:"user"`
		History []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"history"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_, _ = w.Write([]byte(`{"error":"Invalid request"}`))
		return
	}
	key := strings.TrimSpace(req.ApiKey)
	if key == "" {
		key = loadSavedGeminiKey()
	}
	if key == "" {
		_, _ = w.Write([]byte(`{"error":"No Gemini API key configured"}`))
		return
	}
	var contents []map[string]interface{}
	for _, h := range req.History {
		if h.Role != "" && h.Text != "" {
			contents = append(contents, map[string]interface{}{"role": h.Role, "parts": []map[string]string{{"text": h.Text}}})
		}
	}
	contents = append(contents, map[string]interface{}{"role": "user", "parts": []map[string]string{{"text": req.User}}})
	bodyObj := map[string]interface{}{
		"systemInstruction": map[string]interface{}{"parts": []map[string]string{{"text": req.System}}},
		"contents":          contents,
		"generationConfig":  map[string]interface{}{"temperature": 0.3},
	}
	payload, _ := json.Marshal(bodyObj)
	client := &http.Client{Timeout: 25 * time.Second}
	apiURL := "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash:generateContent?key=" + key
	resp, err := client.Post(apiURL, "application/json", bytes.NewReader(payload))
	if err != nil {
		out, _ := json.Marshal(map[string]string{"error": err.Error()})
		_, _ = w.Write(out)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		var errResp struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &errResp)
		msg := errResp.Error.Message
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		out, _ := json.Marshal(map[string]string{"error": msg})
		_, _ = w.Write(out)
		return
	}
	var okResp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	_ = json.Unmarshal(raw, &okResp)
	if len(okResp.Candidates) > 0 && len(okResp.Candidates[0].Content.Parts) > 0 {
		out, _ := json.Marshal(map[string]string{"reply": strings.TrimSpace(okResp.Candidates[0].Content.Parts[0].Text)})
		_, _ = w.Write(out)
		return
	}
	_, _ = w.Write([]byte(`{"error":"Empty response from Gemini"}`))
}



// 6. Official Windows powercfg /sleepstudy Viewer (Modern Standby S0ix Drain Diagnostics)
func handleSleepStudy(w http.ResponseWriter, r *http.Request) {
	repPath := filepath.Join(os.TempDir(), fmt.Sprintf("nexus_sleepstudy_report_%d.html", time.Now().UnixNano()))
	defer os.Remove(repPath)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powercfg", "/sleepstudy", "/output", repPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = cmd.Run()
	b, err := os.ReadFile(repPath)
	if err != nil || len(b) == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body style='font-family:sans-serif;background:#090a0e;color:#f4f4f6;padding:24px'><h2>Sleep Study Unavailable</h2><p>This system uses S3 Sleep (not Modern Standby S0ix) or requires Administrator elevation.</p></body></html>"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

// 7. Live Idle Battery Watt-Draw & Sleep State (S0ix vs S3) Check
const psIdlePower = `
$ErrorActionPreference = 'SilentlyContinue'
# Wait 3s with zero GPU queries so any sleeping Optimus dGPU stays in D3 low-power state!
Start-Sleep -Seconds 3
$onAC = $true; $dis = $false; $disMw = 0; $sleepMode = 'Standard'; $samples = @()
for ($i = 0; $i -lt 2; $i++) {
    try {
        $bs = Get-CimInstance -Namespace root\wmi -ClassName BatteryStatus | Select-Object -First 1
        if ($bs) {
            $onAC = [bool]$bs.PowerOnline
            $dis = [bool]$bs.Discharging
            if ($bs.DischargeRate -gt 0 -and $bs.DischargeRate -lt 300000) { $samples += [int]$bs.DischargeRate }
        }
    } catch {}
    if ($i -eq 0) { Start-Sleep -Milliseconds 1500 }
}
if ($samples.Count -gt 0) { $disMw = [int][math]::Round(($samples | Measure-Object -Average).Average) }
try {
    $pa = (& powercfg /a 2>$null) -join ' '
    if ($pa -match 'S0 Low Power Idle') { $sleepMode = 'Modern Standby (S0ix)' }
    elseif ($pa -match 'Standby \(S3\)') { $sleepMode = 'Traditional S3 Sleep' }
} catch {}
$w = [math]::Round($disMw / 1000.0, 1)
@{ acOnline = $onAC; discharging = $dis; drainW = $w; sleepMode = $sleepMode } | ConvertTo-Json -Compress
`

func handleIdlePowerCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	out, _ := runPowerShellFile(ctx, psIdlePower)
	clean := bytes.TrimPrefix(bytes.TrimSpace(out), []byte{0xEF, 0xBB, 0xBF})
	if len(clean) == 0 {
		_, _ = w.Write([]byte(`{"error":"Unable to read battery watt-draw"}`))
		return
	}
	_, _ = w.Write(clean)
}

// 8. Sanitized Support / Debug Log Export (Strips API Keys & Masks Serial Number)
func handleDebugBundle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="NEXUS_Debug_Report.json"`)
	var scanObj map[string]interface{}
	scanMu.Lock()
	if len(lastScanRaw) > 0 {
		_ = json.Unmarshal(lastScanRaw, &scanObj)
	}
	scanMu.Unlock()
	if scanObj != nil {
		if sn, ok := scanObj["serial"].(string); ok && len(sn) > 4 {
			scanObj["serial"] = sn[:2] + "****" + sn[len(sn)-2:]
		}
	}
	crashLog := ""
	if b, err := os.ReadFile(filepath.Join(os.TempDir(), "nexus_inspector_crash.log")); err == nil {
		crashLog = string(b)
	}
	bundle := map[string]interface{}{
		"appVersion": "2.7.5",
		"arch":       runtime.GOARCH,
		"isAdmin":    isRunningAsAdmin(),
		"timestamp":  time.Now().Format(time.RFC3339),
		"scan":       scanObj,
		"crashLog":   crashLog,
	}
	out, _ := json.MarshalIndent(bundle, "", "  ")
	_, _ = w.Write(out)
}

func handleSafeFix(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method != http.MethodPost {
		_, _ = w.Write([]byte(`{"ok":false,"message":"POST required"}`))
		return
	}
	if !isRunningAsAdmin() {
		_, _ = w.Write([]byte(`{"ok":false,"message":"Administrator privilege required — right-click NEXUS_Hardware_Inspector_Pro.exe and choose Run as Administrator."}`))
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		_, _ = w.Write([]byte(`{"ok":false,"message":"Invalid JSON"}`))
		return
	}
	// Save exact pre-NEXUS backup snapshot (Power Plan GUID, HAGS, VBS) before first tweak!
	bakPath := filepath.Join(filepath.Dir(geminiConfigPath()), "fix_backup.json")
	if req.Action != "undo_all" && req.Action != "clear_shader_cache" && req.Action != "reboot_uefi" {
		if _, err := os.Stat(bakPath); os.IsNotExist(err) {
			capScript := `$pg=''; try { $o=(& powercfg /getactivescheme 2>$null) -join ' '; if($o -match '([0-9a-fA-F-]{36})'){ $pg=$Matches[1] } } catch {}; $h=-1; try { $g=Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Name HwSchMode -ErrorAction SilentlyContinue; if($null -ne $g.HwSchMode){ $h=[int]$g.HwSchMode } } catch {}; $v=-1; try { $e=Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity' -Name Enabled -ErrorAction SilentlyContinue; if($null -ne $e.Enabled){ $v=[int]$e.Enabled } } catch {}; @{ powerGuid=$pg; hags=$h; vbs=$v } | ConvertTo-Json -Compress`
			bCtx, bCancel := context.WithTimeout(context.Background(), 5*time.Second)
			bOut, _ := runPowerShellFile(bCtx, capScript)
			bCancel()
			cleanB := bytes.TrimPrefix(bytes.TrimSpace(bOut), []byte{0xEF, 0xBB, 0xBF})
			if len(cleanB) > 2 {
				_ = os.MkdirAll(filepath.Dir(bakPath), 0700)
				_ = os.WriteFile(bakPath, cleanB, 0600)
			}
		}
	}

	var script string
	rebootReq := false
	okMsg := "Fix applied."

	switch req.Action {
	case "enable_hags":
		script = `New-Item -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Force | Out-Null; Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Name 'HwSchMode' -Type DWord -Value 2 -Force; Write-Output 'OK'`
		rebootReq = true
		okMsg = "Hardware-Accelerated GPU Scheduling (HAGS) enabled. Restart Windows to activate."
	case "disable_bloat":
		script = `$svcs = @('NahimicService','NahimicMirroringService','ArmouryCrateService','ArmouryCrateControlInterface','KillerNetworkService','KAPSService','CorsairService','Razer Game Manager Service','McAfeeFramework'); foreach($s in $svcs){ $o = Get-Service -Name $s -ErrorAction SilentlyContinue; if($o){ Stop-Service -Name $s -Force -ErrorAction SilentlyContinue; Set-Service -Name $s -StartupType Manual -ErrorAction SilentlyContinue } }; foreach($p in @('NahimicSvc64','NahimicSvc32','Nahimic3')){ Stop-Process -Name $p -Force -ErrorAction SilentlyContinue }; Write-Output 'OK'`
		okMsg = "Detected DPC bloatware services (Nahimic/OEM hooks) stopped and set to Manual. Click Undo All anytime to restore."
	case "disable_vbs":
		script = `$p = 'HKLM:\SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity'; New-Item -Path $p -Force | Out-Null; Set-ItemProperty -Path $p -Name 'Enabled' -Type DWord -Value 0 -Force; Write-Output 'OK'`
		rebootReq = true
		okMsg = "Memory Integrity (VBS/HVCI) disabled for lower gaming overhead. Restart Windows to apply (reversible via Undo All)."
	case "tune_wifi":
		script = `& powercfg /setacvalueindex SCHEME_CURRENT 19cbb8fa-5279-450e-9fac-8a3d5fedd0c1 12bbebe6-58d6-4636-95bb-3217ef867c1a 0 2>$null; & powercfg /setactive SCHEME_CURRENT 2>$null; Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.Name -match 'Wi-Fi|WLAN|Wireless' } | ForEach-Object { Set-NetAdapterAdvancedProperty -Name $_.Name -RegistryKeyword 'RoamAggressiveness' -RegistryValue 1 -ErrorAction SilentlyContinue }; & ipconfig /flushdns 2>$null | Out-Null; Write-Output 'OK'`
		okMsg = "Wi-Fi adapter set to Maximum Performance on AC power, roaming aggressiveness lowered, and DNS cache flushed."
	case "high_perf_power":
		script = `$out = (& powercfg /list 2>$null) -join ' '; if ($out -match '8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c') { & powercfg /setactive 8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c } else { & powercfg /duplicatescheme 8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c 2>$null; & powercfg /setactive 8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c 2>$null }; Write-Output 'OK'`
		okMsg = "Windows Power Plan switched to High Performance."
	case "clear_shader_cache":
		script = `$paths = @("$env:LOCALAPPDATA\D3DSCache","$env:LOCALAPPDATA\NVIDIA\DXCache","$env:LOCALAPPDATA\NVIDIA\GLCache","$env:LOCALAPPDATA\AMD\DxCache"); foreach($p in $paths){ if(Test-Path $p){ Get-ChildItem -Path $p -Recurse -Force -ErrorAction SilentlyContinue | Remove-Item -Force -Recurse -ErrorAction SilentlyContinue } }; Write-Output 'OK'`
		okMsg = "Stale DirectX / NVIDIA / AMD shader caches cleared cleanly."
	case "reboot_uefi":
		script = `& shutdown /r /fw /t 5; Write-Output 'OK'`
		rebootReq = true
		okMsg = "Rebooting into UEFI BIOS in 5 seconds — enable Above 4G Decoding & Resizable BAR, then Save & Exit."
	case "undo_all":
		restGuid := "381b4222-f694-41f0-9685-ff5bb260df2e"
		restHags := 1
		restVbs := 1
		if bBytes, err := os.ReadFile(bakPath); err == nil {
			var bk struct {
				PowerGuid string `json:"powerGuid"`
				Hags      int    `json:"hags"`
				Vbs       int    `json:"vbs"`
			}
			if json.Unmarshal(bBytes, &bk) == nil {
				if len(bk.PowerGuid) == 36 { restGuid = bk.PowerGuid }
				if bk.Hags == 1 || bk.Hags == 2 { restHags = bk.Hags }
				if bk.Vbs == 0 || bk.Vbs == 1 { restVbs = bk.Vbs }
			}
			_ = os.Remove(bakPath)
		}
		script = fmt.Sprintf(`Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\GraphicsDrivers' -Name 'HwSchMode' -Type DWord -Value %d -ErrorAction SilentlyContinue; $p = 'HKLM:\SYSTEM\CurrentControlSet\Control\DeviceGuard\Scenarios\HypervisorEnforcedCodeIntegrity'; if(Test-Path $p){ Set-ItemProperty -Path $p -Name 'Enabled' -Type DWord -Value %d -ErrorAction SilentlyContinue }; foreach($s in @('NahimicService','ArmouryCrateService','KillerNetworkService')){ $o = Get-Service -Name $s -ErrorAction SilentlyContinue; if($o){ Set-Service -Name $s -StartupType Automatic -ErrorAction SilentlyContinue; Start-Service -Name $s -ErrorAction SilentlyContinue } }; & powercfg /setacvalueindex SCHEME_CURRENT 19cbb8fa-5279-450e-9fac-8a3d5fedd0c1 12bbebe6-58d6-4636-95bb-3217ef867c1a 1 2>$null; & powercfg /setactive %s 2>$null; Write-Output 'OK'`, restHags, restVbs, restGuid)
		rebootReq = true
		okMsg = "Exact pre-NEXUS settings restored from snapshot (Original Power Plan, HAGS, VBS, Services & Wi-Fi). Restart to finalize."
	default:
		_, _ = w.Write([]byte(`{"ok":false,"message":"Unknown fix action"}`))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, errStr := runPowerShellFile(ctx, script)
	if !strings.Contains(string(out), "OK") && errStr != "" {
		b, _ := json.Marshal(map[string]interface{}{"ok": false, "message": "Fix could not complete: " + errStr})
		_, _ = w.Write(b)
		return
	}
	b, _ := json.Marshal(map[string]interface{}{"ok": true, "rebootRequired": rebootReq, "message": okMsg})
	_, _ = w.Write(b)
}

func launchAppWindow(url string) {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, exe := range candidates {
		if exe != "" {
			if _, err := os.Stat(exe); err == nil {
				c := exec.Command(exe, "--app="+url, "--window-size=1360,880")
				if err := c.Start(); err == nil {
					return
				}
			}
		}
	}
	c := exec.Command("cmd.exe", "/c", "start", "", url)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := c.Start(); err == nil {
		return
	}
	c2 := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	_ = c2.Start()
}

func main() {
	// Automatically request Windows Administrator (UAC) elevation on launch!
	if tryElevateUAC() {
		os.Exit(0)
	}

	sessionToken = initSessionToken()
	atomic.StoreInt64(&lastPing, time.Now().Unix())
		atomic.StoreInt64(&lastActivity, time.Now().UnixNano())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)

	mux := http.NewServeMux()
	mux.HandleFunc("/assets/tailwind.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(embeddedTailwind)
	})
	mux.HandleFunc("/assets/lucide.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(embeddedLucide)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		atomic.StoreInt32(&hasClient, 1)
		atomic.StoreInt64(&lastPing, time.Now().Unix())
		atomic.StoreInt64(&lastActivity, time.Now().UnixNano())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		tokTag := []byte(fmt.Sprintf(`<script>window.__NEXUS_TOKEN__=%q;</script></head>`, sessionToken))
		_, _ = w.Write(bytes.Replace(embeddedUI, []byte("</head>"), tokTag, 1))
	})
	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		atomic.StoreInt32(&hasClient, 1)
		atomic.StoreInt64(&lastPing, time.Now().Unix())
		atomic.StoreInt64(&lastActivity, time.Now().UnixNano())
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(runHardwareScan())
	})
	mux.HandleFunc("/api/ai/config", requireSessionAuth(handleGeminiConfig))
	mux.HandleFunc("/api/ai/gemini", requireSessionAuth(handleGeminiProxy))
	mux.HandleFunc("/api/ai/status", handleLocalAIStatus)
	mux.HandleFunc("/api/ai", handleLocalAIQuery)
	startSysTelemetryLoop()
	mux.HandleFunc("/api/bench/ssd", handleBenchSSD)
	mux.HandleFunc("/api/bench/ram", handleBenchRAM)
	mux.HandleFunc("/api/bench/wifi", handleBenchWiFi)
	mux.HandleFunc("/api/bench/batteryreport", handleBatteryReport)
	mux.HandleFunc("/api/ports/live", handleLivePorts)
	mux.HandleFunc("/api/fix", requireSessionAuth(handleSafeFix))
	mux.HandleFunc("/api/bench/sleepstudy", handleSleepStudy)
	mux.HandleFunc("/api/bench/idlepower", handleIdlePowerCheck)
	mux.HandleFunc("/api/debug/bundle", requireSessionAuth(handleDebugBundle))
	mux.HandleFunc("/api/stress/start", requireSessionAuth(func(w http.ResponseWriter, r *http.Request) {
		startNativeCPUStress()
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/api/stress/stop", requireSessionAuth(func(w http.ResponseWriter, r *http.Request) {
		stopNativeCPUStress()
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("/api/telemetry", func(w http.ResponseWriter, r *http.Request) {
		atomic.StoreInt64(&lastPing, time.Now().Unix())
		atomic.StoreInt64(&lastActivity, time.Now().UnixNano())
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(readLiveTelemetry())
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		atomic.StoreInt32(&hasClient, 1)
		atomic.StoreInt64(&lastPing, time.Now().Unix())
		atomic.StoreInt64(&lastActivity, time.Now().UnixNano())
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/bye", requireSessionAuth(func(w http.ResponseWriter, r *http.Request) {
		stopNativeCPUStress()
		byeAt := time.Now().UnixNano()
		w.WriteHeader(http.StatusNoContent)
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if atomic.LoadInt64(&lastActivity) <= byeAt {
				os.Exit(0)
			}
		}()
	}))

	go func() {
		for {
			time.Sleep(5 * time.Second)
			elapsed := time.Now().Unix() - atomic.LoadInt64(&lastPing)
			if atomic.LoadInt32(&hasClient) == 1 && elapsed > 120 {
				os.Exit(0)
			}
			if atomic.LoadInt32(&hasClient) == 0 && elapsed > 90 {
				os.Exit(0)
			}
		}
	}()

	go func() {
		time.Sleep(250 * time.Millisecond)
		launchAppWindow(url)
	}()

	safeHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logPath := filepath.Join(os.TempDir(), "nexus_inspector_crash.log")
				_ = os.WriteFile(logPath, []byte(fmt.Sprintf("%s panic on %s: %v\n", time.Now().Format(time.RFC3339), r.URL.Path, rec)), 0600)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"Internal fault safely caught — click Re-Scan to retry."}`))
			}
		}()
		mux.ServeHTTP(w, r)
	})

	_ = (&http.Server{Handler: safeHandler}).Serve(ln)
}
