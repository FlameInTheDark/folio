package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const (
	tarBlockSize         = 512
	maxTarExtensionBytes = 4 << 20
)

type tarOverrides struct {
	pax     map[string]string
	name    string
	hasName bool
}

func ParseTar(ctx context.Context, reader io.ReadSeeker, size int64, limits Limits) (*Structure, error) {
	if reader == nil || size < 0 {
		return nil, ErrInvalid
	}
	if size == 0 {
		return nil, ErrEmpty
	}
	limits = limits.normalized()
	builder := newTreeBuilder(limits)
	readBytes := int64(0)

	readExact := func(offset, n int64) ([]byte, error) {
		if offset < 0 || n < 0 || offset > size || n > size-offset {
			return nil, ErrInvalid
		}
		if n == 0 {
			return nil, nil
		}
		if readBytes+n > limits.MaxMetadataBytes {
			return nil, ErrLimitExceeded
		}
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := reader.Seek(offset, io.SeekStart); err != nil {
			return nil, err
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(reader, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
			}
			return nil, err
		}
		readBytes += n
		return buf, nil
	}

	nextOffset := func(dataStart, logicalSize int64) (int64, error) {
		if logicalSize < 0 || logicalSize > math.MaxInt64-tarBlockSize {
			return 0, ErrInvalid
		}
		padded := (logicalSize + tarBlockSize - 1) / tarBlockSize * tarBlockSize
		if dataStart < 0 || dataStart > size || padded > size-dataStart {
			return 0, ErrInvalid
		}
		return dataStart + padded, nil
	}

	offset := int64(0)
	pending := tarOverrides{}
	globalPAX := map[string]string{}

parseLoop:
	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if offset >= size {
			break
		}
		block, err := readExact(offset, tarBlockSize)
		if err != nil {
			return nil, err
		}
		if allZero(block) {
			break
		}
		if err := validateTarHeader(block); err != nil {
			return nil, err
		}

		rawName := tarString(block[0:100])
		prefix := tarString(block[345:500])
		magic := string(block[257:263])
		if prefix != "" && strings.HasPrefix(magic, "ustar") {
			rawName = prefix + "/" + rawName
		}
		headerSize, ok := parseTarNumber(block[124:136])
		if !ok || headerSize < 0 {
			return nil, ErrInvalid
		}
		typeFlag := block[156]
		dataStart := offset + tarBlockSize

		switch typeFlag {
		case 'x', 'g':
			if headerSize == 0 {
				offset, err = nextOffset(dataStart, 0)
				if err != nil {
					return nil, err
				}
				continue
			}
			if headerSize > maxTarExtensionBytes {
				return nil, ErrLimitExceeded
			}
			data, readErr := readExact(dataStart, headerSize)
			if readErr != nil {
				return nil, readErr
			}
			records, parseErr := parsePAXRecords(data)
			if parseErr != nil {
				return nil, parseErr
			}
			if hasSparsePAX(records) {
				return nil, ErrUnsupported
			}
			if typeFlag == 'x' {
				if pending.pax == nil {
					pending.pax = map[string]string{}
				}
				for key, value := range records {
					pending.pax[key] = value
				}
			} else {
				for key, value := range records {
					globalPAX[key] = value
				}
			}
			offset, err = nextOffset(dataStart, headerSize)
			if err != nil {
				return nil, err
			}
			continue
		case 'L':
			if headerSize > maxTarExtensionBytes {
				return nil, ErrLimitExceeded
			}
			data, readErr := readExact(dataStart, headerSize)
			if readErr != nil {
				return nil, readErr
			}
			name := strings.TrimRight(string(data), "\x00")
			pending.name = name
			pending.hasName = true
			offset, err = nextOffset(dataStart, headerSize)
			if err != nil {
				return nil, err
			}
			continue
		case 'K':
			offset, err = nextOffset(dataStart, headerSize)
			if err != nil {
				return nil, err
			}
			continue
		case 'S':
			return nil, ErrUnsupported
		default:
			if hasSparsePAX(pending.pax) || hasSparsePAX(globalPAX) {
				return nil, ErrUnsupported
			}
			name := rawName
			if pending.hasName {
				name = pending.name
			}
			if value, exists := pending.pax["path"]; exists {
				name = value
			} else if value, exists := globalPAX["path"]; exists {
				name = value
			}
			actualSize := headerSize
			if value, exists := pending.pax["size"]; exists {
				actualSize, err = parsePAXSize(value)
				if err != nil {
					return nil, err
				}
			} else if value, exists := globalPAX["size"]; exists {
				actualSize, err = parsePAXSize(value)
				if err != nil {
					return nil, err
				}
			}
			next, nextErr := nextOffset(dataStart, actualSize)
			if nextErr != nil {
				return nil, nextErr
			}
			if builder.full() {
				builder.truncated = true
				break parseLoop
			}
			kind := "file"
			sizeValue := int64(0)
			switch typeFlag {
			case '5':
				kind = "folder"
			case '0', 0, '7':
				if strings.HasSuffix(name, "/") {
					kind = "folder"
				} else {
					sizeValue = actualSize
				}
			default:
				kind = "file"
			}
			builder.add(name, kind, sizeValue)
			if builder.stopped {
				break parseLoop
			}
			offset = next
			pending = tarOverrides{}
		}
	}
	return builder.build(string(FormatTar))
}

