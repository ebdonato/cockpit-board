package iconres

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// VersionMetadata describes the Win32 VS_VERSION_INFO fields embedded into cockpit.exe.
type VersionMetadata struct {
	Version          string
	ProductName      string
	FileDescription  string
	CompanyName      string
	OriginalFilename string
	InternalName     string
}

const (
	rtIcon      uint32 = 3
	rtGroupIcon uint32 = 14
	rtVersion   uint32 = 16
	langENUS    uint32 = 0x0409
)

// BuildWindowsAMD64Syso builds a deterministic Windows AMD64 COFF .syso file containing
// multi-resolution RT_ICON + RT_GROUP_ICON resources derived from svgBytes and RT_VERSION
// metadata (VS_VERSION_INFO), compatible with CGO_ENABLED=0 cross-compilation.
func BuildWindowsAMD64Syso(svgBytes []byte, meta VersionMetadata) ([]byte, error) {
	entries, err := buildIconEntries(svgBytes, DefaultIconSizes)
	if err != nil {
		return nil, err
	}

	// Build RT_GROUP_ICON payload referencing RT_ICON IDs 1..len(entries).
	var grp bytes.Buffer
	_ = binary.Write(&grp, binary.LittleEndian, uint16(0))
	_ = binary.Write(&grp, binary.LittleEndian, uint16(1))
	_ = binary.Write(&grp, binary.LittleEndian, uint16(len(entries)))
	for i, e := range entries {
		dim := uint8(e.Size)
		if e.Size >= 256 {
			dim = 0
		}
		grp.WriteByte(dim)
		grp.WriteByte(dim)
		grp.WriteByte(0)
		grp.WriteByte(0)
		_ = binary.Write(&grp, binary.LittleEndian, uint16(1))
		_ = binary.Write(&grp, binary.LittleEndian, uint16(32))
		_ = binary.Write(&grp, binary.LittleEndian, uint32(len(e.Data)))
		_ = binary.Write(&grp, binary.LittleEndian, uint16(i+1))
	}

	verBytes := buildVSVersionInfo(meta)

	resources := make([]rsrcLeaf, 0, len(entries)+2)
	for i, e := range entries {
		resources = append(resources, rsrcLeaf{
			TypeID: rtIcon,
			NameID: uint32(i + 1),
			LangID: langENUS,
			Data:   e.Data,
		})
	}
	resources = append(resources,
		rsrcLeaf{TypeID: rtGroupIcon, NameID: 1, LangID: langENUS, Data: grp.Bytes()},
		rsrcLeaf{TypeID: rtVersion, NameID: 1, LangID: langENUS, Data: verBytes},
	)

	rsrcData, relocOffsets := buildRsrcSection(resources)
	return buildAMD64COFF(rsrcData, relocOffsets), nil
}

type rsrcLeaf struct {
	TypeID uint32
	NameID uint32
	LangID uint32
	Data   []byte
}

