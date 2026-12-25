package archive

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"recursiveai.org/go/onearchive/sevenzip"
)

type sevenzipTestEntry struct {
	name string
	body []byte
	dir  bool
}

func make7zFixture(t *testing.T, entries []sevenzipTestEntry, opts ...sevenzip.WriterOption) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := sevenzip.NewWriter(&buf, opts...)
	for _, entry := range entries {
		header := &sevenzip.Header{Name: entry.name}
		if entry.dir {
			header.Type = sevenzip.TypeDir
			if err := writer.Add(header, nil); err != nil {
				t.Fatalf("Add(%q) error = %v", entry.name, err)
			}
			continue
		}
		header.Type = sevenzip.TypeFile
		if err := writer.Add(header, entry.body); err != nil {
			t.Fatalf("Add(%q) error = %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return buf.Bytes()
}

func pseudoRandomBytes(size int) []byte {
	out := make([]byte, size)
	state := uint32(0x12345678)
	for index := range out {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		out[index] = byte(state)
	}
	return out
}

func TestParse7zStructureAndSkipsBodies(t *testing.T) {
	bigBody := pseudoRandomBytes(2 << 20)
	for _, test := range []struct {
		name string
		opts []sevenzip.WriterOption
	}{
		{name: "encoded header", opts: []sevenzip.WriterOption{sevenzip.WithMethod(sevenzip.Copy)}},
		{name: "plain header", opts: []sevenzip.WriterOption{sevenzip.WithMethod(sevenzip.Copy), sevenzip.WithoutHeaderEncoding()}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := make7zFixture(t, []sevenzipTestEntry{
				{name: "docs", dir: true},
				{name: "docs/readme.md", body: []byte("hello")},
				{name: "implicit/images/logo.png", body: []byte("png")},
				{name: "docs/empty", dir: true},
				{name: "big.bin", body: bigBody},
			}, test.opts...)
			if len(data) < len(bigBody)/2 {
				t.Fatalf("fixture size = %d, expected large archive", len(data))
			}
			reader := newTrackingReaderAt(data)
			structure, err := Parse7z(context.Background(), reader, int64(len(data)), DefaultLimits())
			if err != nil {
				t.Fatalf("Parse7z() error = %v", err)
			}
			if structure.Format != string(Format7z) {
				t.Fatalf("format = %q", structure.Format)
			}
			if structure.FileCount != 3 || structure.FolderCount != 4 {
				t.Fatalf("counts = files %d folders %d", structure.FileCount, structure.FolderCount)
			}
			paths := map[string]Entry{}
			for _, entry := range structure.Entries {
				paths[entry.Path] = entry
			}
			for _, want := range []string{"docs", "docs/empty", "docs/readme.md", "implicit", "implicit/images", "implicit/images/logo.png", "big.bin"} {
				if _, ok := paths[want]; !ok {
					t.Fatalf("missing %q in %+v", want, structure.Entries)
				}
			}
			if paths["big.bin"].SizeBytes != int64(len(bigBody)) {
				t.Fatalf("big.bin size = %d, want %d", paths["big.bin"].SizeBytes, len(bigBody))
			}
			if reader.total > 256<<10 {
				t.Fatalf("read %d bytes for 7z header (%d byte archive); expected metadata only", reader.total, len(data))
			}
		})
	}
}

func TestParse7zErrorsAndLimits(t *testing.T) {
	data := make7zFixture(t, []sevenzipTestEntry{
		{name: "a/1.txt", body: []byte("1")},
		{name: "a/2.txt", body: []byte("2")},
		{name: "b/3.txt", body: []byte("3")},
	}, sevenzip.WithMethod(sevenzip.Copy))
	structure, err := Parse7z(context.Background(), bytes.NewReader(data), int64(len(data)), Limits{MaxEntries: 2})
	if err != nil {
		t.Fatalf("Parse7z() error = %v", err)
	}
	if !structure.Truncated || len(structure.Entries) > 2 {
		t.Fatalf("structure = %+v, want truncated and <= 2 entries", structure)
	}

	empty := make7zFixture(t, nil)
	if _, err := Parse7z(context.Background(), bytes.NewReader(empty), int64(len(empty)), DefaultLimits()); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty 7z error = %v, want ErrEmpty", err)
	}
	if _, err := Parse7z(context.Background(), bytes.NewReader([]byte("not a 7z archive")), 17, DefaultLimits()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid 7z error = %v, want ErrInvalid", err)
	}
	if _, err := Parse7z(context.Background(), bytes.NewReader(data), int64(len(data)), Limits{MaxHeaderBytes: 8}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("7z header limit error = %v, want ErrLimitExceeded", err)
	}

	encrypted := make7zFixture(t, []sevenzipTestEntry{{name: "secret.txt", body: []byte("secret")}},
		sevenzip.WithMethod(sevenzip.Copy), sevenzip.WithEncryption("password"))
	if _, err := Parse7z(context.Background(), bytes.NewReader(encrypted), int64(len(encrypted)), DefaultLimits()); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("encrypted 7z error = %v, want ErrEncrypted", err)
	}
}
