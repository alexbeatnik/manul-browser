package main

import (
	"debug/pe"
	"encoding/binary"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestFileVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    [4]uint16
	}{
		{"0.2.1", [4]uint16{0, 2, 1, 0}},
		{"1.2.3.4", [4]uint16{1, 2, 3, 4}},
		{"7", [4]uint16{7, 0, 0, 0}},
		{"0.3.0-rc.1", [4]uint16{0, 3, 0, 0}},
		{"1.0.0+build-5", [4]uint16{1, 0, 0, 0}},
	} {
		got, err := fileVersion(tc.version)
		if err != nil || got != tc.want {
			t.Errorf("fileVersion(%q) = %v, %v; want %v", tc.version, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "v0.2.1", "1.2.3.4.5", "1..2", "70000.0.0", "0.2.x"} {
		if got, err := fileVersion(bad); err == nil {
			t.Errorf("fileVersion(%q) = %v, want an error", bad, got)
		}
	}
}

// The .syso files are only proven by what the linker makes of them: each
// program is built for each Windows target with them, and the executable's
// resource directory is read back as Windows reads it.
func TestTheLinkedExecutableCarriesTheResources(t *testing.T) {
	gobin := filepath.Join(goruntime.GOROOT(), "bin", "go")
	if _, err := os.Stat(gobin); err != nil {
		if gobin, err = exec.LookPath("go"); err != nil {
			t.Skip("no go command to link with")
		}
	}

	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module winrestest\n\ngo 1.26\n")
	for _, p := range programs {
		write(filepath.Join(p.dir, "main.go"), "package main\n\nfunc main() {}\n")
	}

	const version = "1.2.3-rc.1"
	if err := run(version, root); err != nil {
		t.Fatal(err)
	}

	for _, p := range programs {
		for _, m := range machines {
			t.Run(p.file+"/"+m.goarch, func(t *testing.T) {
				exe := filepath.Join(t.TempDir(), p.file)
				build := exec.Command(gobin, "build", "-trimpath", "-o", exe, "./"+p.dir)
				build.Dir = root
				build.Env = append(os.Environ(),
					"GOOS=windows", "GOARCH="+m.goarch, "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=")
				if out, err := build.CombinedOutput(); err != nil {
					t.Fatalf("go build: %v\n%s", err, out)
				}

				res := readResources(t, exe)
				if got := string(res[rtManifest]); got != manifest {
					t.Errorf("manifest = %q, want the one written", got)
				}
				if err := xml.Unmarshal(res[rtManifest], new(struct{})); err != nil {
					t.Errorf("the manifest is not well-formed XML: %v", err)
				}

				info := parseBlock(t, res[rtVersion])
				if info.key != "VS_VERSION_INFO" || len(info.value) != 52 {
					t.Fatalf("root block %q with a value of %d bytes", info.key, len(info.value))
				}
				fixed := func(i int) uint32 { return binary.LittleEndian.Uint32(info.value[4*i:]) }
				if fixed(0) != 0xfeef04bd {
					t.Errorf("VS_FIXEDFILEINFO signature %#x", fixed(0))
				}
				if fixed(2) != 0x00010002 || fixed(3) != 0x00030000 || fixed(4) != fixed(2) || fixed(5) != fixed(3) {
					t.Errorf("file and product version %#x.%#x / %#x.%#x, want 1.2.3.0",
						fixed(2), fixed(3), fixed(4), fixed(5))
				}

				strs := map[string]string{}
				var translation []byte
				for _, c := range info.children {
					switch c.key {
					case "StringFileInfo":
						if len(c.children) != 1 || c.children[0].key != "040904B0" {
							t.Fatalf("StringFileInfo holds %v", c.children)
						}
						for _, s := range c.children[0].children {
							strs[s.key] = s.text
						}
					case "VarFileInfo":
						if len(c.children) == 1 && c.children[0].key == "Translation" {
							translation = c.children[0].value
						}
					}
				}
				for key, want := range map[string]string{
					"FileVersion":      version,
					"ProductVersion":   version,
					"OriginalFilename": p.file,
					"FileDescription":  p.description,
					"ProductName":      productName,
					"CompanyName":      companyName,
					"LegalCopyright":   copyright,
				} {
					if strs[key] != want {
						t.Errorf("%s = %q, want %q", key, strs[key], want)
					}
				}
				if string(translation) != "\x09\x04\xb0\x04" {
					t.Errorf("Translation = % x, want US English in Unicode", translation)
				}
			})
		}
	}
}

// readResources returns the data of every resource in the executable at
// path by type, taking the first ID and language under each as Windows
// does for a version block and a manifest.
func readResources(t *testing.T, path string) map[uint32][]byte {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("not a PE32+ executable")
	}
	dir := oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE]
	if dir.VirtualAddress == 0 {
		t.Fatal("the executable has no resource directory")
	}
	var sect *pe.Section
	for _, s := range f.Sections {
		if dir.VirtualAddress >= s.VirtualAddress && dir.VirtualAddress < s.VirtualAddress+s.VirtualSize {
			sect = s
		}
	}
	if sect == nil {
		t.Fatalf("no section holds the resource directory at %#x", dir.VirtualAddress)
	}
	data, err := sect.Data()
	if err != nil {
		t.Fatal(err)
	}
	rsrc := data[dir.VirtualAddress-sect.VirtualAddress:]
	u16 := func(b []byte, at uint32) uint32 { return uint32(binary.LittleEndian.Uint16(b[at:])) }
	u32 := func(b []byte, at uint32) uint32 { return binary.LittleEndian.Uint32(b[at:]) }
	// first is the first entry of the directory at offset: its ID and what it
	// points to, which must be a subdirectory or must not.
	first := func(offset uint32, subdirectory bool) (id, to uint32) {
		if u16(rsrc, offset+12)+u16(rsrc, offset+14) == 0 {
			t.Fatalf("empty resource directory at %#x", offset)
		}
		to = u32(rsrc, offset+20)
		if (to&0x80000000 != 0) != subdirectory {
			t.Fatalf("entry at %#x points to %#x", offset+16, to)
		}
		return u32(rsrc, offset+16), to &^ 0x80000000
	}

	res := map[uint32][]byte{}
	types := u16(rsrc, 12) + u16(rsrc, 14)
	for i := uint32(0); i < types; i++ {
		typ, ids := u32(rsrc, 16+8*i), u32(rsrc, 20+8*i)&^0x80000000
		if id, _ := first(ids, true); id != 1 {
			t.Errorf("type %d: first ID is %d, want 1", typ, id)
		}
		_, langs := first(ids, true)
		lang, entry := first(langs, false)
		if lang != langEnUS {
			t.Errorf("type %d: language %#x", typ, lang)
		}
		rva, size := u32(rsrc, entry), u32(rsrc, entry+4)
		if rva < sect.VirtualAddress || rva+size > sect.VirtualAddress+uint32(len(data)) {
			t.Fatalf("type %d: data at %#x+%d is outside its section", typ, rva, size)
		}
		res[typ] = data[rva-sect.VirtualAddress : rva-sect.VirtualAddress+size]
	}
	return res
}