func buildRsrcSection(leaves []rsrcLeaf) ([]byte, []uint32) {
	// Group by TypeID -> NameID -> LangID, strictly sorted ascending by ID.
	typeMap := map[uint32]map[uint32][]rsrcLeaf{}
	for _, lf := range leaves {
		if typeMap[lf.TypeID] == nil {
			typeMap[lf.TypeID] = map[uint32][]rsrcLeaf{}
		}
		typeMap[lf.TypeID][lf.NameID] = append(typeMap[lf.TypeID][lf.NameID], lf)
	}

	typeIDs := make([]uint32, 0, len(typeMap))
	for tid := range typeMap {
		typeIDs = append(typeIDs, tid)
	}
	sort.Slice(typeIDs, func(i, j int) bool { return typeIDs[i] < typeIDs[j] })

	// Compute section layout sizes:
	// [Root dir]
	// [Level-2 dirs (one per TypeID)]
	// [Level-3 dirs (one per TypeID+NameID)]
	// [IMAGE_RESOURCE_DATA_ENTRY structs (one per leaf)]
	// [Data blobs (each 4-byte aligned)]
	rootSize := 16 + len(typeIDs)*8
	level2Offsets := make(map[uint32]uint32, len(typeIDs))
	cursor := uint32(rootSize)

	type nameKey struct{ tid, nid uint32 }
	sortedNames := make(map[uint32][]uint32, len(typeIDs))
	for _, tid := range typeIDs {
		level2Offsets[tid] = cursor
		nids := make([]uint32, 0, len(typeMap[tid]))
		for nid := range typeMap[tid] {
			nids = append(nids, nid)
		}
		sort.Slice(nids, func(i, j int) bool { return nids[i] < nids[j] })
		sortedNames[tid] = nids
		cursor += uint32(16 + len(nids)*8)
	}

	level3Offsets := make(map[nameKey]uint32)
	orderedLeaves := make([]rsrcLeaf, 0, len(leaves))
	for _, tid := range typeIDs {
		for _, nid := range sortedNames[tid] {
			level3Offsets[nameKey{tid, nid}] = cursor
			list := typeMap[tid][nid]
			sort.Slice(list, func(i, j int) bool { return list[i].LangID < list[j].LangID })
			typeMap[tid][nid] = list
			cursor += uint32(16 + len(list)*8)
			orderedLeaves = append(orderedLeaves, list...)
		}
	}

	dataEntryBase := cursor
	cursor += uint32(len(orderedLeaves) * 16)
	cursor = align4(cursor)

	dataOffsets := make([]uint32, len(orderedLeaves))
	for i, lf := range orderedLeaves {
		dataOffsets[i] = cursor
		cursor = align4(cursor + uint32(len(lf.Data)))
	}

	buf := make([]byte, cursor)
	putDirHeader := func(off uint32, idCount int) {
		binary.LittleEndian.PutUint16(buf[off+12:], 0)
		binary.LittleEndian.PutUint16(buf[off+14:], uint16(idCount))
	}

	// Write Root dir
	putDirHeader(0, len(typeIDs))
	for i, tid := range typeIDs {
		eOff := uint32(16 + i*8)
		binary.LittleEndian.PutUint32(buf[eOff:], tid)
		binary.LittleEndian.PutUint32(buf[eOff+4:], 0x80000000|level2Offsets[tid])
	}

	// Write Level-2 dirs
	for _, tid := range typeIDs {
		base := level2Offsets[tid]
		nids := sortedNames[tid]
		putDirHeader(base, len(nids))
		for i, nid := range nids {
			eOff := base + uint32(16+i*8)
			binary.LittleEndian.PutUint32(buf[eOff:], nid)
			binary.LittleEndian.PutUint32(buf[eOff+4:], 0x80000000|level3Offsets[nameKey{tid, nid}])
		}
	}

	// Write Level-3 dirs + IMAGE_RESOURCE_DATA_ENTRY + Data blobs
	relocOffsets := make([]uint32, 0, len(orderedLeaves))
	leafIdx := 0
	for _, tid := range typeIDs {
		for _, nid := range sortedNames[tid] {
			base := level3Offsets[nameKey{tid, nid}]
			list := typeMap[tid][nid]
			putDirHeader(base, len(list))
			for i, lf := range list {
				eOff := base + uint32(16+i*8)
				deOff := dataEntryBase + uint32(leafIdx*16)
				binary.LittleEndian.PutUint32(buf[eOff:], lf.LangID)
				binary.LittleEndian.PutUint32(buf[eOff+4:], deOff)

				// IMAGE_RESOURCE_DATA_ENTRY
				binary.LittleEndian.PutUint32(buf[deOff:], dataOffsets[leafIdx])
				binary.LittleEndian.PutUint32(buf[deOff+4:], uint32(len(lf.Data)))
				relocOffsets = append(relocOffsets, deOff)

				copy(buf[dataOffsets[leafIdx]:], lf.Data)
				leafIdx++
			}
		}
	}

	return buf, relocOffsets
}

func buildAMD64COFF(rsrcData []byte, relocOffsets []uint32) []byte {
	const (
		fileHeaderSize    = 20
		sectionHeaderSize = 40
		relocSize         = 10
		symbolSize        = 18
		machineAMD64      = 0x8664
		relAMD64Addr32NB  = 0x0003
		scnInitialized    = 0x40000040 // IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ
	)

	rawPtr := uint32(fileHeaderSize + sectionHeaderSize)
	relocPtr := rawPtr + uint32(len(rsrcData))
	symPtr := relocPtr + uint32(len(relocOffsets)*relocSize)

	var buf bytes.Buffer
	// COFF File Header (20 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(machineAMD64)) // Machine
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // NumberOfSections
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))            // TimeDateStamp (deterministic)
	_ = binary.Write(&buf, binary.LittleEndian, symPtr)               // PointerToSymbolTable
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))            // NumberOfSymbols
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))            // SizeOfOptionalHeader
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))            // Characteristics

	// Section Header ".rsrc" (40 bytes)
	buf.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // VirtualSize
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // VirtualAddress
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(rsrcData)))    // SizeOfRawData
	_ = binary.Write(&buf, binary.LittleEndian, rawPtr)                   // PointerToRawData
	_ = binary.Write(&buf, binary.LittleEndian, relocPtr)                 // PointerToRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                // PointerToLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(relocOffsets))) // NumberOfRelocations
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))                // NumberOfLinenumbers
	_ = binary.Write(&buf, binary.LittleEndian, uint32(scnInitialized))   // Characteristics

	// Raw .rsrc section bytes
	buf.Write(rsrcData)

	// COFF Relocations (10 bytes each)
	for _, off := range relocOffsets {
		_ = binary.Write(&buf, binary.LittleEndian, off)
		_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // symbol 0 (.rsrc)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(relAMD64Addr32NB))
	}

	// Symbol Table: 1 static section symbol for .rsrc (18 bytes)
	buf.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0)) // Value
	_ = binary.Write(&buf, binary.LittleEndian, int16(1))  // SectionNumber (1-based)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0)) // Type
	buf.WriteByte(3)                                       // IMAGE_SYM_CLASS_STATIC
	buf.WriteByte(0)                                       // NumberOfAuxSymbols

	// Empty String Table (4 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(4))
	return buf.Bytes()
}

