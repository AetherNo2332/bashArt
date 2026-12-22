package common

import (
	"errors"
	"strconv"
	"strings"
)

// FormatFen renders integer cents as a two-decimal yuan string using integer
// arithmetic only. It accepts non-negative cents.
func FormatFen(cents int64) string {
	if cents < 0 {
		return "0.00"
	}
	return strconv.FormatInt(cents/100, 10) + "." + pad2(cents%100)
}

func pad2(value int64) string {
	if value < 10 {
		return "0" + strconv.FormatInt(value, 10)
	}
	return strconv.FormatInt(value, 10)
}

// ParseYuanToFen parses a decimal yuan string into integer cents without
// floating point. At most two fractional digits are accepted.
func ParseYuanToFen(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, errors.New("invalid amount")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 {
		return 0, errors.New("invalid amount")
	}
	yuan, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || yuan > (1<<63-1)/100 {
		return 0, errors.New("invalid amount")
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > 2 {
		return 0, errors.New("invalid amount precision")
	}
	fraction += strings.Repeat("0", 2-len(fraction))
	fen, err := strconv.ParseInt(fraction, 10, 64)
	if err != nil {
		return 0, errors.New("invalid amount")
	}
	if yuan > (1<<63-1-fen)/100 {
		return 0, errors.New("invalid amount overflow")
	}
	return yuan*100 + fen, nil
}
