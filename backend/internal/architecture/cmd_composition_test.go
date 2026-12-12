package architecture

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCmdCompositionCountsEveryStructField(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/step42_compose.go": `package main
type Embedded struct{}
type Other struct{}
type ProcessDependencies struct {
	Database, Cache, Queue, Models, Assets, Auth, Tasks, Agent, Billing int
	Embedded
	*Other
}
type PayloadAlias = struct { A, B, C, D, E, F, G, H, I, J, K int }
type ExactlyTen struct { A, B, C, D, E, F, G, H, I, J int }
var Settings struct {
	Nested struct { A, B, C, D, E, F, G, H, I, J, K int }
}
func Compose() {
	type LocalDependencies struct { A, B, C, D, E, F, G, H, I, J, K int }
	_ = struct { A, B, C, D, E, F, G, H, I, J, K int }{}
}
`,
		"cmd/server/bootstrap/nested/adapter.go": "package nested\ntype Dependencies struct { A, B, C, D, E, F, G, H, I, J, K int }\n",
		"cmd/other/ignored.go":                   "package other\ntype Dependencies struct { A, B, C, D, E, F, G, H, I, J, K int }\n",
		"cmd/server/ignored_test.go":             "not valid Go",
		"cmd/server/testdata/ignored.go":         "not valid Go",
	})
	got := mustScanCmdComposition(t, root)
	wantIDs := []string{
		"cmd/server/bootstrap/nested/adapter.go:type:Dependencies:struct:1:cmd_god_struct",
		"cmd/server/step42_compose.go:func:Compose:struct:1:cmd_god_struct",
		"cmd/server/step42_compose.go:func:Compose:type:LocalDependencies:struct:1:cmd_god_struct",
		"cmd/server/step42_compose.go:type:PayloadAlias:struct:1:cmd_god_struct",
		"cmd/server/step42_compose.go:type:ProcessDependencies:struct:1:cmd_god_struct",
		"cmd/server/step42_compose.go:var:Settings:struct:2:cmd_god_struct",
	}
	if len(got) != len(wantIDs) {
		t.Fatalf("want %d struct findings, got %+v", len(wantIDs), got)
	}
	for i, finding := range got {
		if finding.ID != wantIDs[i] || finding.Rule != "cmd_god_struct" || finding.Value != 11 || finding.Limit != 10 {
			t.Fatalf("finding %d: got %+v, want ID %s with 11 fields", i, finding, wantIDs[i])
		}
	}
	file := filepath.Join(root, "cmd", "server", "step42_compose.go")
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append([]byte("// unrelated line shift\n\n"), body...), 0o600); err != nil {
		t.Fatal(err)
	}
	if shifted := mustScanCmdComposition(t, root); !reflect.DeepEqual(got, shifted) {
		t.Fatalf("line shift changed stable IDs: before=%+v after=%+v", got, shifted)
	}
}

func TestCmdCompositionAggregatesPackageReceiverMethods(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/step15_dependencies.go": `package bootstrap
type QueueAdapter[T any] struct{}
type PairAdapter[K comparable, V any] struct{}
type Host struct{}
type HostAlias = Host
type NarrowAdapter struct{}
func (QueueAdapter[T]) Read() {}
func (*QueueAdapter[T]) Write() {}
func (PairAdapter[K, V]) Read() {}
func (*PairAdapter[K, V]) Write() {}
func (Host) Start() {}
func (HostAlias) Stop() {}
`,
		"cmd/server/bootstrap/cloud_agent_adapters.go": `package bootstrap
func (QueueAdapter[T]) Load() {}
func (*QueueAdapter[T]) Save() {}
func (PairAdapter[K, V]) Load() {}
func (*PairAdapter[K, V]) Save() {}
`,
		"cmd/server/bootstrap/step99_more.go": `package bootstrap
func (QueueAdapter[T]) Delete() {}
func (*QueueAdapter[T]) Close() {}
func (PairAdapter[K, V]) Delete() {}
func (*PairAdapter[K, V]) Close() {}
func (NarrowAdapter) One() {}
func (NarrowAdapter) Two() {}
func (NarrowAdapter) Three() {}
func (NarrowAdapter) Four() {}
func (NarrowAdapter) Five() {}
`,
		"cmd/server/bootstrap/ignored_test.go":  "package bootstrap\nfunc (Host) TestOnly() {}\n",
		"cmd/server/bootstrap/child/ignored.go": "package child\ntype QueueAdapter struct{}\nfunc (QueueAdapter) One() {}\n",
		"cmd/server/adapter.go":                 "package main\ntype Host struct{}\nfunc (Host) OutsideBootstrap() {}\n",
	})
	got := mustScanCmdComposition(t, root)
	if len(got) != 3 {
		t.Fatalf("want Host and two generic receivers, got %+v", got)
	}
	want := map[string]int{"Host": 2, "PairAdapter": 6, "QueueAdapter": 6}
	for name, count := range want {
		id := "cmd/server/bootstrap:receiver:" + name + ":cmd_receiver_methods"
		found := false
		for _, finding := range got {
			if finding.ID == id && finding.Rule == "cmd_receiver_methods" && finding.Value == count && finding.Limit == 5 {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %s=%d in %+v", name, count, got)
		}
	}
}

func TestCmdCompositionHostRatchetBelowThresholdThroughRemoval(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/host.go": "package bootstrap\ntype Host struct{}\nfunc (Host) Start() {}\n",
	})
	baseline := Baseline{Version: 1, Allowances: []Allowance{{ID: cmdBootstrapHostMethodsID, Max: 2, Reason: "existing Host coupling"}}}
	assertCmdCompositionCheck(t, root, baseline, "stale_baseline", 1)
	baseline.Allowances[0].Max = 1
	assertCmdCompositionCheck(t, root, baseline, "", 0)
	assertCmdCompositionCheck(t, root, Baseline{Version: 1}, "cmd_receiver_methods", 1)
	file := filepath.Join(root, "cmd", "server", "bootstrap", "host.go")
	if err := os.WriteFile(file, []byte("package bootstrap\ntype Host struct{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCmdCompositionCheck(t, root, baseline, "stale_baseline", 0)
	baseline.Allowances[0].Max = 0
	assertCmdCompositionCheck(t, root, baseline, "", 0)
	if err := os.WriteFile(file, []byte("package bootstrap\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCmdCompositionCheck(t, root, baseline, "stale_baseline", 0)
	assertCmdCompositionCheck(t, root, Baseline{Version: 1}, "", 0)
}

func TestCmdCompositionNestedReceiversStayPackageScoped(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/root.go": `package bootstrap
type Host struct{}
type Adapter struct{}
type Alias = Adapter
func (Alias) RootOnly() {}
`,
		"cmd/server/bootstrap/media/step01_adapter.go": `package media
type Adapter[T any] struct{}
type Alias[T any] = Adapter[T]
type Host struct{}
func (Adapter[T]) Read() {}
func (*Alias[T]) Write() {}
func (Adapter[T]) Load() {}
func (Host) Start() {}
`,
		"cmd/server/bootstrap/media/step02_adapter.go": `package media
func (*Adapter[T]) Save() {}
func (Alias[T]) Delete() {}
func (*Adapter[T]) Close() {}
`,
		"cmd/server/bootstrap/tasks/deep/adapter.go": `package deep
type Adapter struct{}
type OtherAdapter struct{}
type Alias = OtherAdapter
type Host struct{}
func (Adapter) Read() {}
func (*Adapter) Write() {}
func (Adapter) Load() {}
func (*Adapter) Save() {}
func (Adapter) Delete() {}
func (Alias) Start() {}
func (Alias) Stop() {}
func (Host) Read() {}
func (*Host) Write() {}
func (Host) Load() {}
func (*Host) Save() {}
func (Host) Delete() {}
func (*Host) Close() {}
`,
		"cmd/server/bootstrap/media/adapter_test.go": "package media\nfunc (Adapter[T]) TestOnly() {}\n",
		"cmd/server/bootstrap_extra/adapter.go":      "package extra\ntype Adapter struct{}\nfunc (Adapter) Outside() {}\n",
	})
	got := mustScanCmdComposition(t, root)
	want := []Finding{
		{ID: "cmd/server/bootstrap/media:receiver:Adapter:cmd_receiver_methods", Rule: "cmd_receiver_methods", Value: 6, Limit: 5},
		{ID: "cmd/server/bootstrap/tasks/deep:receiver:Host:cmd_receiver_methods", Rule: "cmd_receiver_methods", Value: 6, Limit: 5},
		{ID: cmdBootstrapHostMethodsID, Rule: "cmd_receiver_methods", Value: 0, Limit: 5},
	}
	if len(got) != len(want) {
		t.Fatalf("want only two nested violations and frozen root Host, got %+v", got)
	}
	for i, finding := range got {
		if finding.ID != want[i].ID || finding.Rule != want[i].Rule || finding.Value != want[i].Value || finding.Limit != want[i].Limit {
			t.Fatalf("finding %d: got %+v, want %+v", i, finding, want[i])
		}
	}
	findings, err := CheckCmdComposition(root, Baseline{Version: 1, Allowances: []Allowance{
		{ID: cmdBootstrapHostMethodsID, Max: 0, Reason: "root Host has no methods"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 {
		t.Fatalf("want two unlisted nested receiver violations, got %+v", findings)
	}
	for _, metric := range want[:2] {
		assertHasFinding(t, findings, metric.ID, "cmd_receiver_methods")
	}
}

func TestCmdCompositionStepFilesRetainUniversalFunctionLimits(t *testing.T) {
	body := "package bootstrap\nfunc ComposeRuntime() {\n" + strings.Repeat("\tif true {}\n", 21) + strings.Repeat("\n", 100) + "}\n"
	root := writeArchFixture(t, map[string]string{"cmd/server/bootstrap/step99_runtime.go": body})
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	assertHasFinding(t, findings, "cmd/server/bootstrap/step99_runtime.go:func:ComposeRuntime:lines", "function_lines")
	assertHasFinding(t, findings, "cmd/server/bootstrap/step99_runtime.go:func:ComposeRuntime:complexity", "complexity")
}

func TestCmdCompositionStructRatchetRejectsNewGrowthAndStaleDebt(t *testing.T) {
	root := writeArchFixture(t, map[string]string{
		"cmd/server/bootstrap/step16_services.go": "package bootstrap\ntype Dependencies struct { A, B, C, D, E, F, G, H, I, J, K int }\n",
	})
	id := "cmd/server/bootstrap/step16_services.go:type:Dependencies:struct:1:cmd_god_struct"
	baseline := Baseline{Version: 1, Allowances: []Allowance{{ID: id, Max: 11, Reason: "existing dependencies"}}}
	assertCmdCompositionCheck(t, root, Baseline{Version: 1}, "cmd_god_struct", 11)
	assertCmdCompositionCheck(t, root, baseline, "", 0)
	baseline.Allowances[0].Max = 10
	assertCmdCompositionCheck(t, root, baseline, "cmd_god_struct", 11)
	baseline.Allowances[0].Max = 12
	assertCmdCompositionCheck(t, root, baseline, "stale_baseline", 11)
	file := filepath.Join(root, "cmd", "server", "bootstrap", "step16_services.go")
	if err := os.WriteFile(file, []byte("package bootstrap\ntype Dependencies struct{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertCmdCompositionCheck(t, root, baseline, "stale_baseline", 0)
}

func TestCmdCompositionBaselineDecodeAndTrustedComparison(t *testing.T) {
	valid := `{"version":1,"allowances":[{"id":"cmd/server/bootstrap:receiver:Host:cmd_receiver_methods","max":0,"reason":"Host has no methods"}]}`
	baseline, err := DecodeCmdCompositionBaseline([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		strings.Replace(valid, `"version":1`, `"version":2`, 1),
		strings.Replace(valid, `"max":0`, `"max":-1`, 1),
		strings.Replace(valid, `:Host:`, `:Adapter:`, 1),
		strings.Replace(valid, `"Host has no methods"`, `" "`, 1),
		strings.Replace(valid, `cmd/server/bootstrap`, `internal/bootstrap`, 1),
	} {
		if _, err := DecodeCmdCompositionBaseline([]byte(body)); err == nil {
			t.Fatalf("accepted invalid baseline %s", body)
		}
	}
	previous := Baseline{Version: 1, Allowances: []Allowance{{ID: cmdBootstrapHostMethodsID, Max: 7, Reason: "existing"}}}
	if got := CompareCmdCompositionBaselines(previous, baseline); len(got) != 0 {
		t.Fatalf("lowering rejected: %+v", got)
	}
	if got := CompareCmdCompositionBaselines(previous, Baseline{Version: 1}); len(got) != 0 {
		t.Fatalf("removal rejected: %+v", got)
	}
	assertHasFinding(t, CompareCmdCompositionBaselines(baseline, previous), cmdBootstrapHostMethodsID, "baseline_change")
	assertHasFinding(t, CompareCmdCompositionBaselines(Baseline{Version: 1}, previous), cmdBootstrapHostMethodsID, "baseline_change")
}

func TestCmdRatchetFindingsAcceptsScopedG8Metrics(t *testing.T) {
	metric := Finding{ID: "cmd/server/bootstrap/step17_protocol.go:signature:Payload", Rule: "untyped_protocol_map", Value: 1}
	baseline := Baseline{Version: 1, Allowances: []Allowance{{ID: metric.ID, Max: 1, Reason: "existing protocol boundary"}}}
	if got := checkCmdRatchetFindings([]Finding{metric}, baseline); len(got) != 0 {
		t.Fatalf("reviewed G8 metric rejected: %+v", got)
	}
	assertHasFinding(t, checkCmdRatchetFindings([]Finding{metric}, Baseline{Version: 1}), metric.ID, metric.Rule)
	assertHasFinding(t, checkCmdRatchetFindings(nil, baseline), metric.ID, "stale_baseline")
	encoded := `{"version":1,"allowances":[{"id":"` + metric.ID + `","max":1,"reason":"existing protocol boundary"}]}`
	if _, err := DecodeCmdCompositionBaseline([]byte(encoded)); err != nil {
		t.Fatal(err)
	}
}

func mustScanCmdComposition(t *testing.T, root string) []Finding {
	t.Helper()
	findings, err := ScanCmdComposition(root)
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

func assertCmdCompositionCheck(t *testing.T, root string, baseline Baseline, rule string, value int) {
	t.Helper()
	findings, err := CheckCmdComposition(root, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if rule == "" {
		if len(findings) != 0 {
			t.Fatalf("want clean check, got %+v", findings)
		}
		return
	}
	if len(findings) != 1 || findings[0].Rule != rule || findings[0].Value != value {
		t.Fatalf("want %s value=%d, got %+v", rule, value, findings)
	}
}

func TestCmdCompositionMoveEvidence(t *testing.T) {
	const oldID = "cmd/server/bootstrap/step14_channel_runtime.go:boundary:step14ChannelHost"
	const newID = "cmd/server/bootstrap/channel_runtime.go:boundary:channelHost"
	previous := Baseline{Version: 1, Allowances: []Allowance{{ID: oldID, Max: 2, Reason: "existing"}}}
	valid := Baseline{Version: 1, Allowances: []Allowance{{ID: newID, Max: 2, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: newID, Reason: "rename"}}}
	if got := CompareCmdCompositionBaselines(previous, valid); len(got) != 0 {
		t.Fatalf("valid move rejected: %+v", got)
	}
	historical := Baseline{Version: 1, Allowances: []Allowance{{ID: newID, Max: 2, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: newID, Reason: "rename"}}}
	if got := CompareCmdCompositionBaselines(historical, historical); len(got) != 0 {
		t.Fatalf("historical move revalidated: %+v", got)
	}
	replayed := Baseline{Version: 1, Allowances: []Allowance{{ID: oldID, Max: 2, Reason: "existing"}, {ID: newID, Max: 2, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: newID, Reason: "rename"}}}
	if got := CompareCmdCompositionBaselines(historical, replayed); !hasRule(got, "baseline_change") {
		t.Fatalf("replayed move must not justify the old allowance: %+v", got)
	}
	for _, tc := range []struct {
		name    string
		current Baseline
		rule    string
	}{
		{"missing move", Baseline{Version: 1, Allowances: []Allowance{{ID: newID, Max: 2, Reason: "existing"}}}, "baseline_change"},
		{"increased", Baseline{Version: 1, Allowances: []Allowance{{ID: newID, Max: 3, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: newID, Reason: "rename"}}}, "baseline_change"},
		{"step target", Baseline{Version: 1, Allowances: []Allowance{{ID: "cmd/server/bootstrap/step15_runtime.go:boundary:x", Max: 2, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: "cmd/server/bootstrap/step15_runtime.go:boundary:x", Reason: "rename"}}}, "baseline_change"},
		{"outside target", Baseline{Version: 1, Allowances: []Allowance{{ID: "internal/x.go:boundary:x", Max: 2, Reason: "existing"}}, Moves: []BaselineMove{{From: oldID, To: "internal/x.go:boundary:x", Reason: "rename"}}}, "baseline_change"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareCmdCompositionBaselines(previous, tc.current)
			if !hasRule(got, tc.rule) {
				t.Fatalf("want %s, got %+v", tc.rule, got)
			}
		})
	}
}