func buildVSVersionInfo(meta VersionMetadata) []byte {
	major, minor, patch, build := parseQuadVersion(meta.Version)
	verDisplay := strings.TrimSpace(meta.Version)
	if verDisplay == "" {
		verDisplay = "0.1.0"
	}
	verQuad := fmt.Sprintf("%d.%d.%d.%d", major, minor, patch, build)
	if meta.ProductName == "" {
		meta.ProductName = "Cockpit Digital"
	}
	if meta.FileDescription == "" {
		meta.FileDescription = "Cockpit Digital — Modo Fórmula 1"
	}
	if meta.CompanyName == "" {
		meta.CompanyName = "Cockpit Digital"
	}
	if meta.OriginalFilename == "" {
		meta.OriginalFilename = "cockpit.exe"
	}
	if meta.InternalName == "" {
		meta.InternalName = "cockpit"
	}

	// VS_FIXEDFILEINFO (52 bytes)
	var fixed bytes.Buffer
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0xFEEF04BD))                      // dwSignature
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00010000))                      // dwStrucVersion
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(major)<<16|uint32(minor))         // dwFileVersionMS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(patch)<<16|uint32(build))         // dwFileVersionLS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(major)<<16|uint32(minor))         // dwProductVersionMS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(patch)<<16|uint32(build))         // dwProductVersionLS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x3f))                            // dwFileFlagsMask
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0))                               // dwFileFlags
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00040004))                      // VOS_NT_WINDOWS32
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0x00000001))                      // VFT_APP
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0))                               // dwFileSubtype
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0))                               // dwFileDateMS
	_ = binary.Write(&fixed, binary.LittleEndian, uint32(0))                               // dwFileDateLS

	kvPairs := [][2]string{
		{"CompanyName", meta.CompanyName},
		{"FileDescription", meta.FileDescription},
		{"FileVersion", verQuad},
		{"InternalName", meta.InternalName},
		{"OriginalFilename", meta.OriginalFilename},
		{"ProductName", meta.ProductName},
		{"ProductVersion", verDisplay},
	}
	strChildren := make([][]byte, 0, len(kvPairs))
	for _, kv := range kvPairs {
		valU16 := utf16NullTerminated(kv[1])
		strChildren = append(strChildren, encodeVersionBlock(kv[0], 1, uint16(len(valU16)/2), valU16, nil))
	}
	strTable := encodeVersionBlock("040904b0", 1, 0, nil, strChildren)
	strFileInfo := encodeVersionBlock("StringFileInfo", 1, 0, nil, [][]byte{strTable})

	var transVal bytes.Buffer
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x0409))
	_ = binary.Write(&transVal, binary.LittleEndian, uint16(0x04B0))
	transBlock := encodeVersionBlock("Translation", 0, uint16(transVal.Len()), transVal.Bytes(), nil)
	varFileInfo := encodeVersionBlock("VarFileInfo", 1, 0, nil, [][]byte{transBlock})

	return encodeVersionBlock("VS_VERSION_INFO", 0, uint16(fixed.Len()), fixed.Bytes(), [][]byte{strFileInfo, varFileInfo})
}

func encodeVersionBlock(key string, wType uint16, wValueLength uint16, value []byte, children [][]byte) []byte {
	var buf bytes.Buffer
	// Reserve wLength, wValueLength, wType
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, wValueLength)
	_ = binary.Write(&buf, binary.LittleEndian, wType)
	buf.Write(utf16NullTerminated(key))
	pad4(&buf)
	if len(value) > 0 {
		buf.Write(value)
		pad4(&buf)
	}
	for _, ch := range children {
		pad4(&buf)
		buf.Write(ch)
	}
	out := buf.Bytes()
	binary.LittleEndian.PutUint16(out[0:2], uint16(len(out)))
	return out
}

func utf16NullTerminated(s string) []byte {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, (len(u)+1)*2)
	for i, r := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], r)
	}
	return buf
}

func pad4(buf *bytes.Buffer) {
	for buf.Len()%4 != 0 {
		buf.WriteByte(0)
	}
}

func align4(n uint32) uint32 {
	if rem := n % 4; rem != 0 {
		return n + (4 - rem)
	}
	return n
}

func parseQuadVersion(raw string) (uint16, uint16, uint16, uint16) {
	clean := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if idx := strings.IndexAny(clean, "-+"); idx >= 0 {
		clean = clean[:idx]
	}
	parts := strings.Split(clean, ".")
	var nums [4]uint16
	for i := 0; i < len(parts) && i < 4; i++ {
		if v, err := strconv.Atoi(parts[i]); err == nil && v >= 0 && v <= 65535 {
			nums[i] = uint16(v)
		}
	}
	return nums[0], nums[1], nums[2], nums[3]
}
