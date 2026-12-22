package wechat

import (
	"bytes"
	"encoding/csv"
	"strings"
)

func readCSV(raw []byte) ([][]string, error) {
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	return reader.ReadAll()
}

func findHeader(rows [][]string, required []string) (int, map[string]int) {
	for index, row := range rows {
		columns := make(map[string]int, len(row))
		for column, value := range row {
			columns[normalizeCell(value)] = column
		}
		ok := true
		for _, field := range required {
			if _, exists := columns[field]; !exists {
				ok = false
				break
			}
		}
		if ok {
			return index, columns
		}
	}
	return -1, nil
}

func firstColumn(columns map[string]int, names ...string) int {
	for _, name := range names {
		if column, ok := columns[name]; ok {
			return column
		}
	}
	return -1
}

func getCell(row []string, column int) string {
	if column < 0 || column >= len(row) {
		return ""
	}
	return normalizeCell(row[column])
}

func normalizeCell(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "\ufeff"))
	value = strings.TrimSpace(strings.TrimPrefix(value, "`"))
	return strings.TrimSpace(strings.TrimPrefix(value, "'"))
}
