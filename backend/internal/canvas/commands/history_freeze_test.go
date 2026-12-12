package commands

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// N7 冻结契约：这批测试只钉住“只记录、不重放”，不改变任何生产行为。
// 静态守卫挡住把冻结重放链接回生产写核；行为守卫挡住写路径产生重放副作用；
// 只读守卫确认 P5 历史快照抽屉仍可回放。
var historyFrozenCallNames = map[string]bool{
	"Apply":                  true,
	"Project":                true,
	"ProjectStrict":          true,
	"ProjectFromAssembly":    true,
	"ProjectHistory":         true,
	"ReplaySnapshotBaseline": true,
	"MergeEffects":           true,
	"ActionToCommand":        true,
	"AssertActionCAS":        true,
	"Undo":                   true,
	"Redo":                   true,
	"ReadHistoryState":       true,
}

func historyFreezeSourcePath(t *testing.T, rel string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller 失败，无法定位冻结契约源码")
	}
	return filepath.Join(filepath.Dir(thisFile), rel)
}

func historyFreezeParse(t *testing.T, rel string) (*token.FileSet, *ast.File) {
	t.Helper()
	path := historyFreezeSourcePath(t, rel)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", rel, err)
	}
	return fset, file
}

func historyFreezeCallSites(t *testing.T, rel string, names map[string]bool) []string {
	t.Helper()
	fset, file := historyFreezeParse(t, rel)
	var sites []string
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			name = fn.Name
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		}
		if names[name] {
			sites = append(sites, fset.Position(call.Pos()).String())
		}
		return true
	})
	return sites
}

func TestHistoryFreezeWriteAnchorsNeverCallReplay(t *testing.T) {
	for _, rel := range []string{"service.go", "document_commit.go"} {
		if sites := historyFreezeCallSites(t, rel, historyFrozenCallNames); len(sites) != 0 {
			t.Fatalf("生产写核 %s 引用了冻结重放符号: %v", rel, sites)
		}
	}
}

func TestHistoryFreezeCommitRecordsActionOnly(t *testing.T) {
	svc, db, _, snap := commandFixture(t)
	repo := repository.New(db)
	owner := "owner"

	beforeEvents, err := repo.CommandEvents(owner, snap.CanvasID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var historyBefore, snapshotsBefore int64
	if err = db.Model(&model.CanvasActorHistory{}).Where("canvas_id = ?", snap.CanvasID).Count(&historyBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.CanvasSnapshot{}).Where("canvas_id = ?", snap.CanvasID).Count(&snapshotsBefore).Error; err != nil {
		t.Fatal(err)
	}

	revision := snap.Revision
	opID := "freeze-record-op"
	_, err = svc.CommitDocument(context.Background(), DocumentCommitRequest{
		Principal:        ownerContext().Principal,
		CanvasID:         snap.CanvasID,
		OperationID:      opID,
		ClientID:         "freeze-client",
		Surface:          repository.CanvasChangeSurfaceFrontend,
		Actor:            repository.CanvasChangeActorBrowser,
		LeaseHolder:      repository.LeaseHolder{Kind: repository.LeaseHolderBrowser},
		ExpectedRevision: &revision,
		Mutate: func(_ *repository.Repository, _ *model.CanvasProject, before Document, _ time.Time) (DocumentCommitMutation, error) {
			next, cloneErr := cloneDocument(before)
			if cloneErr != nil {
				return DocumentCommitMutation{}, cloneErr
			}
			next["title"] = "冻结只记录"
			return DocumentCommitMutation{Document: next}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	events, err := repo.CommandEvents(owner, snap.CanvasID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != len(beforeEvents)+1 {
		t.Fatalf("写路径事件数 = %d, want %d（重放不应产生额外事件）", len(events), len(beforeEvents)+1)
	}
	last := events[len(events)-1]
	if last.OperationID != opID || last.EventJSON == "" || last.ActionJSON == "" {
		t.Fatalf("写路径必须同行只记录回执与动作意图: %+v", last)
	}
	var action Action
	if err = json.Unmarshal([]byte(last.ActionJSON), &action); err != nil {
		t.Fatalf("ActionJSON 不可解码: %v (%s)", err, last.ActionJSON)
	}
	if action.ID != opID || action.CanvasID != snap.CanvasID {
		t.Fatalf("ActionJSON 记录的操作不一致: %+v", action)
	}

	var historyAfter, snapshotsAfter int64
	if err = db.Model(&model.CanvasActorHistory{}).Where("canvas_id = ?", snap.CanvasID).Count(&historyAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.CanvasSnapshot{}).Where("canvas_id = ?", snap.CanvasID).Count(&snapshotsAfter).Error; err != nil {
		t.Fatal(err)
	}
	if historyAfter != historyBefore || snapshotsAfter != snapshotsBefore {
		t.Fatalf("普通提交产生了历史投影副作用: history %d->%d, snapshots %d->%d",
			historyBefore, historyAfter, snapshotsBefore, snapshotsAfter)
	}
}

func TestHistoryFreezeP5ReadOnlyReplaySurvives(t *testing.T) {
	readSites := historyFreezeCallSites(t, filepath.Join("..", "canvas_history.go"), map[string]bool{
		"ReplaySnapshotBaseline": true,
	})
	if len(readSites) == 0 {
		t.Fatal("P5 历史快照抽屉的只读回放入口被移除")
	}

	baseline := snapshots.CanvasSnapshotBaseline{
		Revision: 1,
		Entities: []model.CanvasEntity{
			{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1"},
			{CanvasID: "c1", Epoch: "e1", EntityKey: "project:revision"},
		},
		Fields: []model.CanvasField{
			{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1", Path: "id", ValueJSON: `"n1"`},
			{CanvasID: "c1", Epoch: "e1", EntityKey: "node:n1", Path: "content", ValueJSON: `"v0"`},
			{CanvasID: "c1", Epoch: "e1", EntityKey: "project:revision", Path: "", ValueJSON: `1`},
		},
	}
	action := Action{
		ID: "freeze-readonly-op", Kind: ActionKindPatch, Actor: "browser",
		CanvasID: "c1", DocumentEpoch: "e1", ClientID: "client", BaseRevision: 1,
		Ops: []Operation{{Type: "update_node", ID: "n1", Patch: map[string]any{"content": "只读回放"}}},
	}
	encoded, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ReplaySnapshotBaseline(baseline, []ActionEvent{{OperationID: action.ID, ActionJSON: string(encoded)}})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	nodes, ok := doc["nodes"].([]any)
	if !ok || len(nodes) != 1 {
		t.Fatalf("只读回放丢失基线节点: %s", raw)
	}
	node, _ := nodes[0].(map[string]any)
	if node["content"] != "只读回放" {
		t.Fatalf("只读回放未应用 ActionJSON: %s", raw)
	}
	if doc["revision"] != float64(1) {
		t.Fatalf("只读回放丢失基线控制键: %s", raw)
	}
	if baseline.Fields[1].ValueJSON != `"v0"` {
		t.Fatal("ReplaySnapshotBaseline 改动了存储基线")
	}
}
