package printdata

import (
	"bytes"
	"encoding/binary"
	"strings"
)

const uel = "\x1b%-12345X"

type JobKind uint8

const (
	UnframedJob JobKind = iota
	CompleteJob
	IncompleteJob
	PJLStatusQuery
)

// InspectJob checks framing without modifying the bytes sent to the printer.
func InspectJob(data []byte) JobKind {
	payload, hasPJL, statusOnly := pjlPrefix(data)
	if len(payload) == 0 && (statusOnly || !hasPJL && bytes.Contains(data, []byte(uel))) {
		return PJLStatusQuery
	}
	switch {
	case bytes.HasPrefix(payload, []byte("JZJZ")):
		return inspectZjStream(payload[4:], binary.BigEndian)
	case bytes.HasPrefix(payload, []byte("ZJZJ")):
		return inspectZjStream(payload[4:], binary.LittleEndian)
	case hasClosingUEL(payload):
		return CompleteJob
	case hasPJL:
		return IncompleteJob
	default:
		return UnframedJob
	}
}

func hasClosingUEL(payload []byte) bool {
	end := bytes.LastIndex(payload, []byte(uel))
	if end <= 0 {
		return false
	}
	trailer := bytes.TrimSpace(payload[end+len(uel):])
	if len(trailer) == 0 {
		return true
	}
	fields := bytes.Fields(trailer)
	return len(fields) >= 2 && !bytes.ContainsAny(trailer, "\r\n") &&
		bytes.EqualFold(fields[0], []byte("@PJL")) && bytes.EqualFold(fields[1], []byte("EOJ"))
}

// pjlPrefix returns the first byte of printer-language data after PJL lines.
// A stream is status-only if it consists solely of complete status requests
// and optional UEL separators.
func pjlPrefix(data []byte) (payload []byte, hasPJL, statusOnly bool) {
	statusOnly = true
	for {
		data = bytes.TrimLeft(data, " \t\r\n")
		if bytes.HasPrefix(data, []byte(uel)) {
			data = data[len(uel):]
			continue
		}
		if len(data) < 4 || !bytes.EqualFold(data[:4], []byte("@PJL")) ||
			(len(data) > 4 && !bytes.ContainsRune([]byte(" \t\r\n"), rune(data[4]))) {
			return data, hasPJL, hasPJL && statusOnly
		}
		hasPJL = true
		line, rest, ended := bytes.Cut(data, []byte{'\n'})
		if !ended {
			return data, true, false
		}
		fields := strings.Fields(string(line[4:]))
		if len(fields) == 0 {
			statusOnly = false
			data = rest
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "ENTER":
			return rest, true, false
		case "INFO", "INQUIRE", "DINQUIRE", "ECHO":
			statusOnly = statusOnly && len(fields) > 1
		default:
			statusOnly = false
		}
		data = rest
	}
}

// A ZjStream document ends on a complete END_DOC record. Inspect record sizes
// so that a marker inside compressed page data cannot stand in for the end.
func inspectZjStream(data []byte, order binary.ByteOrder) JobKind {
	const headerSize = 16
	const startDoc, endDoc = 0, 1
	if len(data) < headerSize || order.Uint32(data[4:8]) != startDoc {
		return IncompleteJob
	}
	for len(data) >= headerSize {
		size := int64(order.Uint32(data[:4]))
		if size < headerSize || size > int64(len(data)) || string(data[14:16]) != "ZZ" {
			return IncompleteJob
		}
		recordType := order.Uint32(data[4:8])
		data = data[int(size):]
		if recordType == endDoc {
			remaining, _, _ := pjlPrefix(data)
			if len(remaining) == 0 {
				return CompleteJob
			}
			return IncompleteJob
		}
	}
	return IncompleteJob
}
