package infra

import (
	"io"
	"strconv"
	"strings"
)

// MaxBufferedReadSize bounds a non-seekable streaming read that has to be
// buffered in memory. The whole object is never held for a streaming response;
// above this bound the read fails closed instead of letting an unbounded body
// flow through.
const MaxBufferedReadSize int64 = 64 << 20

// ParseRange parses one RFC 7231 byte-range spec ("bytes=start-end",
// "bytes=start-", "bytes=-suffix") against total object bytes. ok=false when
// the spec is malformed or unsatisfiable. On success start is the inclusive
// first byte; length is the clamped range length, and length <= 0 means read
// from start to EOF.
func ParseRange(header string, total int64) (start, length int64, ok bool) {
	if total <= 0 || !strings.HasPrefix(header, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes="))
	dash := strings.Index(spec, "-")
	if dash < 0 {
		return 0, 0, false
	}
	left, right := spec[:dash], spec[dash+1:]
	switch {
	case left == "" && right != "":
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		start = total - suffix
		if start < 0 {
			start = 0
		}
		length = total - start
	case right == "":
		s, err := strconv.ParseInt(left, 10, 64)
		if err != nil || s < 0 {
			return 0, 0, false
		}
		start = s
		length = 0 // to EOF
	default:
		s, err1 := strconv.ParseInt(left, 10, 64)
		e, err2 := strconv.ParseInt(right, 10, 64)
		if err1 != nil || err2 != nil || s < 0 || e < s {
			return 0, 0, false
		}
		start = s
		if e >= total {
			e = total - 1
		}
		length = e - s + 1
	}
	if start >= total {
		return 0, 0, false
	}
	return start, length, true
}

// parseContentRangeTotal reads the total object size from a Content-Range
// header ("bytes start-end/total"). It returns -1 when the header is absent or
// unparseable, so the caller can report an unknown size instead of guessing.
func parseContentRangeTotal(header string) int64 {
	header = strings.TrimSpace(header)
	if header == "" {
		return -1
	}
	slash := strings.LastIndex(header, "/")
	if slash < 0 {
		return -1
	}
	total, err := strconv.ParseInt(strings.TrimSpace(header[slash+1:]), 10, 64)
	if err != nil || total < 0 {
		return -1
	}
	return total
}

// sectionReadCloser adapts a seekable reader plus its underlying closer (a
// file or SDK object) to io.ReadCloser. The section reader enforces the range
// bounds; closing releases the underlying handle.
type sectionReadCloser struct {
	reader io.ReadSeeker
	closer io.Closer
}

func (c *sectionReadCloser) Read(p []byte) (int, error) { return c.reader.Read(p) }
func (c *sectionReadCloser) Close() error               { return c.closer.Close() }

// clampRange resolves the requested start/length against the known object
// size: negative start clamps to 0, an out-of-range start reports
// unsatisfiable, and a length that runs past EOF clamps to the object tail.
// length <= 0 means to EOF.
func clampRange(start, length, size int64) (int64, int64, bool) {
	if size <= 0 {
		return start, length, true
	}
	if start < 0 {
		start = 0
	}
	if start >= size {
		return 0, 0, false
	}
	if length <= 0 || start+length > size {
		length = size - start
	}
	return start, length, true
}