// versionBlock is one structure of a version resource, read back.
type versionBlock struct {
	key      string
	value    []byte
	text     string // value as text, for a text block
	children []versionBlock
}

// parseBlock reads the version-resource structure at the start of b, as
// block lays it out.
func parseBlock(t *testing.T, b []byte) versionBlock {
	t.Helper()
	if len(b) < 6 {
		t.Fatalf("a %d-byte version block", len(b))
	}
	length := int(binary.LittleEndian.Uint16(b))
	valueLength := int(binary.LittleEndian.Uint16(b[2:]))
	text := binary.LittleEndian.Uint16(b[4:]) == 1
	if length > len(b) {
		t.Fatalf("block of %d bytes in %d", length, len(b))
	}
	b = b[:length]
	align := func(n int) int { return (n + 3) &^ 3 }

	var blk versionBlock
	at := 6
	var key []uint16
	for ; binary.LittleEndian.Uint16(b[at:]) != 0; at += 2 {
		key = append(key, binary.LittleEndian.Uint16(b[at:]))
	}
	blk.key = string(utf16.Decode(key))
	at = align(at + 2)
	if text {
		valueLength *= 2
	}
	blk.value = b[at : at+valueLength]
	if text {
		var units []uint16
		for i := 0; i+1 < len(blk.value); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(blk.value[i:]))
		}
		blk.text = strings.TrimRight(string(utf16.Decode(units)), "\x00")
	}
	for at = align(at + valueLength); at < length; {
		child := parseBlock(t, b[at:])
		blk.children = append(blk.children, child)
		at = align(at + int(binary.LittleEndian.Uint16(b[at:])))
	}
	return blk
}
