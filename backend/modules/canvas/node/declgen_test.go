package node

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"bashart/backend/modules/canvas/api"
)

// 本文件是**声明收敛（B3）的生成器 + 陈旧守卫**，不是业务测试。
//
// 唯一真源是 `declarations` + `containerTypes`；前端 `model/field-declarations.ts`
// 只是生成物的适配器。生成物路径固定，改声明不重生成即红：
//
//	UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent
//
// 稳定性要求（两次生成必须字节相同）：类型字典序、字段按声明顺序、可选字段 omitempty、
// 两空格缩进、末尾保留一个换行；不写入时间戳或任何环境信息。

// artifactRelPath 是生成物相对本包目录的路径（modules/canvas/node → 仓库根 → web）。
// canvas now lives at backend/modules/canvas/node inside the single module,
// so the repo root (holding web/) is four levels up from this package.
const artifactRelPath = "../../../../web/src/features/canvas/model/generated/node-declarations.json"

// artifactVersion 是生成物 schema 版本；形状变更时递增。
// v2：每条字段带 `control`（面板控件形状，与 kind 并列）。
// v3：类型增 `offers`；字段增 `ref` 块（参考/关联约束）。
// v4：字段增 `optionsFrom`（外部候选来源：capability / modelCatalog；静态枚举不写）。
const artifactVersion = 4

type artifactRef struct {
	Kind            string   `json:"kind"`
	Accept          []string `json:"accept,omitempty"`
	Sources         []string `json:"sources,omitempty"`
	Roles           []string `json:"roles,omitempty"`
	Max             int      `json:"max"`
	ContainerTarget bool     `json:"containerTarget,omitempty"`
}

type artifactField struct {
	Key          string       `json:"key"`
	Path         string       `json:"path"`
	Domain       string       `json:"domain"`
	Kind         string       `json:"kind"`
	Control      string       `json:"control"`
	OptionsFrom  string       `json:"optionsFrom,omitempty"`
	Values       []string     `json:"values,omitempty"`
	DefaultValue string       `json:"defaultValue,omitempty"`
	Required     bool         `json:"required,omitempty"`
	Readers      []string     `json:"readers"`
	Writers      []string     `json:"writers"`
	Ref          *artifactRef `json:"ref,omitempty"`
}

type artifactType struct {
	Type string `json:"type"`
	// Container 来自 containerTypes（权威），前端不再用"没有 scopeId"反推。
	Container bool `json:"container"`
	// Offers 是该类型作为引用源能提供的槽位 Kind；未列出 = 不能被引用。
	Offers string          `json:"offers,omitempty"`
	Fields []artifactField `json:"fields"`
}

type artifactDoc struct {
	Version int            `json:"version"`
	Types   []artifactType `json:"types"`
}

// buildArtifact 从声明表派生生成物。只输出 declarations 里真实存在的类型。
func buildArtifact() artifactDoc {
	types := Types()
	doc := artifactDoc{Version: artifactVersion, Types: make([]artifactType, 0, len(types))}
	for _, typ := range types {
		fields := declarations[typ]
		out := artifactType{Type: typ, Container: IsContainer(typ), Fields: make([]artifactField, 0, len(fields))}
		if offered, ok := OfferedKind(typ); ok {
			out.Offers = offered
		}
		for _, f := range fields {
			af := artifactField{
				Key:          f.Key,
				Path:         f.Path,
				Domain:       string(f.Domain),
				Kind:         string(f.Kind),
				Control:      string(f.Control),
				OptionsFrom:  string(f.OptionsFrom),
				Values:       f.Values,
				DefaultValue: f.Default,
				Required:     f.Required,
				Readers:      surfaces(f.Readers),
				Writers:      surfaces(f.Writers),
			}
			if f.Ref != nil {
				af.Ref = &artifactRef{
					Kind:            string(f.Ref.Kind),
					Accept:          f.Ref.Accept,
					Sources:         f.Ref.Sources,
					Roles:           f.Ref.Roles,
					Max:             f.Ref.Max,
					ContainerTarget: f.Ref.ContainerTarget,
				}
			}
			out.Fields = append(out.Fields, af)
		}
		doc.Types = append(doc.Types, out)
	}
	return doc
}

// surfaces 把操作面转成字符串切片，保持声明顺序（读面 / 写面的顺序是对外形状的一部分）。
func surfaces(list []api.Surface) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		out = append(out, string(s))
	}
	return out
}

// marshalArtifact 是生成物的唯一序列化入口：两空格缩进 + 末尾换行。
func marshalArtifact(t *testing.T, doc artifactDoc) []byte {
	t.Helper()
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("序列化声明生成物失败: %v", err)
	}
	return append(body, '\n')
}

// TestDeclarationArtifactCurrent 是陈旧守卫：生成物必须与声明表逐字节一致。
//
// 它不是可跳过的一致性检查——不一致即说明有人改了声明表却没重生成，
// 前端会拿着过期清单建节点（字段校验与 UI 候选枚举同时错位）。
func TestDeclarationArtifactCurrent(t *testing.T) {
	want := marshalArtifact(t, buildArtifact())
	path := filepath.Clean(artifactRelPath)

	if os.Getenv("UPDATE_NODE_DECLARATIONS") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("创建生成物目录失败: %v", err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatalf("写入声明生成物失败: %v", err)
		}
		t.Logf("已重新生成 %s（%d 个类型）", path, len(buildArtifact().Types))
		return
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取声明生成物失败（先跑 UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent）: %v", err)
	}
	if bytes.Equal(got, want) {
		return
	}
	if doc := diffSummary(got, want); doc != "" {
		t.Fatalf("声明生成物已过期：%s；先跑 UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent", doc)
	}
	t.Fatalf("声明生成物 %s 与声明表不一致；先跑 UPDATE_NODE_DECLARATIONS=1 go test ./node -run TestDeclarationArtifactCurrent", path)
}

// diffSummary 给出一句可定位的差异摘要（首个不同字节所在行），避免只报"字节不等"。
func diffSummary(got, want []byte) string {
	if len(got) == len(want) {
		return "长度相同但内容不同"
	}
	line := 1
	for i := 0; i < len(got) && i < len(want); i++ {
		if got[i] == want[i] {
			if got[i] == '\n' {
				line++
			}
			continue
		}
		return "第 " + strconv.Itoa(line) + " 行起不一致"
	}
	if len(got) < len(want) {
		return "生成物缺内容（第 " + strconv.Itoa(line) + " 行后）"
	}
	return "生成物多内容（第 " + strconv.Itoa(line) + " 行后）"
}
