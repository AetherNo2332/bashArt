package canvas_test

import (
	"testing"

	"bashart/backend/modules/canvas"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/api/contracttest"
)

// TestContract 用冻结合同探针验收本模块：同一组用例将来也对外协实现跑。
func TestContract(t *testing.T) {
	contracttest.Run(t, func(d api.Deps) (api.Read, api.Write, error) {
		m, err := canvas.New(d)
		if err != nil {
			return nil, nil, err
		}
		// 两个门面同一个 Module：消费方按需只取自己那份窄接口。
		return m, m, nil
	})
}

func TestNewRejectsIncompleteDeps(t *testing.T) {
	if _, err := canvas.New(api.Deps{}); err == nil {
		t.Fatal("缺端口必须拒绝构造（fail-closed）")
	}
	if _, err := canvas.New(api.Deps{Store: contracttest.NewMemoryStore()}); err == nil {
		t.Fatal("缺 Authorizer 必须拒绝构造")
	}
	store := contracttest.NewMemoryStore()
	if _, err := canvas.New(api.Deps{
		Store:        store,
		Directory:    store,
		References:   store,
		Authorizer:   contracttest.AllowAll{},
		ChangeSink:   &contracttest.RecordingSink{},
		ChangeSource: contracttest.NeverWake{},
	}); err == nil {
		t.Fatal("缺 Now 必须拒绝构造（业务时钟 fail-closed）")
	}
}
