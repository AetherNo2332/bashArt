// Package contracttest 提供 canvas 冻结合同的探针与内存 fake。
//
// 两个用途：
//   - 消费方（装配层 / 外部实现）用 Run(t, newModule) 验证自己的装配满足合同；
//   - 域内单测用 MemoryStore / AllowAll / RecordingSink 当端口 fake，不碰真实基础设施。
//
// 本包只依赖 api 与标准库：它是端口的**实现方**，用来证明端口形状可被伪造。
package contracttest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
)

// canvasKey 是复合主键 (owner_scope, canvas_id)：同一 canvasID 在不同账号下是两块独立画布。
type canvasKey struct {
	ownerScope string
	canvasID   string
}

// MemoryStore 是 api.Store 的内存实现：一致读快照、单事务提交、op_id 唯一、revision CAS。
// 键为复合键 (ownerScope, canvasID)，与真实 store 的隔离语义一致。
type MemoryStore struct {
	mu       sync.Mutex
	canvases map[canvasKey]*canvasState
	// OnCommit 是一次性提交钩子：测试用它注入 ErrStaleRevision / ErrOpIDTaken，
	// 模拟"读到快照后、提交前被别的写入抢先"的并发窗口。触发一次后自动清空。
	OnCommit func() error
}

type canvasState struct {
	canvas    api.CanvasRecord
	title     string
	createdAt string
	updatedAt string
	deleted   bool
	nodes     map[string]api.NodeRecord
	fields    map[string]map[string]api.FieldRecord // nodeID → path → row
	commands  map[string]api.CommandRecord          // opID → 已记录命令
	log       []api.HistoryItem                     // 按 revision 升序
}

// NewMemoryStore 建一个空 store。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{canvases: map[canvasKey]*canvasState{}}
}

// SeedCanvas 种一块画布（画布行的创建属持久适配 / 装配，不是域内不变量）。
func (s *MemoryStore) SeedCanvas(canvasID, ownerScope string, revision int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}] = &canvasState{
		canvas:   api.CanvasRecord{ID: canvasID, OwnerScope: ownerScope, Revision: revision},
		nodes:    map[string]api.NodeRecord{},
		fields:   map[string]map[string]api.FieldRecord{},
		commands: map[string]api.CommandRecord{},
	}
}

// PutNode 直接写一条节点行（造读取 / 级联场景用）。
func (s *MemoryStore) PutNode(ownerScope, canvasID string, n api.NodeRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.mustCanvas(ownerScope, canvasID)
	st.nodes[n.ID] = n
}

// PutField 直接写一条字段行（造读取 / 归属场景用）。
func (s *MemoryStore) PutField(ownerScope, canvasID, nodeID, path string, value json.RawMessage, version int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.mustCanvas(ownerScope, canvasID)
	if st.fields[nodeID] == nil {
		st.fields[nodeID] = map[string]api.FieldRecord{}
	}
	st.fields[nodeID][path] = api.FieldRecord{NodeID: nodeID, Path: path, Value: value, Version: version}
}

// Revision 返回画布当前 revision（测试断言水位用）。
func (s *MemoryStore) Revision(ownerScope, canvasID string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok {
		return -1
	}
	return st.canvas.Revision
}

// Field 返回某字段行的当前值（测试断言落库结果用）。
func (s *MemoryStore) Field(ownerScope, canvasID, nodeID, path string) (api.FieldRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok {
		return api.FieldRecord{}, false
	}
	rec, ok := st.fields[nodeID][path]
	return rec, ok
}

// Node 返回节点行。
func (s *MemoryStore) Node(ownerScope, canvasID, nodeID string) (api.NodeRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok {
		return api.NodeRecord{}, false
	}
	n, ok := st.nodes[nodeID]
	return n, ok
}

