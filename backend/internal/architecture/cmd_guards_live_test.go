package architecture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteReviewedCmdCompositionBaseline(t *testing.T) {
	if os.Getenv("ARCH_WRITE_REVIEWED_CMD_BASELINE") != "1" {
		t.Skip("reviewed initial guard introduction only")
	}
	metrics, err := Scan(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	b := Baseline{Version: 1, Allowances: []Allowance{}}
	for _, f := range metrics {
		if isCmdCompositionMetric(f) {
			b.Allowances = append(b.Allowances, Allowance{ID: f.ID, Max: f.Value, Reason: "G5-G8 initial bootstrap debt at 9dfaaf359; remove with owning domain extraction"})
		}
	}
	body, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("cmd_composition_ratchet.json", append(body, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d reviewed cmd allowances", len(b.Allowances))
}

func TestWorkspaceCmdGuards(t *testing.T) {
	root := filepath.Join("..", "..")
	body, err := os.ReadFile("cmd_composition_ratchet.json")
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := DecodeCmdCompositionBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCmdComposition(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatal(FormatFindings(findings))
	}
	body, err = os.ReadFile("cmd_bootstrap_shrink_baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	shrink, err := DecodeCmdBootstrapShrinkBaseline(body)
	if err != nil {
		t.Fatal(err)
	}
	findings, err = CheckCmdBootstrapShrink(root, shrink)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatal(FormatFindings(findings))
	}
}