func allZero(data []byte) bool {
	for _, b := range data {
		if b != 0 {
			return false
		}
	}
	return true
}

func validateTarHeader(block []byte) error {
	stored, ok := parseTarNumber(block[148:156])
	if !ok || stored < 0 {
		return ErrInvalid
	}
	var unsigned, signed int64
	for index, b := range block {
		if index >= 148 && index < 156 {
			b = ' '
		}
		unsigned += int64(b)
		signed += int64(int8(b))
	}
	if stored != unsigned && stored != signed {
		return ErrInvalid
	}
	return nil
}

func parseTarNumber(field []byte) (int64, bool) {
	if len(field) == 0 {
		return 0, false
	}
	if field[0]&0x80 != 0 {
		if field[0]&0x40 != 0 {
			return 0, false
		}
		value := uint64(field[0] & 0x3f)
		for _, b := range field[1:] {
			if value > (math.MaxUint64-uint64(b))/256 {
				return 0, false
			}
			value = value<<8 | uint64(b)
		}
		if value > math.MaxInt64 {
			return 0, false
		}
		return int64(value), true
	}
	value := int64(0)
	for _, b := range field {
		if b == 0 || b == ' ' {
			continue
		}
		if b < '0' || b > '7' {
			return 0, false
		}
		digit := int64(b - '0')
		if value > (math.MaxInt64-digit)/8 {
			return 0, false
		}
		value = value*8 + digit
	}
	return value, true
}

func tarString(data []byte) string {
	if index := bytes.IndexByte(data, 0); index >= 0 {
		data = data[:index]
	}
	return string(data)
}

func parsePAXRecords(data []byte) (map[string]string, error) {
	records := make(map[string]string)
	for len(data) > 0 {
		space := bytes.IndexByte(data, ' ')
		if space <= 0 {
			return nil, ErrInvalid
		}
		length, err := strconv.Atoi(string(data[:space]))
		if err != nil || length <= space+1 || length > len(data) {
			return nil, ErrInvalid
		}
		record := data[space+1 : length]
		if len(record) == 0 || record[len(record)-1] != '\n' {
			return nil, ErrInvalid
		}
		record = record[:len(record)-1]
		equals := bytes.IndexByte(record, '=')
		if equals <= 0 {
			return nil, ErrInvalid
		}
		records[string(record[:equals])] = string(record[equals+1:])
		data = data[length:]
	}
	return records, nil
}

func hasSparsePAX(records map[string]string) bool {
	for key := range records {
		if strings.HasPrefix(key, "GNU.sparse.") {
			return true
		}
	}
	return false
}

func parsePAXSize(value string) (int64, error) {
	size, err := strconv.ParseInt(value, 10, 64)
	if err != nil || size < 0 {
		return 0, ErrInvalid
	}
	return size, nil
}
