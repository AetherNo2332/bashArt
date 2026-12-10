package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"yingce/backend/cmd/server/bootstrap"
)

// Export the runtime catalog without starting the server or executing tests.
func main() {
	output := flag.String("output", "", "destination JSON file; stdout when omitted")
	flag.Parse()
	catalog, err := bootstrap.ToolCatalog()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, err := catalog.Artifact()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var formatted bytes.Buffer
	err = json.Indent(&formatted, raw, "", "  ")
	body := formatted.Bytes()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	body = append(body, '\n')
	if *output == "" {
		_, err = os.Stdout.Write(body)
	} else {
		err = os.WriteFile(*output, body, 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
