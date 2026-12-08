// Command media-boundary-audit reports existing media touchpoints without gating CI.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

func main() {
	root := flag.String("root", "..", "repository root (default for invocation from backend)")
	format := flag.String("format", "json", "json, csv, or ingest-baseline")
	baselinePath := flag.String("baseline", "", "optional frozen media.ingest snapshot")
	flag.Parse()

	if err := run(*root, *format, *baselinePath, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root, format, baselinePath string, out io.Writer) error {
	switch format {
	case "json", "csv", "ingest-baseline":
	default:
		return fmt.Errorf("unknown audit format %q", format)
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	baseline, err := loadBaseline(baselinePath)
	if err != nil {
		return err
	}
	points, err := scanBackend(filepath.Join(root, "backend"))
	if err != nil {
		return err
	}
	if format == "ingest-baseline" {
		return writeJSON(out, snapshot(points))
	}

	frontend, err := scanFrontend(root)
	if err != nil {
		return err
	}
	points = append(points, frontend...)
	sortTouchpoints(points)
	markBaseline(points, baseline)
	if format == "csv" {
		return writeCSV(out, points)
	}
	return writeJSON(out, points)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func writeCSV(out io.Writer, points []touchpoint) error {
	writer := csv.NewWriter(out)
	if err := writer.Write([]string{"capability", "symbol", "file", "line", "owner", "inBaseline"}); err != nil {
		return err
	}
	for _, point := range points {
		if err := writer.Write([]string{
			point.Capability, point.Symbol, point.File, strconv.Itoa(point.Line),
			strconv.FormatBool(point.Owner), strconv.FormatBool(point.InBaseline),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
