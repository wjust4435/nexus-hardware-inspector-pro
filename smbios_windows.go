// SPDX-License-Identifier: GPL-3.0-or-later
// NEXUS Hardware Inspector Pro — https://www.gnu.org/licenses/gpl-3.0.en.html

//go:build windows

package main

import (
	"encoding/binary"
	"math"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemFirmware    = kernel32.NewProc("GetSystemFirmwareTable")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	shell32                  = syscall.NewLazyDLL("shell32.dll")
	procIsUserAnAdmin        = shell32.NewProc("IsUserAnAdmin")
	procShellExecuteW        = shell32.NewProc("ShellExecuteW")
	user32                   = syscall.NewLazyDLL("user32.dll")
	procEnumDisplaySettingsW = user32.NewProc("EnumDisplaySettingsW")
)

type memoryStatusEx struct {
	dwLength                uint32
	dwMemoryLoad            uint32
	ullTotalPhys            uint64
	ullAvailPhys            uint64
	ullTotalPageFile        uint64
	ullAvailPageFile        uint64
	ullTotalVirtual         uint64
	ullAvailVirtual         uint64
	ullAvailExtendedVirtual uint64
}

func readKernelMemoryGB() int {
	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	ret, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if ret == 0 || ms.ullTotalPhys == 0 {
		return 0
	}
	return int(math.Round(float64(ms.ullTotalPhys) / (1024.0 * 1024.0 * 1024.0)))
}

func readKernelAvailMemoryMB() uint64 {
	var ms memoryStatusEx
	ms.dwLength = uint32(unsafe.Sizeof(ms))
	ret, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if ret == 0 {
		return 0
	}
	return ms.ullAvailPhys / (1024 * 1024)
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func readKernelPowerStatus() (acOnline bool, hasBattery bool, pct int) {
	var ps systemPowerStatus
	ret, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps)))
	if ret == 0 {
		return false, false, 0
	}
	acOnline = (ps.ACLineStatus == 1)
	hasBattery = (ps.BatteryFlag != 128 && ps.BatteryFlag != 255)
	if ps.BatteryLifePercent <= 100 {
		pct = int(ps.BatteryLifePercent)
	}
	return acOnline, hasBattery, pct
}

func isRunningAsAdmin() bool {
	ret, _, _ := procIsUserAnAdmin.Call()
	return ret != 0
}

func tryElevateUAC() bool {
	if isRunningAsAdmin() {
		return false
	}
	for _, arg := range os.Args[1:] {
		if arg == "--no-elevate" {
			return false
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	params, _ := syscall.UTF16PtrFromString("--no-elevate")
	ret, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(params)), 0, 1)
	return ret > 32
}

type SMBIOSInfo struct {
	Vendor      string
	Version     string
	Date        string
	SysMfg      string
	SysProd     string
	Serial      string
	Board       string
	RAMTotalGB  int
	RAMSticks   int
	RAMSlots    int
	RAMSpeedMHz int
	RAMType     string
}

