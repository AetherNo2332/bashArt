// Package sessionprewarm admits pre-run reads and owns their result budget.
// The business reader stages authority in an isolated attempt; only an admitted
// successful receipt commits its ledger/cache. Failed reads grant no authority.
package sessionprewarm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"yingce/backend/internal/agent/preset"
	"yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

const ResultBudget = 256 << 10

var ErrUnavailable = errors.New("Agent prewarm port is not configured")

type Entry struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
}

type Attempt interface {
	Result() (json.RawMessage, error)
	// Failure inspects raw program outcomes, before safe error projection.
	Failure(program string) error
	Commit()
}

type Reader interface {
	Read(item prewarm.Tool, callID string) (Attempt, error)
	SafeError(error) string
}

type Program interface {
	Item(source string) (prewarm.Tool, error)
	Validate(source string) error
	ReadsNode(source, nodeID string) bool
	SerializationFailure() error
	BudgetFailure() error
}

func missing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func Execute(reader Reader, compiler Program, source string, items []prewarm.Tool, strict bool) ([]Entry, error) {
	if strings.TrimSpace(source) == "" && len(items) == 0 {
		return nil, nil
	}
	if missing(reader) || missing(compiler) {
		return nil, ErrUnavailable
	}
	results := make([]Entry, 0, len(items)+1)
	total := 0
	if strings.TrimSpace(source) != "" {
		item, err := compiler.Item(source)
		if err != nil {
			return nil, err
		}
		entry, used, err := executeOne(reader, compiler, item, "prewarm-1", source, strict, total)
		if err != nil {
			return nil, err
		}
		results = append(results, entry)
		total += used
	}
	for _, item := range items {
		entry, used, err := executeOne(reader, compiler, item, fmt.Sprintf("prewarm-%d", len(results)+1), "", false, total)
		if err != nil {
			return nil, err
		}
		results = append(results, entry)
		total += used
	}
	return results, nil
}

func executeOne(reader Reader, compiler Program, item prewarm.Tool, id, program string, strict bool, total int) (Entry, int, error) {
	entry := Entry{Tool: item.Tool}
	if json.Valid([]byte(item.Arguments)) {
		entry.Arguments = json.RawMessage(item.Arguments)
	}
	attempt, err := reader.Read(item, id)
	if !missing(attempt) && strict {
		if failure := attempt.Failure(program); failure != nil {
			return Entry{}, 0, failure
		}
	}
	if err != nil {
		entry.Error = reader.SafeError(err)
		return entry, 0, nil
	}
	if missing(attempt) {
		return Entry{}, 0, ErrUnavailable
	}
	encoded, err := attempt.Result()
	if err != nil || !json.Valid(encoded) {
		if strict {
			return Entry{}, 0, compiler.SerializationFailure()
		}
		entry.Error = "预执行结果无法序列化，请在运行中按需读取"
		return entry, 0, nil
	}
	if total+len(encoded) > ResultBudget {
		if strict {
			return Entry{}, 0, compiler.BudgetFailure()
		}
		entry.Error = "预执行结果超出总字节预算，已跳过；请在运行中按需读取"
		return entry, 0, nil
	}
	attempt.Commit()
	entry.Result = encoded
	return entry, len(encoded), nil
}

func Validate(compiler Program, req *runtime.CloudAgentRequest) error {
	if req == nil {
		return nil
	}
	source := strings.TrimSpace(string(req.Prewarm))
	if source == "" {
		req.Prewarm = ""
		return nil
	}
	if missing(compiler) {
		return ErrUnavailable
	}
	if err := compiler.Validate(source); err != nil {
		return err
	}
	req.Prewarm = runtime.CloudAgentPrewarmProgram(source)
	return nil
}

func Uncovered(compiler Program, source string, ids []string) []string {
	if missing(compiler) {
		return nil
	}
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !compiler.ReadsNode(source, id) {
			result = append(result, id)
		}
	}
	return result
}

func AppendFocus(compiler Program, req *runtime.CloudAgentRequest) bool {
	if req == nil || len(req.FocusNodeIDs) == 0 {
		return false
	}
	ids := Uncovered(compiler, string(req.Prewarm), req.FocusNodeIDs)
	if len(ids) == 0 {
		return false
	}
	raw, err := Marshal(struct {
		IDs []string `json:"focusNodeIds"`
	}{ids})
	if err != nil {
		return false
	}
	req.PrewarmItems = append(req.PrewarmItems, prewarm.Tool{Tool: "canvas_get_state", Arguments: string(raw)})
	return true
}

func BeforeFingerprint(compiler Program, req *runtime.CloudAgentRequest, parentID string) (bool, error) {
	if req == nil || missing(compiler) {
		return false, ErrUnavailable
	}
	if parentID != "" {
		req.Prewarm = ""
		req.PrewarmItems = nil
	} else if req.SkillMountChange != nil {
		return false, kernel.BadAuthRequest("skillMountChange 只能用于续轮：首轮请用 skillIds 选择技能，由原生 read 按需读取")
	}
	declared := strings.TrimSpace(string(req.Prewarm)) != ""
	if err := Validate(compiler, req); err != nil {
		return false, err
	}
	if parentID == "" {
		AppendFocus(compiler, req)
		if err := compiler.Validate(string(req.Prewarm)); err != nil {
			return false, err
		}
	}
	return declared, nil
}

func Admit(req *runtime.CloudAgentRequest, declared bool, compiled, readOnly []string) error {
	if req == nil {
		return ErrUnavailable
	}
	contains := func(names []string, want string) bool {
		for _, name := range names {
			if name == want {
				return true
			}
		}
		return false
	}
	if strings.TrimSpace(string(req.Prewarm)) != "" && !contains(compiled, "canvas") {
		if declared {
			return runtime.NewFieldArgumentError(runtime.NewArgumentError(kernel.BadAuthRequest("prewarm 声明了要读画布，但本轮没有画布命令面（未绑定画布、也没有可读技能），这条程序无法执行。请去掉 prewarm，或先绑定画布 / 给会话挂载技能。")), "prewarm", "invalid_value")
		}
		req.Prewarm = ""
		note := "本轮没有画布命令面（未绑定画布也没有可读技能），预执行程序已跳过"
		req.PresetNote = preset.AppendNote(req.PresetNote, note)
	}
	for _, item := range req.PrewarmItems {
		if !contains(readOnly, item.Tool) {
			return kernel.BadAuthRequest("预执行仅支持只读工具，" + item.Tool + " 不在允许清单内")
		}
		if !contains(compiled, item.Tool) {
			return kernel.BadAuthRequest("预执行工具不在本轮工具集内：" + item.Tool + "；请在配方 tools 里声明它，或改用基础工具集内的只读工具")
		}
	}
	return nil
}

func Marshal(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
