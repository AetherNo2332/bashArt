package constraint

import (
	"encoding/json"
	"fmt"
	"testing"

	"bashart/backend/modules/canvas/api"
)

func nodeSlot(kind, role, nodeID string) string {
	return fmt.Sprintf(`{"kind":%q,"role":%q,"source":{"type":"node","nodeId":%q}}`, kind, role, nodeID)
}

func literalSlot(kind, text string) string {
	return fmt.Sprintf(`{"kind":%q,"source":{"type":"literal","literal":%q}}`, kind, text)
}

func refsObject(slots ...string) string {
	out := "{"
	for i, s := range slots {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf(`"ref-%d":%s`, i+1, s)
	}
	return out + "}"
}

func pendingSet(nodeID, typ, key, value string) Pending {
	return Pending{
		NodeID: nodeID, Type: typ, Key: key, Op: api.FieldOpSet,
		Value: json.RawMessage(value),
	}
}

func pendingUnset(nodeID, typ, key string) Pending {
	return Pending{NodeID: nodeID, Type: typ, Key: key, Op: api.FieldOpUnset}
}

func snapEnv(nodes []api.NodeRecord, fields map[string]map[string]api.FieldRecord) Env {
	env := Env{Nodes: map[string]api.NodeRecord{}, Fields: fields}
	for _, n := range nodes {
		env.Nodes[n.ID] = n
	}
	return env
}

func findViolation(vs []Violation, code string) *Violation {
	for i := range vs {
		if vs[i].Code == code {
			return &vs[i]
		}
	}
	return nil
}

func TestCheck_PassesOnValidBinding(t *testing.T) {
	env := snapEnv([]api.NodeRecord{
		{ID: "n1", Type: "image", Version: 1},
		{ID: "n2", Type: "image", Version: 1},
	}, nil)
	pending := []Pending{
		pendingSet("n1", "image", "references", refsObject(nodeSlot("media.image", "", "n2"))),
	}
	if vs := Check(env, pending); len(vs) != 0 {
		t.Fatalf("期望通过，违规 = %+v", vs)
	}
}

func TestCheck_ContractViolationsAreInvalidCommand(t *testing.T) {
	env := snapEnv(nil, nil)

	cases := []struct {
		name     string
		typ      string
		value    string
		wantCode string
	}{
		{"Kind 不被接受", "image", refsObject(nodeSlot("media.video", "", "n2")), "slot_kind_not_accepted"},
		{"Role 不被允许", "video", refsObject(nodeSlot("media.image", "bad_role", "n2")), "role_not_allowed"},
		{"asset 源不被允许", "image", `{"ref-1":{"kind":"character","source":{"type":"asset","assetId":"a1","assetVersion":3}}}`, "source_type_not_allowed"},
		{"literal 非文本槽", "image", refsObject(literalSlot("media.image", "x")), "literal_requires_text"},
		{"槽位数超上限", "draw", refsObject(nodeSlot("media.image", "", "n2"), nodeSlot("media.image", "", "n2")), "slot_limit_reached"},
		{"槽位形状非法", "image", `{"ref-1":{"kind":"media.video","ratio":"1:1"}}`, "slot_shape"},
		{"未知 Kind", "image", `{"ref-1":{"kind":"scope","source":{"type":"empty"}}}`, "slot_shape"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pending := []Pending{pendingSet("n1", c.typ, "references", c.value)}
			vs := Check(env, pending)
			v := findViolation(vs, c.wantCode)
			if v == nil {
				t.Fatalf("期望违规码 %q，实际 = %+v", c.wantCode, vs)
			}
			if v.Reason != api.ReasonInvalidCommand {
				t.Fatalf("合同违规 reason = %q，期望 invalid_command", v.Reason)
			}
			if v.Conflict != nil {
				t.Fatal("合同违规不得带 conflict 明细")
			}
		})
	}
}

