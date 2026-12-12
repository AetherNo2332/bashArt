package commands

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 锁定 P2：水位字段在所有协议出口保持扁平，且顺序与历史 JSON 字节一致。
func TestWatermarkFlatJSONShape(t *testing.T) {
	occurred := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	wm := NewCanvasWatermark("canvas", "epoch", 2, 3)
	eventWM := NewEventWatermark("epoch", 2, 3)
	receiptJSON := `{"protocolVersion":1,"canvasId":"canvas","documentEpoch":"epoch","operationId":"op","clientId":"cl","actorId":"owner","actorKind":"agent","revision":2,"eventSeq":3,"changes":{"entities":[]},"entityVersions":{}}`
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{"snapshot", Snapshot{Protocol: ProtocolVersion, CanvasWatermark: wm, Document: Document{"nodes": []any{}}, EntityVersions: map[string]int64{}}, `{"protocolVersion":1,"canvasId":"canvas","documentEpoch":"epoch","revision":2,"eventSeq":3,"document":{"nodes":[]},"entityVersions":{}}`},
		{"receipt", Receipt{Protocol: ProtocolVersion, CanvasWatermark: wm, OperationID: "op", ClientID: "cl", ActorID: "owner", ActorKind: ActorKindAgent, Changes: ChangeSet{Entities: []EntityChange{}}, EntityVersions: map[string]int64{}}, receiptJSON},
		{"page", CanvasEventPage{CanvasWatermark: wm, Events: []CanvasEvent{}, CatchUpState: CanvasEventCatchUpContiguous}, `{"canvasId":"canvas","documentEpoch":"epoch","revision":2,"eventSeq":3,"events":[],"nextCursor":null,"catchUpState":"contiguous"}`},
		{"reset", &CanvasEventReset{CanvasWatermark: wm, Document: json.RawMessage(`{"nodes":[]}`)}, `{"canvasId":"canvas","documentEpoch":"epoch","revision":2,"eventSeq":3,"document":{"nodes":[]}}`},
		{"event", NewCanvasEvent(eventWM, "op", ActorKindAgent, ChangeSet{Entities: []EntityChange{}}, occurred), `{"eventSeq":3,"documentEpoch":"epoch","revision":2,"operationId":"op","actorKind":"agent","changes":{"entities":[]},"occurredAt":"2026-01-01T00:00:00Z"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("flat JSON drifted:\n got %s\nwant %s", got, tc.want)
			}
			if strings.Contains(string(got), `"watermark"`) || strings.Contains(string(got), `"canvasWatermark"`) || strings.Contains(string(got), `"eventWatermark"`) {
				t.Fatalf("watermark must stay flat: %s", got)
			}
		})
	}
	var decoded Receipt
	if err := json.Unmarshal([]byte(receiptJSON), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Watermark() != wm || decoded.EventWatermark() != eventWM {
		t.Fatalf("flat receipt unmarshal lost watermark: %+v", decoded)
	}
}

// 生产出口禁止再逐字段散拼水位：目标结构只能以嵌入水位字段构造。
func TestWatermarkOutputsUseSingleConstructors(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	commandDir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(commandDir)
	if err != nil {
		t.Fatal(err)
	}
	files := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			files = append(files, filepath.Join(commandDir, name))
		}
	}
	files = append(files, filepath.Clean(filepath.Join(commandDir, "..", "operations_apply.go")))

	targetTypes := map[string]bool{"Snapshot": true, "Receipt": true, "CanvasEvent": true, "CanvasEventReset": true, "CanvasEventPage": true}
	watermarkFields := map[string]bool{"CanvasID": true, "DocumentEpoch": true, "Revision": true, "EventSeq": true}
	for _, file := range files {
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(node, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			ident, ok := lit.Type.(*ast.Ident)
			if !ok || !targetTypes[ident.Name] {
				return true
			}
			for _, element := range lit.Elts {
				kv, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if ok && watermarkFields[key.Name] {
					t.Errorf("%s: %s 字面量散拼水位字段 %s", fset.Position(kv.Pos()), ident.Name, key.Name)
				}
			}
			return true
		})
	}
}

// no-op 不推进双时钟；restore 换代但 eventSeq 继续单调；跨 epoch 不归零。
func TestWatermarkInvariantsNoOpRestoreCrossEpoch(t *testing.T) {
	svc, _, _, snap := commandFixture(t)
	ctx, p := context.Background(), ownerContext().Principal
	title := text(snap.Document["title"])

	noop, err := svc.Execute(ctx, p, noOpRequest(snap, "p2-noop", Operation{Type: "rename_canvas", ID: snap.CanvasID, Title: &title}))
	if err != nil {
		t.Fatal(err)
	}
	if noop.Watermark() != snap.Watermark() {
		t.Fatalf("no-op advanced watermark: got %+v, want %+v", noop.Watermark(), snap.Watermark())
	}

	req := noOpRequest(snap, "p2-edit", Operation{Type: "update_node", ID: "a", Patch: map[string]any{"content": "p2 changed"}})
	receipt, err := svc.Execute(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	wantEdited := NewCanvasWatermark(snap.CanvasID, snap.DocumentEpoch, snap.Revision+1, snap.EventSeq+1)
	if receipt.Watermark() != wantEdited {
		t.Fatalf("edit watermark = %+v, want %+v", receipt.Watermark(), wantEdited)
	}
	edited, err := svc.ReadSnapshot(ctx, p, snap.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Watermark() != wantEdited {
		t.Fatalf("snapshot watermark = %+v, want %+v", edited.Watermark(), wantEdited)
	}

	restored, err := svc.RestoreVersion(ctx, p, edited.CanvasID, edited.DocumentEpoch, "client", "p2-restore", edited.Revision, edited.Document)
	if err != nil {
		t.Fatal(err)
	}
	if restored.DocumentEpoch == edited.DocumentEpoch {
		t.Fatal("restore must rotate documentEpoch")
	}
	if restored.Revision != edited.Revision+1 || restored.EventSeq != edited.EventSeq+1 || restored.EventSeq < edited.EventSeq {
		t.Fatalf("restore watermark = %+v, want rotated epoch with rev/seq both advanced from %+v", restored.Watermark(), wantEdited)
	}

	page, err := svc.ReadCanvasEventPage(ctx, p, restored.CanvasID, CanvasEventQuery{Limit: 200, Epoch: restored.DocumentEpoch})
	if err != nil {
		t.Fatal(err)
	}
	if page.CanvasWatermark != restored.Watermark() {
		t.Fatalf("page watermark = %+v, want %+v", page.CanvasWatermark, restored.Watermark())
	}
	if len(page.Events) == 0 {
		t.Fatal("restore event missing from public page")
	}
	last := page.Events[len(page.Events)-1]
	if last.EventWatermark != NewEventWatermark(restored.DocumentEpoch, restored.Revision, restored.EventSeq) {
		t.Fatalf("last event watermark = %+v, want %+v", last.EventWatermark, restored.Watermark().EventWatermark())
	}
}
