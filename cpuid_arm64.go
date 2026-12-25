// SPDX-License-Identifier: GPL-3.0-or-later
// NEXUS Hardware Inspector Pro — https://www.gnu.org/licenses/gpl-3.0.en.html

//go:build arm64

package main

import "strings"

func readHardwareCPUIDBrand() string {
	name := readRegistryValue(`HKLM\HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	return strings.Join(strings.Fields(name), " ")
}
