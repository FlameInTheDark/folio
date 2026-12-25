package archive

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"testing"
)

type rarTestEntry struct {
	name string
	body []byte
	dir  bool
}

func makeRAR4Block(blockType byte, flags uint16, data []byte) []byte {
	size := 7 + len(data)
	block := make([]byte, size)
	block[2] = blockType
	binary.LittleEndian.PutUint16(block[3:5], flags)
	binary.LittleEndian.PutUint16(block[5:7], uint16(size))
	copy(block[7:], data)
	binary.LittleEndian.PutUint16(block[0:2], uint16(crc32.ChecksumIEEE(block[2:])))
	return block
}

func makeRAR4(t *testing.T, entries []rarTestEntry) []byte {
	return makeRAR4WithFlags(t, entries, 0x0010, 0)
}

func makeRAR4WithFlags(t *testing.T, entries []rarTestEntry, mainFlags, endFlags uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("Rar!\x1a\x07\x00")
	buf.Write(makeRAR4Block(0x73, mainFlags, make([]byte, 6)))
	for _, entry := range entries {
		flags := uint16(0x8000)
		if entry.dir {
			flags |= 0x00e0
		}
		body := entry.body
		if entry.dir {
			body = nil
		}
		data := make([]byte, 4+21+len(entry.name))
		binary.LittleEndian.PutUint32(data[0:4], uint32(len(body)))
		offset := 4
		unpacked := uint32(len(body))
		binary.LittleEndian.PutUint32(data[offset:offset+4], unpacked)
		offset += 4
		data[offset] = 2 // Windows host OS
		offset++
		binary.LittleEndian.PutUint32(data[offset:offset+4], crc32.ChecksumIEEE(body))
		offset += 4
		binary.LittleEndian.PutUint32(data[offset:offset+4], 0) // DOS timestamp
		offset += 4
		data[offset] = 20 // unpack version
		offset++
		data[offset] = 0x30 // store
		offset++
		binary.LittleEndian.PutUint16(data[offset:offset+2], uint16(len(entry.name)))
		offset += 2
		var attributes uint32
		if entry.dir {
			attributes = 0x10
		}
		binary.LittleEndian.PutUint32(data[offset:offset+4], attributes)
		offset += 4
		copy(data[offset:], entry.name)
		buf.Write(makeRAR4Block(0x74, flags, data))
		buf.Write(body)
	}
	buf.Write(makeRAR4Block(0x7b, endFlags, nil))
	return buf.Bytes()
}

func TestParseRAR4StructureAndSkipsBodies(t *testing.T) {
	bigBody := append([]byte("RAR-BIG-BODY-MARKER-"), bytes.Repeat([]byte("y"), 2<<20)...)
	data := makeRAR4(t, []rarTestEntry{
		{name: "docs", dir: true},
		{name: "docs/readme.txt", body: []byte("hello")},
		{name: "docs/images/logo.png", body: []byte("png")},
		{name: "docs/other", dir: true},
		{name: "big.bin", body: bigBody},
	})
	bodyStart := int64(bytes.Index(data, []byte("RAR-BIG-BODY-MARKER-")))
	if bodyStart < 0 {
		t.Fatal("could not locate big body in RAR fixture")
	}
	reader := newTrackingReadSeeker(data)
	structure, err := ParseRAR(context.Background(), reader, int64(len(data)), DefaultLimits())
	if err != nil {
		t.Fatalf("ParseRAR() error = %v", err)
	}
	if structure.Format != string(FormatRAR) {
		t.Fatalf("format = %q", structure.Format)
	}
	if structure.FileCount != 3 || structure.FolderCount != 3 {
		t.Fatalf("counts = files %d folders %d", structure.FileCount, structure.FolderCount)
	}
	paths := map[string]Entry{}
	for _, entry := range structure.Entries {
		paths[entry.Path] = entry
	}
	for _, want := range []string{"docs", "docs/images", "docs/other", "docs/readme.txt", "docs/images/logo.png", "big.bin"} {
		if _, ok := paths[want]; !ok {
			t.Fatalf("missing %q in %+v", want, structure.Entries)
		}
	}
	if paths["big.bin"].SizeBytes != int64(len(bigBody)) {
		t.Fatalf("big.bin size = %d, want %d", paths["big.bin"].SizeBytes, len(bigBody))
	}
	if reader.totalRead() > 64<<10 {
		t.Fatalf("read %d bytes for RAR headers; expected metadata only", reader.totalRead())
	}
	if reader.overlaps(bodyStart+1024, bodyStart+int64(len(bigBody))-1024) {
		t.Fatalf("RAR parser read from the big file body")
	}
}

func TestParseRAR4ErrorsAndLimits(t *testing.T) {
	data := makeRAR4(t, []rarTestEntry{
		{name: "a/1.txt", body: []byte("1")},
		{name: "a/2.txt", body: []byte("2")},
		{name: "b/3.txt", body: []byte("3")},
	})
	structure, err := ParseRAR(context.Background(), bytes.NewReader(data), int64(len(data)), Limits{MaxEntries: 2})
	if err != nil {
		t.Fatalf("ParseRAR() error = %v", err)
	}
	if !structure.Truncated || len(structure.Entries) > 2 {
		t.Fatalf("structure = %+v, want truncated and <= 2 entries", structure)
	}

	empty := makeRAR4(t, nil)
	if _, err := ParseRAR(context.Background(), bytes.NewReader(empty), int64(len(empty)), DefaultLimits()); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty RAR error = %v, want ErrEmpty", err)
	}

	corrupt := append([]byte(nil), data...)
	corrupt[0] ^= 0xff
	if _, err := ParseRAR(context.Background(), bytes.NewReader(corrupt), int64(len(corrupt)), DefaultLimits()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("corrupt RAR error = %v, want ErrInvalid", err)
	}

	encrypted := makeRAR4WithFlags(t, []rarTestEntry{{name: "secret.txt", body: []byte("x")}}, 0x0090, 0)
	if _, err := ParseRAR(context.Background(), bytes.NewReader(encrypted), int64(len(encrypted)), DefaultLimits()); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("encrypted RAR error = %v, want ErrEncrypted", err)
	}

	multi := makeRAR4WithFlags(t, []rarTestEntry{{name: "part.txt", body: []byte("x")}}, 0x0011, 0x0001)
	if _, err := ParseRAR(context.Background(), bytes.NewReader(multi), int64(len(multi)), DefaultLimits()); !errors.Is(err, ErrMultiVolume) {
		t.Fatalf("multi-volume RAR error = %v, want ErrMultiVolume", err)
	}
}