// Snapshot 实现 api.Store。
func (s *MemoryStore) Snapshot(ctx context.Context, ownerScope, canvasID string) (api.CanvasSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return api.CanvasSnapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok || st.deleted {
		return api.CanvasSnapshot{}, api.ErrNotFound
	}
	snap := api.CanvasSnapshot{Canvas: st.canvas}
	for _, n := range st.nodes {
		snap.Nodes = append(snap.Nodes, n)
	}
	for _, rows := range st.fields {
		for _, r := range rows {
			snap.Fields = append(snap.Fields, r)
		}
	}
	return snap, nil
}

// Commit 实现 api.Store：单事务语义（先全部校验，再全部生效）。
func (s *MemoryStore) Commit(ctx context.Context, ownerScope string, tx api.Tx) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ownerScope == "" {
		return fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.OnCommit != nil {
		hook := s.OnCommit
		s.OnCommit = nil
		if err := hook(); err != nil {
			return err
		}
	}
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: tx.CanvasID}]
	if !ok || st.deleted {
		return api.ErrNotFound
	}
	if st.canvas.OwnerScope != ownerScope {
		return api.ErrNotFound
	}
	if st.canvas.Revision != tx.BaseRevision {
		return api.ErrStaleRevision
	}
	if _, taken := st.commands[tx.OpID]; taken {
		return api.ErrOpIDTaken
	}
	if tx.Receipt.Revision != tx.BaseRevision+1 {
		return fmt.Errorf("contracttest: 回执 revision 必须是 base+1（base=%d receipt=%d）", tx.BaseRevision, tx.Receipt.Revision)
	}
	for _, n := range tx.Nodes {
		if n.ID == "" || n.Type == "" || n.Version <= 0 {
			return fmt.Errorf("contracttest: 非法节点写入 %+v", n)
		}
	}
	for _, f := range tx.Fields {
		if f.NodeID == "" || f.Path == "" || f.Version <= 0 {
			return fmt.Errorf("contracttest: 非法字段写入 %+v", f)
		}
	}
	for _, n := range tx.Nodes {
		st.nodes[n.ID] = api.NodeRecord{ID: n.ID, Type: n.Type, Version: n.Version, Deleted: n.Deleted}
	}
	for _, f := range tx.Fields {
		if st.fields[f.NodeID] == nil {
			st.fields[f.NodeID] = map[string]api.FieldRecord{}
		}
		if f.Unset {
			delete(st.fields[f.NodeID], f.Path)
			continue
		}
		st.fields[f.NodeID][f.Path] = api.FieldRecord{NodeID: f.NodeID, Path: f.Path, Value: f.Value, Version: f.Version}
	}
	st.canvas.Revision = tx.Receipt.Revision
	st.commands[tx.OpID] = api.CommandRecord{Revision: tx.Receipt.Revision, BodyHash: tx.BodyHash, Receipt: tx.Receipt}
	st.log = append(st.log, api.HistoryItem{Revision: tx.Receipt.Revision, Surface: tx.Surface, Ops: tx.Receipt.Changes})
	return nil
}

