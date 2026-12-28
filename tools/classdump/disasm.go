package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

// cpEntry is one constant-pool slot.
type cpEntry struct {
	tag byte
	a   uint16 // secondary index (class/name/etc.)
	b   uint16
	s   string // utf8 value
	n   int64  // int/long/float bits as int
	f   float64
}

type methodInfo struct {
	name, desc string
	code       []byte
}

type classFile struct {
	cp      []cpEntry
	methods []methodInfo
}

func openClass(path string) (*classFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cf := &classFile{cp: make([]cpEntry, 512)}
	o := 0
	u1 := func() byte { b := raw[o]; o++; return b }
	u2 := func() uint16 {
		v := binary.BigEndian.Uint16(raw[o:])
		o += 2
		return v
	}
	u4 := func() uint32 {
		v := binary.BigEndian.Uint32(raw[o:])
		o += 4
		return v
	}
	_ = u4() // magic
	_ = u2() // minor
	_ = u2() // major
	count := int(u2())
	cf.cp = make([]cpEntry, count)
	for i := 1; i < count; i++ {
		tag := u1()
		e := cpEntry{tag: tag}
		switch tag {
		case 1:
			l := int(u2())
			e.s = string(raw[o : o+l])
			o += l
		case 7:
			e.a = u2()
		case 8:
			e.a = u2()
		case 15:
			o++
			e.a = u2()
		case 3:
			e.n = int64(int32(u4()))
		case 4:
			e.n = int64(u4())
		case 5, 6:
			b := binary.BigEndian.Uint64(raw[o:])
			if tag == 5 {
				e.n = int64(b)
			} else {
				e.f = float64FromBits(b)
			}
			o += 8
			i++
		case 9, 10, 11, 17, 18:
			e.a = u2()
			e.b = u2()
		case 12:
			e.a = u2()
			e.b = u2()
		case 16, 19, 20:
			e.a = u2()
		default:
			return nil, fmt.Errorf("bad cp tag %d at %d", tag, i)
		}
		cf.cp[i] = e
	}

	skipAttrs := func() {
		n := int(u2())
		for j := 0; j < n; j++ {
			_ = u2()
			l := u4()
			o += int(l)
		}
	}
	accessFields := func() {
		_ = u2() // access
		_ = u2() // name
		_ = u2() // descriptor
		skipAttrs()
	}

	_ = u2() // access_flags
	_ = u2() // this_class
	_ = u2() // super_class
	ifc := int(u2())
	for i := 0; i < ifc; i++ {
		_ = u2()
	}
	fc := int(u2())
	for i := 0; i < fc; i++ {
		accessFields()
	}
	mc := int(u2())
	for i := 0; i < mc; i++ {
		_ = u2() // access
		nameI := int(u2())
		descI := int(u2())
		mi := methodInfo{name: cf.utf8String(nameI), desc: cf.utf8String(descI)}
		_ = descI
		// Attributes: extract the Code attribute's bytecode.
		n := int(u2())
		for j := 0; j < n; j++ {
			nameI2 := int(u2())
			l := int(u4())
			if cf.utf8String(nameI2) == "Code" {
				cl := int(binary.BigEndian.Uint32(raw[o+4:]))
				mi.code = raw[o+8 : o+8+cl]
			}
			o += l
		}
		cf.methods = append(cf.methods, mi)
	}
	return cf, nil
}

func float64FromBits(u uint64) float64 {
	return math.Float64frombits(u)
}

// refString renders a constant-pool reference (7/8/9/10/11/12) for display.
func (cf *classFile) refString(i int) string {
	if i <= 0 || i >= len(cf.cp) {
		return fmt.Sprintf("#%d?", i)
	}
	e := cf.cp[i]
	switch e.tag {
	case 7:
		return cf.className(int(e.a))
	case 8:
		return cf.className(int(e.a))
	case 9, 10, 11:
		return cf.className(int(e.a)) + "." + cf.natString(int(e.b))
	case 12:
		return cf.natString(i)
	}
	return fmt.Sprintf("#%d tag=%d", i, e.tag)
}

func (cf *classFile) className(idx int) string {
	if idx > 0 && idx < len(cf.cp) && cf.cp[idx].tag == 1 {
		return cf.cp[idx].s
	}
	return fmt.Sprintf("?c%d", idx)
}

func (cf *classFile) natString(idx int) string {
	if idx <= 0 || idx >= len(cf.cp) {
		return "?nat"
	}
	e := cf.cp[idx]
	if e.tag != 12 {
		return "?"
	}
	return cf.className(int(e.a)) + ":" + cf.className(int(e.b))
}

