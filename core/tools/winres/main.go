// Command winres writes the Windows resources of manul and manul-mcp, a
// version block and an application manifest, as .syso files: object files
// the Go linker takes into a Windows build of the package they sit in.
//
//	cd core && go run ./tools/winres -version 0.2.1
//
// writes rsrc_windows_amd64.syso and rsrc_windows_arm64.syso into cmd/manul
// and cmd/manul-mcp. A build for any other target leaves them out. They are
// not committed (core/.gitignore): the release workflow and
// bindings/build-packages.sh make them just before they build, with the
// version being released.
//
// Go writes no resources at all, and an executable with no version block, no
// manifest and no signature looks to a heuristic scanner like most malware
// does. The stripped Windows builds of 0.1.3 and 0.1.4 were called malware by
// one VirusTotal engine; keeping the symbols cleared that, and this is the
// next thing a scanner looks for that a release can carry without a
// certificate.
//
// The files are written here, not by go-winres or goversioninfo, so that the
// module keeps its one dependency and nothing from outside the repository
// writes into the executables that ship.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

// What every program's version block says. The company is the copyright
// holder, as the PyPI and npm packages name the author.
const (
	productName = "Manul Browser"
	companyName = "Oleksii Poliakov"
	copyright   = "Copyright (c) Oleksii Poliakov. Apache License 2.0."
	homepage    = "https://github.com/alexbeatnik/manul-browser"
)

// program is one executable a release ships.
type program struct {
	dir         string // its package, relative to core/
	file        string // OriginalFilename
	description string // FileDescription: what Explorer and Task Manager show
}

var programs = []program{
	{"cmd/manul", "manul.exe", "Manul browser automation engine"},
	{"cmd/manul-mcp", "manul-mcp.exe", "Manul MCP server"},
}

// machine is a Windows target a release ships: its COFF machine type, and the
// relocation that turns an offset in the section into an address relative to
// the image base (ADDR32NB).
type machine struct {
	goarch   string
	machine  uint16
	addr32NB uint16
}

var machines = []machine{
	{"amd64", 0x8664, 0x0003}, // IMAGE_FILE_MACHINE_AMD64, IMAGE_REL_AMD64_ADDR32NB
	{"arm64", 0xaa64, 0x0002}, // IMAGE_FILE_MACHINE_ARM64, IMAGE_REL_ARM64_ADDR32NB
}

// manifest is the one the Microsoft linker embeds in a program by default:
// run with the rights of whoever started it, ask for no elevation. Nothing in
// it changes how the engine runs. A manifest Windows cannot read stops a
// program from starting at all, which is why it is this one and nothing more.
const manifest = `<?xml version='1.0' encoding='UTF-8' standalone='yes'?>
<assembly xmlns='urn:schemas-microsoft-com:asm.v1' manifestVersion='1.0'>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level='asInvoker' uiAccess='false' />
      </requestedPrivileges>
    </security>
  </trustInfo>
</assembly>
`

const (
	rtVersion  = 16 // RT_VERSION
	rtManifest = 24 // RT_MANIFEST
	langEnUS   = 0x0409
	// codePageUnicode is the code page the version strings are declared in.
	codePageUnicode = 0x04b0
)

func main() {
	version := flag.String("version", "", "the version being built, as cmd/manul/main.go names it")
	flag.Parse()
	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "winres: unexpected arguments %q\n", flag.Args())
		os.Exit(2)
	}
	if err := run(*version, "."); err != nil {
		fmt.Fprintln(os.Stderr, "winres:", err)
		os.Exit(1)
	}
}