func TestCheck_GraphConflicts(t *testing.T) {
	env := snapEnv([]api.NodeRecord{
		{ID: "n1", Type: "image", Version: 1},
		{ID: "n2", Type: "image", Version: 1},
		{ID: "txt", Type: "text", Version: 1},
	}, nil)

	t.Run("源节点缺失或已删", func(t *testing.T) {
		pending := []Pending{pendingSet("n1", "image", "references", refsObject(nodeSlot("media.image", "", "n_missing")))}
		vs := Check(env, pending)
		if v := findViolation(vs, "target_missing_or_deleted"); v == nil || v.Reason != api.ReasonConflict {
			t.Fatalf("违规 = %+v", vs)
		}
	})

	t.Run("自连", func(t *testing.T) {
		pending := []Pending{pendingSet("n1", "image", "references", refsObject(nodeSlot("media.image", "", "n1")))}
		vs := Check(env, pending)
		if v := findViolation(vs, "self_loop"); v == nil || v.Conflict == nil || v.Conflict.Type != api.ConflictRef {
			t.Fatalf("违规 = %+v", vs)
		}
	})

	t.Run("offers 不匹配", func(t *testing.T) {
		// txt 作为源只提供 text，槽位要 media.image。
		pending := []Pending{pendingSet("n1", "image", "references", refsObject(nodeSlot("media.image", "", "txt")))}
		vs := Check(env, pending)
		v := findViolation(vs, "offered_kind_unknown")
		if v == nil || v.Reason != api.ReasonInvalidCommand || v.Conflict != nil {
			t.Fatalf("违规 = %+v", vs)
		}
	})

	t.Run("重复来源", func(t *testing.T) {
		value := refsObject(
			nodeSlot("media.image", "", "n2"),
			nodeSlot("media.image", "", "n2"),
		)
		pending := []Pending{pendingSet("n1", "image", "references", value)}
		vs := Check(env, pending)
		if v := findViolation(vs, "duplicate_source"); v == nil {
			t.Fatalf("违规 = %+v", vs)
		}
	})
}

func TestCheck_CycleDetected(t *testing.T) {
	// A → B，B → A 成环。
	env := snapEnv([]api.NodeRecord{
		{ID: "a", Type: "image", Version: 1},
		{ID: "b", Type: "image", Version: 1},
	}, nil)
	pending := []Pending{
		pendingSet("a", "image", "references", refsObject(nodeSlot("media.image", "", "b"))),
		pendingSet("b", "image", "references", refsObject(nodeSlot("media.image", "", "a"))),
	}
	vs := Check(env, pending)
	if v := findViolation(vs, "cycle"); v == nil || v.Reason != api.ReasonConflict {
		t.Fatalf("违规 = %+v", vs)
	}
}

func TestCheck_ScopeConflicts(t *testing.T) {
	env := snapEnv([]api.NodeRecord{
		{ID: "child", Type: "text", Version: 1},
		{ID: "other", Type: "text", Version: 1},
	}, nil)

	t.Run("目标不存在", func(t *testing.T) {
		pending := []Pending{pendingSet("child", "text", "scopeId", `"n_missing"`)}
		vs := Check(env, pending)
		v := findViolation(vs, "scope_conflict")
		if v == nil || v.Reason != api.ReasonConflict {
			t.Fatalf("违规 = %+v", vs)
		}
		if v.Conflict == nil || v.Conflict.Type != api.ConflictScope || v.Conflict.Path != "scopeId" {
			t.Fatalf("scope 明细 = %+v", v.Conflict)
		}
	})

	t.Run("目标非容器", func(t *testing.T) {
		pending := []Pending{pendingSet("child", "text", "scopeId", `"other"`)}
		vs := Check(env, pending)
		v := findViolation(vs, "scope_conflict")
		if v == nil {
			t.Fatalf("违规 = %+v", vs)
		}
	})
}

func TestCheck_UnsetClearsFieldBeforeGraph(t *testing.T) {
	// 快照里 n1 槽位指向已删/缺失源 n2；本次先 unset 该字段，旧槽位按写后态不再参与图校验。
	fields := map[string]map[string]api.FieldRecord{
		"n1": {
			"slots": {NodeID: "n1", Path: "slots", Value: json.RawMessage(refsObject(nodeSlot("media.image", "", "n2"))), Version: 1},
		},
	}
	env := snapEnv([]api.NodeRecord{{ID: "n1", Type: "image", Version: 1}}, fields)
	pending := []Pending{
		pendingUnset("n1", "image", "references"),
	}
	if vs := Check(env, pending); len(vs) != 0 {
		t.Fatalf("unset 后旧槽位应被清空，违规 = %+v", vs)
	}
}

func TestCheck_NewCreateNodeReferencedInSameCommand(t *testing.T) {
	// 同命令新建节点 b，并在 a 的槽位里引用它：b 必须经 pending 登记进写后态。
	env := snapEnv([]api.NodeRecord{{ID: "a", Type: "image", Version: 1}}, nil)
	pending := []Pending{
		pendingSet("b", "image", "references", `{}`),
		pendingSet("a", "image", "references", refsObject(nodeSlot("media.image", "", "b"))),
	}
	if vs := Check(env, pending); len(vs) != 0 {
		t.Fatalf("新建节点被同命令引用应通过，违规 = %+v", vs)
	}
}

func TestCheck_LiteralTextSlotPassesContract(t *testing.T) {
	env := snapEnv(nil, nil)
	pending := []Pending{
		pendingSet("n1", "image", "references", refsObject(literalSlot("text", "角色设定"))),
	}
	if vs := Check(env, pending); len(vs) != 0 {
		t.Fatalf("text 槽位 literal 应通过，违规 = %+v", vs)
	}
}
