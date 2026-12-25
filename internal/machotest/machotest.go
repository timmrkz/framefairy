// Package machotest makes Mac programs for tests, as small as macOS's own
// loader would read them, with what each test needs in them: the
// libraries a program links, where it looks for them, what it imports,
// text anywhere in it, and a code signature. The release tool's tests read
// them the way the signer reads a build, and the build's tests the way
// the build reads back what it carried.
package machotest

import (
	"bytes"
	"encoding/binary"
)

// Program is a 64-bit arm64 Mach-O program: the libraries it links, the
// folders it looks for them in, the functions and classes it imports,
// text anywhere in it, and the entitlements it is signed with, as the XML
// codesign writes, or none.
type Program struct {
	// CPU is arm64 when it is 0.
	CPU   uint32
	Links []string
	// Dylibs are libraries named by a load command other than the strong
	// link of Links: weak, re-exported, lazy or upward.
	Dylibs   []Dylib
	Rpaths   []string
	Imports  []string
	Text     string
	Entitled string
	// Signed puts a code directory with Flags and Team in the signature.
	Signed bool
	// CMS, when set, is the CMS a developer's signature carries, in its
	// slot after the others.
	CMS   []byte
	Flags uint32
	Team  string
	// Ident is what it is signed as, com.framefairy.app when unsaid.
	Ident string
}

// The load commands that name a library, besides LC_LOAD_DYLIB, which is
// what Links lays out.
const (
	LoadWeakDylib   uint32 = 0x80000018
	ReexportDylib   uint32 = 0x8000001f
	LazyLoadDylib   uint32 = 0x20
	LoadUpwardDylib uint32 = 0x80000023
)

// Dylib is a library named by the load command Cmd.
type Dylib struct {
	Cmd  uint32
	Name string
}