// run writes every program's .syso files under root, which is core/.
func run(version, root string) error {
	nums, err := fileVersion(version)
	if err != nil {
		return err
	}
	for _, p := range programs {
		section, fields := resourceSection([]resource{
			{rtVersion, versionInfo(p, version, nums)},
			{rtManifest, []byte(manifest)},
		})
		for _, m := range machines {
			path := filepath.Join(root, p.dir, "rsrc_windows_"+m.goarch+".syso")
			if err := os.WriteFile(path, object(m, section, fields), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// fileVersion is version as the four numbers of a Windows file version:
// "0.2.1" is 0.2.1.0. A pre-release or build suffix has no place among them
// and is dropped; the version strings keep it.
func fileVersion(version string) ([4]uint16, error) {
	var nums [4]uint16
	numeric, _, _ := strings.Cut(version, "-")
	numeric, _, _ = strings.Cut(numeric, "+")
	parts := strings.Split(numeric, ".")
	if len(parts) > 4 {
		return nums, fmt.Errorf("version %q is not up to four numbers separated by dots", version)
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return nums, fmt.Errorf("version %q is not up to four numbers separated by dots", version)
		}
		nums[i] = uint16(n)
	}
	return nums, nil
}

// versionInfo is the VS_VERSIONINFO resource: a fixed block of numbers, then
// the strings Explorer's Details tab shows, in US English.
func versionInfo(p program, version string, v [4]uint16) []byte {
	ms := uint32(v[0])<<16 | uint32(v[1])
	ls := uint32(v[2])<<16 | uint32(v[3])
	var fixed []byte
	for _, x := range []uint32{
		0xfeef04bd, // dwSignature
		0x00010000, // dwStrucVersion
		ms, ls,     // dwFileVersionMS, dwFileVersionLS
		ms, ls, // dwProductVersionMS, dwProductVersionLS
		0x3f,       // dwFileFlagsMask
		0,          // dwFileFlags
		0x00040004, // dwFileOS: VOS_NT_WINDOWS32
		1,          // dwFileType: VFT_APP
		0,          // dwFileSubtype
		0, 0,       // dwFileDateMS, dwFileDateLS
	} {
		fixed = binary.LittleEndian.AppendUint32(fixed, x)
	}

	var strs [][]byte
	for _, s := range [][2]string{
		{"CompanyName", companyName},
		{"FileDescription", p.description},
		{"FileVersion", version},
		{"InternalName", strings.TrimSuffix(p.file, ".exe")},
		{"LegalCopyright", copyright},
		{"OriginalFilename", p.file},
		{"ProductName", productName},
		{"ProductVersion", version},
		{"Comments", homepage},
	} {
		value := utf16z(s[1])
		strs = append(strs, block(s[0], value, uint16(len(value)/2), true))
	}
	table := block(fmt.Sprintf("%04X%04X", langEnUS, codePageUnicode), nil, 0, true, strs...)
	stringInfo := block("StringFileInfo", nil, 0, true, table)

	var translation []byte
	translation = binary.LittleEndian.AppendUint16(translation, langEnUS)
	translation = binary.LittleEndian.AppendUint16(translation, codePageUnicode)
	varInfo := block("VarFileInfo", nil, 0, true,
		block("Translation", translation, uint16(len(translation)), false))

	return block("VS_VERSION_INFO", fixed, uint16(len(fixed)), false, stringInfo, varInfo)
}

// block is one structure of a version resource: its length, the length of its
// value (in characters for text, in bytes otherwise), whether the value is
// text, a key, the value, and the blocks inside it, each of the last three
// starting on a 32-bit boundary. A block starts on one too, so the padding is
// counted from its own start.
func block(key string, value []byte, valueLength uint16, text bool, children ...[]byte) []byte {
	b := make([]byte, 6)
	b = append(b, utf16z(key)...)
	b = pad(b, 4)
	b = append(b, value...)
	for _, c := range children {
		b = pad(b, 4)
		b = append(b, c...)
	}
	binary.LittleEndian.PutUint16(b[0:], uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], valueLength)
	if text {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

// utf16z is s in UTF-16, little-endian, with the terminating zero.
func utf16z(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return append(b, 0, 0)
}

// pad appends zeros to b up to a multiple of n.
func pad(b []byte, n int) []byte {
	for len(b)%n != 0 {
		b = append(b, 0)
	}
	return b
}

// resource is one resource of a type, with ID 1, in US English.
type resource struct {
	typ  uint32 // in ascending order, as the directory has to list them
	data []byte
}

// resourceSection lays out resources as a .rsrc section: a directory of
// types, a directory of IDs under each, one of languages under that, then a
// data entry for each resource and the data itself. Every directory holds an
// offset into the section except the data entry's, which holds an address in
// the image that only the linker knows: the returned fields are where those
// are, written as offsets into the section for the linker to relocate.
func resourceSection(resources []resource) (section []byte, fields []int) {
	const (
		dirSize      = 16 // IMAGE_RESOURCE_DIRECTORY
		entrySize    = 8  // IMAGE_RESOURCE_DIRECTORY_ENTRY
		dataSize     = 16 // IMAGE_RESOURCE_DATA_ENTRY
		subdirectory = 0x80000000
	)
	n := len(resources)
	idDirs := dirSize + n*entrySize
	langDirs := idDirs + n*(dirSize+entrySize)
	dataEntries := langDirs + n*(dirSize+entrySize)

	directory := func(b []byte, entries int) []byte {
		d := make([]byte, dirSize)
		binary.LittleEndian.PutUint16(d[14:], uint16(entries)) // NumberOfIdEntries
		return append(b, d...)
	}
	entry := func(b []byte, id uint32, offset int) []byte {
		b = binary.LittleEndian.AppendUint32(b, id)
		return binary.LittleEndian.AppendUint32(b, uint32(offset))
	}

	b := directory(nil, n)
	for i, r := range resources {
		b = entry(b, r.typ, subdirectory|(idDirs+i*(dirSize+entrySize)))
	}
	for i := range resources {
		b = directory(b, 1)
		b = entry(b, 1, subdirectory|(langDirs+i*(dirSize+entrySize)))
	}
	for i := range resources {
		b = directory(b, 1)
		b = entry(b, langEnUS, dataEntries+i*dataSize)
	}
	at := dataEntries + n*dataSize
	for _, r := range resources {
		at += (8 - at%8) % 8
		fields = append(fields, len(b))
		b = binary.LittleEndian.AppendUint32(b, uint32(at)) // OffsetToData
		b = binary.LittleEndian.AppendUint32(b, uint32(len(r.data)))
		b = binary.LittleEndian.AppendUint32(b, 0) // CodePage
		b = binary.LittleEndian.AppendUint32(b, 0) // Reserved
		at += len(r.data)
	}
	for _, r := range resources {
		b = pad(b, 8)
		b = append(b, r.data...)
	}
	return b, fields
}

// object is a COFF object file for m holding section as its one section,
// .rsrc, with a relocation for each of fields against the section's own
// symbol: what the Go linker reads out of a .syso.
func object(m machine, section []byte, fields []int) []byte {
	const (
		fileHeaderSize    = 20
		sectionHeaderSize = 40
		relocationSize    = 10
		characteristics   = 0x40000040 // IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
	)
	data := fileHeaderSize + sectionHeaderSize
	relocations := data + len(section)
	symbols := relocations + len(fields)*relocationSize

	var b []byte
	b = binary.LittleEndian.AppendUint16(b, m.machine)
	b = binary.LittleEndian.AppendUint16(b, 1)               // NumberOfSections
	b = binary.LittleEndian.AppendUint32(b, 0)               // TimeDateStamp
	b = binary.LittleEndian.AppendUint32(b, uint32(symbols)) // PointerToSymbolTable
	b = binary.LittleEndian.AppendUint32(b, 1)               // NumberOfSymbols
	b = binary.LittleEndian.AppendUint16(b, 0)               // SizeOfOptionalHeader
	b = binary.LittleEndian.AppendUint16(b, 0)               // Characteristics

	b = append(b, ".rsrc\x00\x00\x00"...)
	b = binary.LittleEndian.AppendUint32(b, 0)                    // VirtualSize
	b = binary.LittleEndian.AppendUint32(b, 0)                    // VirtualAddress
	b = binary.LittleEndian.AppendUint32(b, uint32(len(section))) // SizeOfRawData
	b = binary.LittleEndian.AppendUint32(b, uint32(data))         // PointerToRawData
	b = binary.LittleEndian.AppendUint32(b, uint32(relocations))  // PointerToRelocations
	b = binary.LittleEndian.AppendUint32(b, 0)                    // PointerToLinenumbers
	b = binary.LittleEndian.AppendUint16(b, uint16(len(fields)))  // NumberOfRelocations
	b = binary.LittleEndian.AppendUint16(b, 0)                    // NumberOfLinenumbers
	b = binary.LittleEndian.AppendUint32(b, characteristics)

	b = append(b, section...)

	for _, f := range fields {
		b = binary.LittleEndian.AppendUint32(b, uint32(f)) // VirtualAddress
		b = binary.LittleEndian.AppendUint32(b, 0)         // SymbolTableIndex: .rsrc
		b = binary.LittleEndian.AppendUint16(b, m.addr32NB)
	}

	// The section's symbol: static, no type, in section 1 at its start.
	b = append(b, ".rsrc\x00\x00\x00"...)
	b = binary.LittleEndian.AppendUint32(b, 0) // Value
	b = binary.LittleEndian.AppendUint16(b, 1) // SectionNumber
	b = binary.LittleEndian.AppendUint16(b, 0) // Type
	b = append(b, 3, 0)                        // StorageClass STATIC, no aux symbols

	// An empty string table: its own four-byte length.
	return binary.LittleEndian.AppendUint32(b, 4)
}
