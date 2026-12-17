// Command export-agent-tool-schema renders agent/harness/TOOL_SCHEMA.json from
// the same explicit provider registration the server assembles. It opens no
// database, reads no environment and needs no network.
//
// Run it from the backend module root (the default output path is relative to
// it):   go run ./cmd/export-agent-tool-schema
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"bashart/backend/assembly"
	"bashart/backend/capability/agent/route"
)

const defaultOut = "../agent/harness/TOOL_SCHEMA.json"

func render() ([]byte, int, error) {
	catalog, err := route.New(route.Deps{Providers: assembly.AgentToolProviders()})
	if err != nil {
		return nil, 0, err
	}
	body, err := route.ExportSchema(catalog.Catalog())
	if err != nil {
		return nil, 0, err
	}
	return body, len(catalog.Catalog()), nil
}

func run(out string) error {
	body, count, err := render()
	if err != nil {
		return err
	}
	if dir := filepath.Dir(out); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(out, body, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d tools)\n", out, count)
	return nil
}

func main() {
	out := flag.String("out", defaultOut, "output path for the tool schema document")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintln(os.Stderr, "export-agent-tool-schema:", err)
		os.Exit(1)
	}
}