// Bytes lays the program out: the header, its load commands, then its
// symbols and their names, then the text, then the code signature.
func (p Program) Bytes() []byte {
	le := binary.LittleEndian
	var cmds bytes.Buffer
	ncmds := 0
	add := func(words ...uint32) {
		for _, w := range words {
			_ = binary.Write(&cmds, le, w)
		}
		ncmds++
	}
	dylibs := make([]Dylib, 0, len(p.Links)+len(p.Dylibs))
	for _, l := range p.Links {
		dylibs = append(dylibs, Dylib{Cmd: 0xc, Name: l})
	}
	for _, l := range append(dylibs, p.Dylibs...) {
		name := append([]byte(l.Name), 0)
		for len(name)%8 != 0 {
			name = append(name, 0)
		}
		// LC_LOAD_DYLIB or another that names a library, its size, where
		// its name starts, a time and two versions, then the name.
		add(l.Cmd, uint32(24+len(name)), 24, 2, 0x10000, 0x10000)
		cmds.Write(name)
	}
	for _, r := range p.Rpaths {
		name := append([]byte(r), 0)
		for (12+len(name))%8 != 0 {
			name = append(name, 0)
		}
		// LC_RPATH, its size, where its path starts, then the path.
		add(0x8000001c, uint32(12+len(name)), 12)
		cmds.Write(name)
	}
	// After the header and the commands: the symbols, the names, the
	// text, the signature. The commands for them are 24, 80 and 16 bytes.
	cmdsize := cmds.Len() + 24 + 80
	if p.Entitled != "" || p.Signed || p.CMS != nil {
		cmdsize += 16
	}
	symoff := 32 + cmdsize
	var syms, names bytes.Buffer
	names.WriteByte(0)
	for _, s := range p.Imports {
		// An undefined external symbol.
		_ = binary.Write(&syms, le, uint32(names.Len()))
		syms.Write([]byte{0x01, 0})
		_ = binary.Write(&syms, le, uint16(0))
		_ = binary.Write(&syms, le, uint64(0))
		names.WriteString(s)
		names.WriteByte(0)
	}
	stroff := symoff + syms.Len()
	textoff := stroff + names.Len()
	sigoff := textoff + len(p.Text)
	// LC_SYMTAB, and LC_DYSYMTAB with every symbol undefined.
	add(0x2, 24, uint32(symoff), uint32(len(p.Imports)), uint32(stroff), uint32(names.Len()))
	add(0xb, 80, 0, 0, 0, 0, 0, uint32(len(p.Imports)), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	var sig []byte
	if p.Entitled != "" || p.Signed || p.CMS != nil {
		be := binary.BigEndian
		type slot struct {
			kind uint32
			blob []byte
		}
		var slots []slot
		if p.Signed {
			// A code directory of version 0x20400: its flags at 12, the
			// offsets of its identifier at 20 and its team's name at 48,
			// the names after the header.
			ident := p.Ident
			if ident == "" {
				ident = "com.framefairy.app"
			}
			cd := make([]byte, 52)
			be.PutUint32(cd, 0xfade0c02)
			be.PutUint32(cd[8:], 0x20400)
			be.PutUint32(cd[12:], p.Flags)
			be.PutUint32(cd[20:], uint32(len(cd)))
			cd = append(cd, ident...)
			cd = append(cd, 0)
			if p.Team != "" {
				be.PutUint32(cd[48:], uint32(len(cd)))
				cd = append(cd, p.Team...)
				cd = append(cd, 0)
			}
			be.PutUint32(cd[4:], uint32(len(cd)))
			slots = append(slots, slot{0, cd})
		}
		if p.Entitled != "" {
			blob := be.AppendUint32(nil, 0xfade7171)
			blob = be.AppendUint32(blob, uint32(8+len(p.Entitled)))
			blob = append(blob, p.Entitled...)
			slots = append(slots, slot{5, blob})
		}
		if p.CMS != nil {
			blob := be.AppendUint32(nil, 0xfade0b01)
			blob = be.AppendUint32(blob, uint32(8+len(p.CMS)))
			blob = append(blob, p.CMS...)
			slots = append(slots, slot{0x10000, blob})
		}
		// A blob of blobs: its header, an index of kind and offset per
		// slot, then the slots.
		at := 12 + 8*len(slots)
		size := at
		for _, sl := range slots {
			size += len(sl.blob)
		}
		sig = be.AppendUint32(nil, 0xfade0cc0)
		sig = be.AppendUint32(sig, uint32(size))
		sig = be.AppendUint32(sig, uint32(len(slots)))
		for _, sl := range slots {
			sig = be.AppendUint32(sig, sl.kind)
			sig = be.AppendUint32(sig, uint32(at))
			at += len(sl.blob)
		}
		for _, sl := range slots {
			sig = append(sig, sl.blob...)
		}
		add(0x1d, 16, uint32(sigoff), uint32(len(sig)))
	}
	cpu := p.CPU
	if cpu == 0 {
		cpu = 0x0100000c
	}
	var out bytes.Buffer
	for _, w := range []uint32{0xfeedfacf, cpu, 0, 2, uint32(ncmds), uint32(cmds.Len()), 0, 0} {
		_ = binary.Write(&out, le, w)
	}
	out.Write(cmds.Bytes())
	out.Write(syms.Bytes())
	out.Write(names.Bytes())
	out.WriteString(p.Text)
	out.Write(sig)
	return out.Bytes()
}

// Fat wraps programs in a universal file, one architecture each, each
// on a page of its own.
func Fat(ps ...Program) []byte {
	be := binary.BigEndian
	head := be.AppendUint32(nil, 0xcafebabe)
	head = be.AppendUint32(head, uint32(len(ps)))
	size := 8 + 20*len(ps)
	at := size
	var body []byte
	for _, p := range ps {
		at = (at + 4095) &^ 4095
		b := p.Bytes()
		cpu := p.CPU
		if cpu == 0 {
			cpu = 0x0100000c
		}
		head = be.AppendUint32(head, cpu)
		head = be.AppendUint32(head, 0)
		head = be.AppendUint32(head, uint32(at))
		head = be.AppendUint32(head, uint32(len(b)))
		head = be.AppendUint32(head, 12)
		for size+len(body) < at {
			body = append(body, 0)
		}
		body = append(body, b...)
		at += len(b)
	}
	return append(head, body...)
}