// Command 实现 api.Store。
func (s *MemoryStore) Command(ctx context.Context, ownerScope, canvasID string, opID string) (api.CommandRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return api.CommandRecord{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok || st.deleted {
		return api.CommandRecord{}, false, api.ErrNotFound
	}
	rec, ok := st.commands[opID]
	return rec, ok, nil
}

// History 实现 api.Store。
func (s *MemoryStore) History(ctx context.Context, ownerScope, canvasID string, cur api.Cursor, limit int) (api.Page, error) {
	if err := ctx.Err(); err != nil {
		return api.Page{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok || st.deleted {
		return api.Page{}, api.ErrNotFound
	}
	after, err := api.ParseCursor(cur)
	if err != nil {
		return api.Page{}, err
	}
	if limit <= 0 {
		return api.Page{}, fmt.Errorf("contracttest: limit 必须为正，收到 %d", limit)
	}
	page := api.Page{Head: st.canvas.Revision, Items: []api.HistoryItem{}}
	for _, item := range st.log {
		if item.Revision <= after {
			continue
		}
		if len(page.Items) == limit {
			page.NextCursor = api.NewCursor(page.Items[len(page.Items)-1].Revision)
			return page, nil
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

// OutputFieldRows implements api.Store: the cross-owner read behind the
// delete-arbitration reference projection. Soft-deleted canvases and nodes are
// skipped, matching the SQL store's join filter; the order is deterministic.
func (s *MemoryStore) OutputFieldRows(ctx context.Context, path string) ([]api.OutputFieldRow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, fmt.Errorf("contracttest: path 不得为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]canvasKey, 0, len(s.canvases))
	for key := range s.canvases {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ownerScope != keys[j].ownerScope {
			return keys[i].ownerScope < keys[j].ownerScope
		}
		return keys[i].canvasID < keys[j].canvasID
	})
	out := []api.OutputFieldRow{}
	for _, key := range keys {
		st := s.canvases[key]
		if st.deleted {
			continue
		}
		nodeIDs := make([]string, 0, len(st.nodes))
		for id := range st.nodes {
			nodeIDs = append(nodeIDs, id)
		}
		sort.Strings(nodeIDs)
		for _, id := range nodeIDs {
			n := st.nodes[id]
			if n.Deleted {
				continue
			}
			row, ok := st.fields[id][path]
			if !ok {
				continue
			}
			out = append(out, api.OutputFieldRow{NodeType: n.Type, Value: row.Value})
		}
	}
	return out, nil
}

func (s *MemoryStore) mustCanvas(ownerScope, canvasID string) *canvasState {
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok {
		panic("contracttest: 画布未种入: " + ownerScope + "/" + canvasID)
	}
	return st
}

// List 实现 api.Directory。
func (s *MemoryStore) List(ctx context.Context, ownerScope string) ([]api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ownerScope == "" {
		return nil, fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.CanvasSummary{}
	for key, st := range s.canvases {
		if key.ownerScope != ownerScope || st.deleted {
			continue
		}
		out = append(out, summaryOf(st))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// SummariesByIDs 实现 api.Directory：按归属范围与 ID 集合过滤，失配 / 软删 /
// 跨账号条目不出现在结果中，排序与 List 一致（updated_at desc, id asc）。
func (s *MemoryStore) SummariesByIDs(ctx context.Context, ownerScope string, canvasIDs []string) ([]api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ownerScope == "" {
		return nil, fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	if len(canvasIDs) == 0 {
		return []api.CanvasSummary{}, nil
	}
	want := make(map[string]struct{}, len(canvasIDs))
	for _, id := range canvasIDs {
		want[id] = struct{}{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.CanvasSummary{}
	for key, st := range s.canvases {
		if key.ownerScope != ownerScope || st.deleted {
			continue
		}
		if _, ok := want[key.canvasID]; !ok {
			continue
		}
		out = append(out, summaryOf(st))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// Create 实现 api.Directory。
func (s *MemoryStore) Create(ctx context.Context, ownerScope, canvasID, title, now string) (api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return api.CanvasSummary{}, err
	}
	if ownerScope == "" {
		return api.CanvasSummary{}, fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := canvasKey{ownerScope: ownerScope, canvasID: canvasID}
	if _, exists := s.canvases[key]; exists {
		return api.CanvasSummary{}, fmt.Errorf("contracttest: canvas %s already exists", canvasID)
	}
	st := &canvasState{
		canvas:    api.CanvasRecord{ID: canvasID, OwnerScope: ownerScope, Revision: 0},
		title:     title,
		createdAt: now,
		updatedAt: now,
		nodes:     map[string]api.NodeRecord{},
		fields:    map[string]map[string]api.FieldRecord{},
		commands:  map[string]api.CommandRecord{},
	}
	s.canvases[key] = st
	return summaryOf(st), nil
}

// Rename 实现 api.Directory。
func (s *MemoryStore) Rename(ctx context.Context, ownerScope, canvasID, title, now string) (api.CanvasSummary, error) {
	if err := ctx.Err(); err != nil {
		return api.CanvasSummary{}, err
	}
	if ownerScope == "" {
		return api.CanvasSummary{}, fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok || st.deleted {
		return api.CanvasSummary{}, api.ErrNotFound
	}
	st.title = title
	st.updatedAt = now
	return summaryOf(st), nil
}

// Delete 实现 api.Directory。
func (s *MemoryStore) Delete(ctx context.Context, ownerScope, canvasID, now string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ownerScope == "" {
		return fmt.Errorf("contracttest: ownerScope 不得为空（fail-closed）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.canvases[canvasKey{ownerScope: ownerScope, canvasID: canvasID}]
	if !ok || st.deleted {
		return api.ErrNotFound
	}
	st.deleted = true
	st.updatedAt = now
	return nil
}

func summaryOf(st *canvasState) api.CanvasSummary {
	count := 0
	for _, n := range st.nodes {
		if !n.Deleted {
			count++
		}
	}
	return api.CanvasSummary{
		ID:        st.canvas.ID,
		Title:     st.title,
		NodeCount: count,
		CreatedAt: st.createdAt,
		UpdatedAt: st.updatedAt,
	}
}

// AllowAll 是放行一切的 Authorizer fake（只用于域内单测；生产实现必须判归属）。
type AllowAll struct{}

// Authorize 实现 api.Authorizer（新签名：error==nil 即允许）。
func (AllowAll) Authorize(context.Context, identity.Principal, identity.AccessRequest) error {
	return nil
}

// Policy 是可配置的 Authorizer fake：按 capability 拒绝或返回错误，用于验证 fail-closed 与越权口径。
type Policy struct {
	// DenyRead 拒绝读判定。
	DenyRead bool
	// DenyWrite 拒绝写判定。
	DenyWrite bool
	// Fail 让判定直接返回错误（fail-closed 必须当成拒绝）。
	Fail error
}

// Authorize 实现 api.Authorizer。
func (p Policy) Authorize(_ context.Context, _ identity.Principal, req identity.AccessRequest) error {
	if p.Fail != nil {
		return p.Fail
	}
	switch req.Capability {
	case identity.CapRead:
		if p.DenyRead {
			return fmt.Errorf("contracttest: 读被 Policy 拒绝")
		}
	case identity.CapWrite:
		if p.DenyWrite {
			return fmt.Errorf("contracttest: 写被 Policy 拒绝")
		}
	}
	return nil
}

// RecordingSink 是记录型 ChangeSink fake。
type RecordingSink struct {
	mu        sync.Mutex
	changes   []api.Change
	canvasIDs []string
	// Fail 让 Publish 返回错误：已提交的写入不得因通知失败而失败。
	Fail error
}

// Publish 实现 api.ChangeSink。
func (s *RecordingSink) Publish(_ context.Context, canvasID string, c api.Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Fail != nil {
		return s.Fail
	}
	s.canvasIDs = append(s.canvasIDs, canvasID)
	s.changes = append(s.changes, c)
	return nil
}

// CanvasIDs 返回已记录通知的 canvasID 序列（与 Changes 同序）。
func (s *RecordingSink) CanvasIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.canvasIDs...)
}

// NeverWake 是 ChangeSource fake：只返回一个随 ctx 结束而关闭的空 channel，从不到达唤醒。
type NeverWake struct{}

// Watch 实现 api.ChangeSource。
func (NeverWake) Watch(ctx context.Context, _ string) (<-chan struct{}, error) {
	ch := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}

// Changes 返回已记录的通知帧。
func (s *RecordingSink) Changes() []api.Change {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]api.Change, len(s.changes))
	copy(out, s.changes)
	return out
}