func readDirectSMBIOS() SMBIOSInfo {
	info := SMBIOSInfo{}
	const sigRSMB = 0x52534D42 // 'RSMB'
	size, _, _ := procGetSystemFirmware.Call(sigRSMB, 0, 0, 0)
	if size <= 8 || size > 4*1024*1024 {
		return info
	}
	buf := make([]byte, size)
	n, _, _ := procGetSystemFirmware.Call(sigRSMB, 0, uintptr(unsafe.Pointer(&buf[0])), size)
	if n <= 8 {
		return info
	}
	data := buf[8:n]
	i := 0
	totalRamMB := 0
	for i+4 <= len(data) {
		typ := data[i]
		length := int(data[i+1])
		if length < 4 || i+length > len(data) {
			break
		}
		formatted := data[i : i+length]
		strStart := i + length
		var strs []string
		j := strStart
		for j < len(data) {
			if data[j] == 0 {
				if j == strStart {
					j += 2
				} else {
					j++
				}
				break
			}
			k := j
			for k < len(data) && data[k] != 0 {
				k++
			}
			strs = append(strs, strings.TrimSpace(string(data[j:k])))
			j = k + 1
			if j < len(data) && data[j] == 0 {
				j++
				break
			}
		}
		getStr := func(idx byte) string {
			if idx == 0 || int(idx) > len(strs) {
				return ""
			}
			return strs[idx-1]
		}
		switch typ {
		case 0: // BIOS Information
			if length >= 9 {
				info.Vendor = getStr(formatted[4])
				info.Version = getStr(formatted[5])
				info.Date = getStr(formatted[8])
			}
		case 1: // System Information
			if length >= 8 {
				info.SysMfg = getStr(formatted[4])
				info.SysProd = getStr(formatted[5])
				info.Serial = getStr(formatted[7])
			}
		case 2: // Baseboard (Motherboard)
			if length >= 6 {
				info.Board = strings.TrimSpace(getStr(formatted[4]) + " " + getStr(formatted[5]))
			}
		case 17: // Physical Memory Device (Direct BIOS RAM Verification!)
			if length >= 0x17 {
				info.RAMSlots++
				rawSize := binary.LittleEndian.Uint16(formatted[0x0C:0x0E])
				sizeMB := 0
				if rawSize == 0x7FFF && length >= 0x20 {
					sizeMB = int(binary.LittleEndian.Uint32(formatted[0x1C:0x20]))
				} else if rawSize != 0 && rawSize != 0xFFFF {
					if (rawSize & 0x8000) == 0 {
						sizeMB = int(rawSize)
					} else {
						sizeMB = int(rawSize&0x7FFF) / 1024
					}
				}
				if sizeMB > 0 {
					info.RAMSticks++
					totalRamMB += sizeMB
					if info.RAMType == "" && length > 0x12 {
						switch formatted[0x12] {
						case 0x22:
							info.RAMType = "DDR5"
						case 0x23:
							info.RAMType = "LPDDR5"
						case 0x1A:
							info.RAMType = "DDR4"
						case 0x1E:
							info.RAMType = "LPDDR4"
						case 0x18:
							info.RAMType = "DDR3"
						}
					}
					if info.RAMSpeedMHz == 0 {
						if length >= 0x22 {
							cfgSpd := int(binary.LittleEndian.Uint16(formatted[0x20:0x22]))
							if cfgSpd > 0 && cfgSpd < 20000 {
								info.RAMSpeedMHz = cfgSpd
							}
						}
						if info.RAMSpeedMHz == 0 && length >= 0x17 {
							spd := int(binary.LittleEndian.Uint16(formatted[0x15:0x17]))
							if spd > 0 && spd < 20000 {
								info.RAMSpeedMHz = spd
							}
						}
					}
				}
			}
		}
		if typ == 127 {
			break
		}
		i = j
	}
	if totalRamMB > 0 {
		info.RAMTotalGB = int(math.Round(float64(totalRamMB) / 1024.0))
	}
	return info
}

type devModeW struct {
	dmDeviceName       [32]uint16
	dmSpecVersion      uint16
	dmDriverVersion    uint16
	dmSize             uint16
	dmDriverExtra      uint16
	dmFields           uint32
	dmPositionX        int32
	dmPositionY        int32
	dmDisplayOrient    uint32
	dmDisplayFixedOut  uint32
	dmColor            int16
	dmDuplex           int16
	dmYResolution      int16
	dmTTOption         int16
	dmCollate          int16
	dmFormName         [32]uint16
	dmLogPixels        uint16
	dmBitsPerPel       uint32
	dmPelsWidth        uint32
	dmPelsHeight       uint32
	dmDisplayFlags     uint32
	dmDisplayFrequency uint32
	dmICMMethod        uint32
	dmICMIntent        uint32
	dmMediaType        uint32
	dmDitherType       uint32
	dmReserved1        uint32
	dmReserved2        uint32
	dmPanningWidth     uint32
	dmPanningHeight    uint32
}

// readNativeDisplayMode calls user32.dll!EnumDisplaySettingsW(NULL, ENUM_CURRENT_SETTINGS)
// so Optimus dual-GPU laptops ALWAYS report their true active resolution & Hz!
func readNativeDisplayMode() (width int, height int, hz int) {
	var dm devModeW
	dm.dmSize = uint16(unsafe.Sizeof(dm))
	const enumCurrentSettings = ^uintptr(0) // 0xFFFFFFFF
	ret, _, _ := procEnumDisplaySettingsW.Call(0, enumCurrentSettings, uintptr(unsafe.Pointer(&dm)))
	if ret == 0 {
		return 0, 0, 0
	}
	return int(dm.dmPelsWidth), int(dm.dmPelsHeight), int(dm.dmDisplayFrequency)
}