func (cf *classFile) utf8String(idx int) string {
	if idx > 0 && idx < len(cf.cp) && cf.cp[idx].tag == 1 {
		return cf.cp[idx].s
	}
	return ""
}

// constString renders the value pushed by an ldc-family opcode.
func (cf *classFile) constString(idx int) string {
	if idx <= 0 || idx >= len(cf.cp) {
		return "?cp"
	}
	e := cf.cp[idx]
	switch e.tag {
	case 1:
		return e.s
	case 8:
		return "class " + cf.refString(int(e.a))
	case 3, 4:
		return fmt.Sprintf("%d", e.n)
	case 5:
		return fmt.Sprintf("%dL", uint64(e.n))
	case 6:
		return fmt.Sprintf("%g", e.f)
	}
	return fmt.Sprintf("#%d tag=%d", idx, e.tag)
}

// disasm disassembles one method's code, printing to stdout.
func (cf *classFile) disasm(m methodInfo) {
	code := m.code
	fmt.Printf("\n== %s %s (%d bytes) ==\n", m.name, m.desc, len(code))
	if len(code) > 0 {
		n := 32
		if n > len(code) {
			n = len(code)
		}
		fmt.Printf("  hex: ")
		for _, b := range code[:n] {
			fmt.Printf("%02x ", b)
		}
		fmt.Println()
	}
	u8 := func(i int) byte { return code[i] }
	i16 := func(i int) int { return int(int16(binary.BigEndian.Uint16(code[i:]))) }
	u32 := func(i int) int { return int(binary.BigEndian.Uint32(code[i:])) }

	for i := 0; i < len(code); {
		op := code[i]
		p := func(mn string, args ...any) {
			fmt.Printf("  %04x: %-16s %s\n", i, mn, fmt.Sprint(args...))
		}
		switch op {
		case 0x00:
			p("nop")
			i++
		case 0x01:
			p("aconst_null")
			i++
		case 0x02:
			p("iconst_m1")
			i++
		case 0x03, 0x04, 0x05, 0x06, 0x07, 0x08:
			p(fmt.Sprintf("iconst_%d", op-3))
			i++
		case 0x09:
			p("lconst_0")
			i++
		case 0x0a:
			p("lconst_1")
			i++
		case 0x0b:
			p("fconst_0")
			i++
		case 0x0c:
			p("fconst_1")
			i++
		case 0x0d:
			p("fconst_2")
			i++
		case 0x0e:
			p("dconst_0")
			i++
		case 0x0f:
			p("dconst_1")
			i++
		case 0x10:
			p("bipush", int8(code[i+1]))
			i += 2
		case 0x11:
			p("sipush", i16(i+1))
			i += 3
		case 0x12:
			p("ldc", cf.constString(int(u8(i+1))))
			i += 2
		case 0x13:
			p("ldc_w", cf.constString(int(u32At(code, i+1))))
			i += 3
		case 0x14:
			p("ldc2_w", cf.constString(int(u32At(code, i+1))))
			i += 3
		case 0x15:
			p("iload", u8(i+1))
			i += 2
		case 0x16:
			p("lload", u8(i+1))
			i += 2
		case 0x17:
			p("fload", u8(i+1))
			i += 2
		case 0x18:
			p("dload", u8(i+1))
			i += 2
		case 0x19:
			p("aload", u8(i+1))
			i += 2
		case 0x1a, 0x1b, 0x1c, 0x1d:
			p(fmt.Sprintf("iload_%d", op-0x1a))
			i++
		case 0x1e, 0x1f, 0x20, 0x21:
			p(fmt.Sprintf("lload_%d", op-0x1e))
			i++
		case 0x22, 0x23, 0x24, 0x25:
			p(fmt.Sprintf("fload_%d", op-0x22))
			i++
		case 0x26, 0x27, 0x28, 0x29:
			p(fmt.Sprintf("dload_%d", op-0x26))
			i++
		case 0x2a, 0x2b, 0x2c, 0x2d:
			p(fmt.Sprintf("aload_%d", op-0x2a))
			i++
		case 0x2e:
			p("iaload")
			i++
		case 0x2f:
			p("laload")
			i++
		case 0x30:
			p("faload")
			i++
		case 0x31:
			p("daload")
			i++
		case 0x32:
			p("aaload")
			i++
		case 0x33:
			p("baload")
			i++
		case 0x34:
			p("caload")
			i++
		case 0x35:
			p("saload")
			i++
		case 0x36:
			p("istore", u8(i+1))
			i += 2
		case 0x37:
			p("lstore", u8(i+1))
			i += 2
		case 0x38:
			p("fstore", u8(i+1))
			i += 2
		case 0x39:
			p("dstore", u8(i+1))
			i += 2
		case 0x3a:
			p("astore", u8(i+1))
			i += 2
		case 0x3b, 0x3c, 0x3d, 0x3e:
			p(fmt.Sprintf("istore_%d", op-0x3b))
			i++
		case 0x3f, 0x40, 0x41, 0x42:
			p(fmt.Sprintf("lstore_%d", op-0x3f))
			i++
		case 0x43, 0x44, 0x45, 0x46:
			p(fmt.Sprintf("fstore_%d", op-0x43))
			i++
		case 0x47, 0x48, 0x49, 0x4a:
			p(fmt.Sprintf("dstore_%d", op-0x47))
			i++
		case 0x4b, 0x4c, 0x4d, 0x4e:
			p(fmt.Sprintf("astore_%d", op-0x4b))
			i++
		case 0x50, 0x51, 0x52, 0x53, 0x54, 0x55, 0x56, 0x57:
			p([]string{"iastore", "lastore", "fastore", "dastore", "aastore", "bstore", "cstore", "sstore"}[op-0x50])
			i++
		case 0x58:
			p("pop2")
			i++
		case 0x59:
			p("dup")
			i++
		case 0x5a:
			p("dup_x1")
			i++
		case 0x5b:
			p("dup_x2")
			i++
		case 0x5c:
			p("dup2")
			i++
		case 0x5d:
			p("dup2_x1")
			i++
		case 0x5e:
			p("dup2_x2")
			i++
		case 0x5f:
			p("swap")
			i++
		case 0x60:
			p("iadd")
			i++
		case 0x61:
			p("ladd")
			i++
		case 0x62:
			p("fadd")
			i++
		case 0x63:
			p("dadd")
			i++
		case 0x64:
			p("isub")
			i++
		case 0x65:
			p("lsub")
			i++
		case 0x66:
			p("fsub")
			i++
		case 0x67:
			p("dsub")
			i++
		case 0x68:
			p("imul")
			i++
		case 0x69:
			p("lmul")
			i++
		case 0x6a:
			p("fmul")
			i++
		case 0x6b:
			p("dmul")
			i++
		case 0x6c:
			p("idiv")
			i++
		case 0x6d:
			p("ldiv")
			i++
		case 0x6e:
			p("fdiv")
			i++
		case 0x6f:
			p("ddiv")
			i++
		case 0x70:
			p("irem")
			i++
		case 0x71:
			p("lrem")
			i++
		case 0x72:
			p("frem")
			i++
		case 0x73:
			p("drem")
			i++
		case 0x74:
			p("ineg")
			i++
		case 0x75:
			p("lneg")
			i++
		case 0x76:
			p("fneg")
			i++
		case 0x77:
			p("dneg")
			i++
		case 0x78, 0x79:
			p([]string{"ishl", "lshl"}[op-0x78])
			i++
		case 0x7a, 0x7b:
			p([]string{"ishr", "lshr"}[op-0x7a])
			i++
		case 0x7c, 0x7d:
			p([]string{"iushr", "lushr"}[op-0x7c])
			i++
		case 0x7e, 0x7f:
			p([]string{"iand", "land"}[op-0x7e])
			i++
		case 0x80, 0x81:
			p([]string{"ior", "lor"}[op-0x80])
			i++
		case 0x82, 0x83:
			p([]string{"ixor", "lxor"}[op-0x82])
			i++
		case 0x84:
			p("iinc", u8(i+1), int8(code[i+2]))
			i += 3
		case 0x85:
			p("i2l")
			i++
		case 0x86:
			p("i2f")
			i++
		case 0x87:
			p("i2d")
			i++
		case 0x88:
			p("l2i")
			i++
		case 0x89:
			p("l2f")
			i++
		case 0x8a:
			p("l2d")
			i++
		case 0x8b:
			p("f2i")
			i++
		case 0x8c:
			p("f2l")
			i++
		case 0x8d:
			p("f2d")
			i++
		case 0x8e:
			p("d2i")
			i++
		case 0x8f:
			p("d2l")
			i++
		case 0x90:
			p("d2f")
			i++
		case 0x91:
			p("i2b")
			i++
		case 0x92:
			p("i2c")
			i++
		case 0x93:
			p("i2s")
			i++
		case 0x94:
			p("lcmp")
			i++
		case 0x95:
			p("fcmpl")
			i++
		case 0x96:
			p("fcmpg")
			i++
		case 0x97:
			p("dcmpl")
			i++
		case 0x98:
			p("dcmpg")
			i++
		case 0x99, 0x9a, 0x9b, 0x9c, 0x9d, 0x9e:
			p([]string{"ifeq", "ifne", "iflt", "ifge", "ifle", "ifgt"}[op-0x99], fmt.Sprintf("-> %04x", i+i16(i+1)))
			i += 3
		case 0x9f, 0xa0, 0xa1, 0xa2, 0xa3, 0xa4:
			p([]string{"if_icmplt", "if_icmpge", "if_icmpne", "if_icmple", "if_icmpgt", "if_icmpeq"}[op-0x9f], fmt.Sprintf("-> %04x", i+i16(i+1)))
			i += 3
		case 0xa6, 0xa7:
			p([]string{"goto", "jsr"}[op-0xa6], fmt.Sprintf("-> %04x", i+i16(i+1)))
			i += 3
		case 0xa8:
			p("jsr_w", fmt.Sprintf("-> %04x", i+u32(i+1)))
			i += 5
		case 0xa9:
			p("ret", u8(i+1))
			i += 2
		case 0xaa: // tableswitch
			off := i + 1 + (4-((i+1)%4))%4
			def, low, high := i16(off+4), i16(off+8), i16(off+12)
			p("tableswitch", fmt.Sprintf("def->%04x [%d..%d]", off+def, low, high))
			i = off + 16 + 4*(int(high)-int(low)+1)
		case 0xab: // lookupswitch
			off := i + 1 + (4-((i+1)%4))%4
			np := int(u32(off))
			p("lookupswitch", fmt.Sprintf("npairs=%d", np))
			i = off + 4 + 8*np
		case 0xac:
			p("ireturn")
			i++
		case 0xad:
			p("lreturn")
			i++
		case 0xae:
			p("freturn")
			i++
		case 0xaf:
			p("dreturn")
			i++
		case 0xb0:
			p("areturn")
			i++
		case 0xb1:
			p("return")
			i++
		case 0xb2:
			p("getstatic", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb3:
			p("putstatic", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb4:
			p("getfield", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb5:
			p("putfield", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb6:
			p("invokevirtual", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb7:
			p("invokespecial", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb8:
			p("invokestatic", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xb9:
			p("invokeinterface", cf.refString(int(u32At(code, i+1))))
			i += 5
		case 0xba:
			p("invokedynamic", cf.refString(int(u32At(code, i+1))))
			i += 5
		case 0xbb:
			p("new", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xbc:
			p("newarray", "atype")
			i++
		case 0xbd:
			p("anewarray", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xbe:
			p("arraylength")
			i++
		case 0xbf:
			p("athrow")
			i++
		case 0xc0:
			p("checkcast", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xc1:
			p("instanceof", cf.refString(int(u32At(code, i+1))))
			i += 3
		case 0xc2:
			p("monitorenter")
			i++
		case 0xc3:
			p("monitorexit")
			i++
		case 0xc4: // wide
			if u8(i+1) == 0x84 {
				p("wide_iinc", u8(i+2), i16(i+3))
				i += 6
			} else {
				p("wide_load", u8(i+1), int(u32At(code, i+2)))
				i += 4
			}
		case 0xc5:
			p("multianewarray", cf.refString(int(u32At(code, i+1))), code[i+3])
			i += 4
		case 0xc6:
			p("ifnull", fmt.Sprintf("-> %04x", i+i16(i+1)))
			i += 3
		case 0xc7:
			p("ifnonnull", fmt.Sprintf("-> %04x", i+i16(i+1)))
			i += 3
		case 0xc8:
			p("goto_w", fmt.Sprintf("-> %04x", i+u32(i+1)))
			i += 5
		case 0xc9:
			p("jsr_w", fmt.Sprintf("-> %04x", i+u32(i+1)))
			i += 5
		default:
			p(fmt.Sprintf("?? %02x", op))
			i++
		}
	}
}

// u32At reads a 16-bit big-endian value at pos (for CP indices).
func u32At(code []byte, pos int) uint32 {
	return uint32(binary.BigEndian.Uint16(code[pos:]))
}
