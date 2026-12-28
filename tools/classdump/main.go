// classdump inspects a Java .class file: method tables and (with -disasm)
// bytecode disassembly. Used to recover the native incycore API signatures
// and the app's call sequence from the JNA binding classes.
//
//	classdump <file.class>                 # method table
//	classdump -disasm <file.class> [filt]  # disassemble all methods (or those
//	                                       # whose name contains filt)
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	disasm := false
	dumpCP := false
	var pos []string
	for _, a := range os.Args[1:] {
		switch a {
		case "-disasm", "--code":
			disasm = true
		case "-cp":
			dumpCP = true
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < 1 {
		fmt.Fprintln(os.Stderr, "usage: classdump [-disasm|-cp] <file.class> [method-filter]")
		os.Exit(2)
	}
	cf, err := openClass(pos[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "classdump:", err)
		os.Exit(1)
	}

	if dumpCP {
		for i, e := range cf.cp {
			if i == 0 || e.tag == 0 {
				continue
			}
			extra := ""
			switch e.tag {
			case 1:
				extra = e.s
			case 7, 8:
				extra = "-> " + cf.className(int(e.a))
			case 9, 10, 11, 17, 18:
				extra = cf.className(int(e.a)) + " " + cf.refString(int(e.b))
			case 12:
				extra = cf.natString(i)
			case 3:
				extra = fmt.Sprintf("%d", e.n)
			case 4:
				extra = fmt.Sprintf("%g", float64(e.n))
			case 5:
				extra = fmt.Sprintf("%dL", uint64(e.n))
			case 6:
				extra = fmt.Sprintf("%g", e.f)
			case 15:
				extra = fmt.Sprintf("h %d -> %d", e.a>>8, e.a&0xff)
			case 16, 19, 20:
				extra = "-> " + cf.className(int(e.a))
			}
			fmt.Printf("#%3d tag=%2d  %s\n", i, e.tag, extra)
		}
		return
	}

	if !disasm {
		for _, m := range cf.methods {
			fmt.Printf("%-44s %s\n", m.name, m.desc)
		}
		return
	}

	filter := ""
	if len(pos) > 1 {
		filter = pos[1]
	}
	for _, m := range cf.methods {
		if filter != "" && !strings.Contains(m.name, filter) && !strings.Contains(m.desc, filter) {
			continue
		}
		cf.disasm(m)
	}
}
