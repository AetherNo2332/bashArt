package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"yingce/backend/internal/canvas/capability"
)

// Export the builtin canvas capability contract without starting the server.
//
// 一次 BuildManifest 产出三份静态产物：全量 capability golden（含 21 个类型的字段表）、
// 首屏 document contract（只有 schemaVersion/hash/documentFields/taskContract）与
// 节点尺寸/标签小表（schemaVersion/hash/nodes{label,defaultSize,inputKind}）。
// 三者必须来自同一次构建，否则各子集与全量 golden 会各自漂移。
func main() {
	output := flag.String("output", "", "destination JSON file; stdout when omitted")
	documentOutput := flag.String("document-output", "", "optional destination JSON file for the first-paint document contract subset")
	nodeSpecOutput := flag.String("node-spec-output", "", "optional destination JSON file for the node label/defaultSize/inputKind subset")
	flag.Parse()

	manifest := capability.BuildManifest(capability.BuiltinRegistry())
	if err := writeManifest(*output, func() ([]byte, error) { return capability.MarshalManifest(manifest) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *documentOutput != "" {
		if err := writeManifest(*documentOutput, func() ([]byte, error) { return capability.MarshalDocumentContract(manifest) }); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *nodeSpecOutput == "" {
		return
	}
	if err := writeManifest(*nodeSpecOutput, func() ([]byte, error) { return capability.MarshalNodeSpecTable(manifest) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// writeManifest indents, terminates with a newline, then writes to path or stdout.
func writeManifest(path string, marshal func() ([]byte, error)) error {
	raw, err := marshal()
	if err != nil {
		return err
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err != nil {
		return err
	}
	body := append(formatted.Bytes(), '\n')
	if path == "" {
		_, err = os.Stdout.Write(body)
		return err
	}
	return os.WriteFile(path, body, 0o644)
}
