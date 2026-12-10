package commands

// 冻结代码 · N7（2026-12-10）：ReplaySnapshotBaseline 是“后端 git 式多粒度历史
// 重放”唯一仍在生产的只读入口，用户已裁决只记录、不重放为撤销语义。它只服务
// P5 历史快照抽屉（internal/canvas/canvas_history.go）的只读回看/恢复预览，
// 绝不写库，也不是撤销 API。撤销与前进是前端有界 patch 栈（libtv 模式，默认
// 50 步、超窗固化），不是后端无界重放。禁止把本文件接进生产写核（service.go /
// document_commit.go）或任何撤销路由；不得为它新增写入或新 handler。
// 裁决依据：docs/design/canvas-field-native-write-design-2026-12-09.md §7.2、§7.5、
// §8 N7、§11.4；docs/design/canvas-unified-action-behavior-module-design-2026-12-09.md §7 U5。

import (
	"encoding/json"

	"yingce/backend/internal/canvas/snapshots"
)

// ReplaySnapshotBaseline assembles an explicit history baseline from field rows
// and replays action events on top of it. It is the read-side counterpart of
// snapshots.EncodeCanvasSnapshotBaseline and never writes to the database.
//
// Historical control keys (revision/entityVersions) describe the baseline
// revision, not the revision of events replayed after it. They are withheld
// during replay to avoid a false CAS conflict and restored on the result so the
// HTTP response keeps the same document shape as the legacy payload copy.
func ReplaySnapshotBaseline(baseline snapshots.CanvasSnapshotBaseline, events []ActionEvent) (json.RawMessage, error) {
	doc, err := ProjectFromAssembly(baseline.Entities, baseline.Fields, nil)
	if err != nil {
		return nil, err
	}
	revision, hasRevision := doc["revision"]
	versions, hasVersions := doc["entityVersions"]
	delete(doc, "revision")
	delete(doc, "entityVersions")
	if doc, err = ProjectHistory(doc, events); err != nil {
		return nil, err
	}
	if hasRevision {
		doc["revision"] = revision
	}
	if hasVersions {
		doc["entityVersions"] = versions
	}
	return json.Marshal(doc)
}
