package archive

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type tarTestEntry struct {
	name     string
	body     []byte
	typeFlag byte
	linkname string
	format   tar.Format
}

func makeTar(t *testing.T, entries []tarTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	for _, entry := range entries {
		typeFlag := entry.typeFlag
		if typeFlag == 0 {
			typeFlag = tar.TypeReg
		}
		format := entry.format
		if format == 0 {
			format = tar.FormatPAX
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0o644,
			Size:     int64(len(entry.body)),
			Typeflag: typeFlag,
			Linkname: entry.linkname,
			Format:   format,
		}
		if typeFlag == tar.TypeDir {
			header.Size = 0
			header.Mode = 0o755
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader(%q) error = %v", entry.name, err)
		}
		if typeFlag != tar.TypeDir && len(entry.body) > 0 {
			if _, err := writer.Write(entry.body); err != nil {
				t.Fatalf("Write(%q) error = %v", entry.name, err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return buf.Bytes()
}

func TestParseTarStructureAndSkipsBodies(t *testing.T) {
	bigBody := append([]byte("BIG-BODY-MARKER-"), bytes.Repeat([]byte("x"), 2<<20)...)
	data := makeTar(t, []tarTestEntry{
		{name: "docs/", typeFlag: tar.TypeDir},
		{name: "docs/readme.md", body: []byte("hello")},
		{name: "docs/images/logo.png", body: []byte("png")},
		{name: "big.bin", body: bigBody},
		{name: "docs/link", typeFlag: tar.TypeSymlink, linkname: "readme.md"},
	})
	bodyStart := int64(bytes.Index(data, []byte("BIG-BODY-MARKER-")))
	if bodyStart < 0 {
		t.Fatal("could not locate big file body in fixture")
	}
	reader := newTrackingReadSeeker(data)
	structure, err := ParseTar(context.Background(), reader, int64(len(data)), DefaultLimits())
	if err != nil {
		t.Fatalf("ParseTar() error = %v", err)
	}
	if structure.Format != string(FormatTar) {
		t.Fatalf("format = %q", structure.Format)
	}
	if structure.FileCount != 4 || structure.FolderCount != 2 {
		t.Fatalf("counts = files %d folders %d", structure.FileCount, structure.FolderCount)
	}
	paths := map[string]Entry{}
	for _, entry := range structure.Entries {
		paths[entry.Path] = entry
	}
	for _, want := range []string{"docs", "docs/images", "docs/readme.md", "docs/images/logo.png", "big.bin", "docs/link"} {
		if _, ok := paths[want]; !ok {
			t.Fatalf("missing %q in %+v", want, structure.Entries)
		}
	}
	if paths["big.bin"].SizeBytes != int64(len(bigBody)) {
		t.Fatalf("big.bin size = %d, want %d", paths["big.bin"].SizeBytes, len(bigBody))
	}
	if paths["docs/link"].SizeBytes != 0 {
		t.Fatalf("symlink size = %d, want 0", paths["docs/link"].SizeBytes)
	}
	if reader.totalRead() > 64<<10 {
		t.Fatalf("read %d bytes for tar metadata; expected only headers", reader.totalRead())
	}
	if reader.overlaps(bodyStart, bodyStart+int64(len(bigBody))) {
		t.Fatalf("tar parser read bytes from a file body at offset %d", bodyStart)
	}
}

func TestParseTarLongNames(t *testing.T) {
	longPAX := strings.Repeat("pax-folder/", 15) + "long-file.txt"
	longGNU := strings.Repeat("gnu-folder/", 15) + "long-file.txt"
	cases := []struct {
		name   string
		format tar.Format
		path   string
	}{
		{name: "pax", format: tar.FormatPAX, path: longPAX},
		{name: "gnu", format: tar.FormatGNU, path: longGNU},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			data := makeTar(t, []tarTestEntry{{name: test.path, body: []byte("content"), format: test.format}})
			structure, err := ParseTar(context.Background(), bytes.NewReader(data), int64(len(data)), DefaultLimits())
			if err != nil {
				t.Fatalf("ParseTar() error = %v", err)
			}
			found := false
			for _, entry := range structure.Entries {
				if entry.Path == test.path && entry.Kind == "file" {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing long path %q in %+v", test.path, structure.Entries)
			}
		})
	}
}

func TestParseTarErrorsAndLimits(t *testing.T) {
	data := makeTar(t, []tarTestEntry{
		{name: "a/1.txt", body: []byte("1")},
		{name: "a/2.txt", body: []byte("2")},
		{name: "b/3.txt", body: []byte("3")},
	})
	structure, err := ParseTar(context.Background(), bytes.NewReader(data), int64(len(data)), Limits{MaxEntries: 2})
	if err != nil {
		t.Fatalf("ParseTar() error = %v", err)
	}
	if !structure.Truncated || len(structure.Entries) > 2 {
		t.Fatalf("structure = %+v, want truncated and <= 2 entries", structure)
	}

	empty := make([]byte, 1024)
	if _, err := ParseTar(context.Background(), bytes.NewReader(empty), int64(len(empty)), DefaultLimits()); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty tar error = %v, want ErrEmpty", err)
	}
	invalid := append([]byte(nil), data...)
	invalid[0] ^= 0xff
	if _, err := ParseTar(context.Background(), bytes.NewReader(invalid), int64(len(invalid)), DefaultLimits()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid tar error = %v, want ErrInvalid", err)
	}
	if _, err := ParseTar(context.Background(), bytes.NewReader(data[:100]), 100, DefaultLimits()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("truncated tar error = %v, want ErrInvalid", err)
	}
}

func TestParseTarPAXSizeOverride(t *testing.T) {
	// A PAX extended header whose size record overrides the following regular
	// header's size field.
	body := []byte("pax-size-body")
	paxData := []byte("11 size=13\n")
	var buf bytes.Buffer
	writeBlock := func(name string, size int64, typeFlag byte, payload []byte) {
		header := make([]byte, tarBlockSize)
		copy(header[0:100], name)
		copy(header[100:108], "0000644\x00")
		copy(header[108:116], "0000000\x00")
		copy(header[116:124], "0000000\x00")
		formatTarOctal(header[124:136], size)
		copy(header[136:148], "00000000000\x00")
		for i := 148; i < 156; i++ {
			header[i] = ' '
		}
		header[156] = typeFlag
		copy(header[257:263], "ustar\x00")
		copy(header[263:265], "00")
		var sum int64
		for _, b := range header {
			sum += int64(b)
		}
		formatTarOctal(header[148:156], sum)
		buf.Write(header)
		if _, err := buf.Write(payload); err != nil {
			t.Fatal(err)
		}
		if rem := len(payload) % tarBlockSize; rem != 0 {
			buf.Write(make([]byte, tarBlockSize-rem))
		}
	}
	writeBlock("PaxHeaders/size", int64(len(paxData)), 'x', paxData)
	writeBlock("file.txt", 0, '0', body)
	buf.Write(make([]byte, 1024))

	structure, err := ParseTar(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()), DefaultLimits())
	if err != nil {
		t.Fatalf("ParseTar() error = %v", err)
	}
	for _, entry := range structure.Entries {
		if entry.Path == "file.txt" {
			if entry.SizeBytes != 13 {
				t.Fatalf("file size = %d, want 13", entry.SizeBytes)
			}
			return
		}
	}
	t.Fatalf("file.txt missing from %+v", structure.Entries)
}

func formatTarOctal(dst []byte, value int64) {
	for i := len(dst) - 2; i >= 0; i-- {
		dst[i] = byte('0' + value&7)
		value >>= 3
	}
	dst[len(dst)-1] = 0
}
