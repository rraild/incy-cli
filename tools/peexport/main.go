// peexport dumps the export table of a Windows PE (DLL/EXE):
//
//	go run ./tools/peexport path/to/file.dll            # name → RVA table
//	go run ./tools/peexport path/to/file.dll name...    # + disasm thunks
//
// Used to verify incycore.dll's name→RVA mapping (the app's JNA bindings
// suggested IncycoreVersion lands inside IncycorePingProxy's code).
package main

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: peexport <file.dll> [name ...]")
		os.Exit(2)
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()

	pef, err := pe.NewFile(f)
	if err != nil {
		panic(err)
	}
	defer pef.Close()

	sec, ok := pef.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		panic("not PE32+")
	}
	expDir := sec.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
	if expDir.Size == 0 {
		fmt.Println("no export directory")
		return
	}

	rva2off := func(rva uint32) uint32 {
		for _, s := range pef.Sections {
			vrva := s.VirtualAddress
			vsize := s.VirtualSize
			if rva >= vrva && rva < vrva+vsize {
				return rva - vrva + uint32(s.Offset)
			}
		}
		return 0
	}

	readU32 := func(rva uint32) uint32 {
		var b [4]byte
		f.ReadAt(b[:], int64(rva2off(rva)))
		return binary.LittleEndian.Uint32(b[:])
	}
	readU16 := func(rva uint32) uint16 {
		var b [2]byte
		f.ReadAt(b[:], int64(rva2off(rva)))
		return binary.LittleEndian.Uint16(b[:])
	}
	readName := func(nameRVA uint32) string {
		off := rva2off(nameRVA)
		var b [256]byte
		f.ReadAt(b[:], int64(off))
		for i := 0; i < len(b); i++ {
			if b[i] == 0 {
				return string(b[:i])
			}
		}
		return "?"
	}

	expRVA := expDir.VirtualAddress
	numFuncs := readU32(expRVA + 20)
	numNames := readU32(expRVA + 24)
	addrFuncs := readU32(expRVA + 28)
	addrNames := readU32(expRVA + 32)
	addrOrds := readU32(expRVA + 36)

	type exp struct {
		name string
		rva  uint32
		ord  uint16
		fwd  string
	}
	byName := make([]exp, 0, numNames)
	used := map[uint16]bool{}
	for i := uint32(0); i < numNames; i++ {
		nameRVA := readU32(addrNames + i*4)
		ord := readU16(addrOrds + i*2)
		fnRVA := readU32(addrFuncs + uint32(ord)*4)
		e := exp{name: readName(nameRVA), rva: fnRVA, ord: ord}
		// Forwarded name?
		if fnRVA >= expRVA && fnRVA < expRVA+expDir.Size {
			e.fwd = readName(fnRVA)
		}
		used[ord] = true
		byName = append(byName, e)
	}

	fmt.Printf("exports: %d funcs, %d named, base ordinal\n", numFuncs, numNames)
	for i := range byName {
		e := byName[i]
		mark := "    "
		for j := range byName {
			if j != i && byName[j].rva == e.rva {
				mark = "DUP!"
				break
			}
		}
		fwd := ""
		if e.fwd != "" {
			fwd = "  -> " + e.fwd
		}
		fmt.Printf("  %-34s ord=%-4d rva=0x%08x %s%s\n", e.name, e.ord, e.rva, mark, fwd)
	}
	// Anonymous (unnamed) entries.
	fmt.Println("-- unnamed --")
	for o := uint32(0); o < numFuncs; o++ {
		if !used[uint16(o)] {
			rva := readU32(addrFuncs + o*4)
			if rva != 0 {
				fmt.Printf("  ord=%d rva=0x%08x\n", o, rva)
			}
		}
	}

	// Disassembly mode: show the first bytes of each named export and
	// the rel32 targets of E8 (call) / E9 (jmp) instructions found there.
	for _, name := range os.Args[2:] {
		found := false
		for _, e := range byName {
			if e.name == name {
				found = true
				fmt.Printf("\n== thunk %s @ rva 0x%08x ==\n", name, e.rva)
				dumpThunk(f, rva2off, e.rva, uint64(sec.ImageBase))
			}
		}
		if !found {
			fmt.Printf("\n== %s: not found ==\n", name)
		}
	}
}

// dumpThunk prints the first bytes at an RVA, resolves the rel32 call/jmp
// targets and the G1 function-pointer global (mov rcx, [rip+disp]) that the
// cgo wrappers load before asmcgocall.
func dumpThunk(f *os.File, rva2off func(uint32) uint32, rva uint32, imageBase uint64) {
	buf := make([]byte, 192)
	f.ReadAt(buf, int64(rva2off(rva)))
	for i := 0; i < 112; i += 16 {
		end := i + 16
		if end > len(buf) {
			end = len(buf)
		}
		fmt.Printf("  %08x  ", rva+uint32(i))
		for _, b := range buf[i:end] {
			fmt.Printf("%02x ", b)
		}
		fmt.Println()
	}
	for i := 0; i+5 <= len(buf); i++ {
		if buf[i] == 0xE8 || buf[i] == 0xE9 {
			rel := int32(binary.LittleEndian.Uint32(buf[i+1 : i+5]))
			target := rva + uint32(i) + 5 + uint32(int32(rel))
			op := "call"
			if buf[i] == 0xE9 {
				op = "jmp "
			}
			if target > rva-0x100000 && target < rva+0x2000000 {
				fmt.Printf("  %08x  %s 0x%08x\n", rva+uint32(i), op, target)
			}
		}
		// mov r64, [rip+disp32]  →  REX.W 8B /r with mod=00, rm=101
		if i+7 <= len(buf) && buf[i] == 0x48 && buf[i+1] == 0x8B && buf[i+2]&0xC7 == 0x05 {
			disp := int32(binary.LittleEndian.Uint32(buf[i+3 : i+7]))
			gRva := uint32(int64(rva) + int64(i) + 7 + int64(disp))
			var q [8]byte
			f.ReadAt(q[:], int64(rva2off(gRva)))
			fnptr := binary.LittleEndian.Uint64(q[:])
			fmt.Printf("  %08x  gptr [0x%08x] = 0x%016x  (impl rva 0x%08x)\n",
				rva+uint32(i), gRva, fnptr, fnptr-imageBase)
		}
	}
}
