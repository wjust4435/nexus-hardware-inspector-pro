// SPDX-License-Identifier: GPL-3.0-or-later
// NEXUS Hardware Inspector Pro — https://www.gnu.org/licenses/gpl-3.0.en.html

//go:build amd64

package main

import (
	"encoding/binary"
	"strings"
)

func cpuidRaw(eaxArg, ecxArg uint32) (eax, ebx, ecx, edx uint32)

func readHardwareCPUIDBrand() string {
	maxExt, _, _, _ := cpuidRaw(0x80000000, 0)
	if maxExt < 0x80000004 {
		return ""
	}
	var buf [48]byte
	for i := uint32(0); i < 3; i++ {
		a, b, c, d := cpuidRaw(0x80000002+i, 0)
		binary.LittleEndian.PutUint32(buf[i*16+0:], a)
		binary.LittleEndian.PutUint32(buf[i*16+4:], b)
		binary.LittleEndian.PutUint32(buf[i*16+8:], c)
		binary.LittleEndian.PutUint32(buf[i*16+12:], d)
	}
	s := strings.TrimRight(string(buf[:]), "\x00 ")
	return strings.Join(strings.Fields(s), " ")
}
