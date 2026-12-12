package bootstrap

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
)

// Warm root membership before changing it inside an uncommitted transaction.
// Root callbacks fail immediately if a transaction export reaches them.
func TestStep16TransactionModelAccessDoesNotReadRoot(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	group := &model.UserGroup{ID: "tx-group", Code: "tx", RatioBasisPoints: 10000, AllChannels: true}
	user := &model.User{ID: "tx-user", Username: "tx-user", UserGroup: group.Code, Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := repo.Create(group); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(user); err != nil {
		t.Fatal(err)
	}
	profile, err := json.Marshal(generation.DefaultModelCapabilityConfigForModel("deepseek-chat", "tx-model"))
	if err != nil {
		t.Fatal(err)
	}
	channel := &model.ModelChannel{ID: "tx-only", Scope: model.ChannelScopeSystem, Enabled: true}
	item := &model.ChannelModel{ID: "tx-model", ChannelID: channel.ID, ModelKey: "m", ProviderModelKey: "root-provider", Capability: "text", Protocol: "deepseek-chat", Enabled: true, PriceConfigured: true, PriceCurrency: model.PriceCurrencyCredits, CapabilityConfigJSON: string(profile)}
	tier := &model.ChannelModelPriceTier{ID: "tx-tier", ChannelModelID: item.ID, SelectorJSON: `{}`, SelectorKey: `{}`, Enabled: true, PriceConfigured: true, BillingMode: "fixed_request", UnitPriceMicrocredits: 100}
	for _, row := range []any{channel, item, tier} {
		if err := repo.Create(row); err != nil {
			t.Fatal(err)
		}
	}
	root, err := svc.ModelUserAccess(user.ID)
	if err != nil || !root.AllowsChannel("root-only") {
		t.Fatalf("root access = %v, %v", root, err)
	}
	forbiddenRoot := errors.New("root membership callback reached")
	deps := modelDependencies(repo, svc)
	deps.UserAccess = func(string) (*logicalmodel.Access, error) { return nil, forbiddenRoot }
	deps.SystemAccess = func() (*logicalmodel.Access, error) { return nil, forbiddenRoot }
	rollback := errors.New("rollback tx fixture")
	err = repo.Transaction(func(tx *repository.Repository) error {
		group.AllChannels = false
		group.RatioBasisPoints = 8000
		group.ModelOverridesJSON = `[{"modelKey":"m","ratioBasisPoints":5000}]`
		if err := tx.Save(group); err != nil {
			return err
		}
		if err := tx.Create(&model.UserGroupChannel{GroupID: group.ID, ChannelID: "tx-only"}); err != nil {
			return err
		}
		item.ProviderModelKey = "tx-provider"
		if err := tx.Save(item); err != nil {
			return err
		}
		tier.UnitPriceMicrocredits = 200
		if err := tx.Save(tier); err != nil {
			return err
		}
		runtime, err := newTransactionModelRuntime(tx, deps)
		if err != nil {
			return err
		}
		if err := runtime.RequireChannelForUser(user.ID, "tx-only"); err != nil {
			return err
		}
		if err := runtime.RequireChannelForUser(user.ID, "root-only"); err == nil || errors.Is(err, forbiddenRoot) {
			t.Fatalf("tx denial = %v", err)
		}
		access, err := modelaccess.UserAccessFromStore(accessstore.New(tx), user.ID)
		if err != nil {
			return err
		}
		pricing, err := access.Pricing(model.PriceCurrencyCredits, "m")
		if err != nil {
			return err
		}
		if pricing.MultiplierBPS != 4000 {
			t.Fatalf("tx pricing = %#v", pricing)
		}
		prepared, err := runtime.PrepareChannelModelQuote(user.ID, logicalmodel.ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: item.ModelKey, Intent: logicalmodel.Intent{Capability: "text", Operation: "text_generation"}})
		if err != nil {
			return err
		}
		if prepared.Quote.AmountMicrocredits != 80 {
			t.Fatalf("tx quote = %#v, want 200 x 0.8 x 0.5", prepared.Quote)
		}
		selected, err := taskapp.NewSystemSelection(taskstore.NewTaskStore(tx), runtime.NormalizedChannelModelCapabilityRaw)
		if err != nil {
			return err
		}
		raw, err := selected.ResolveRaw(&logicalmodel.Access{AllowsChannel: access.AllowsChannel, Pricing: access.Pricing}, json.RawMessage(`{"mode":"text","config":{"channelId":"tx-only","model":"m"}}`), "canvas_text", "text_generation")
		if err != nil {
			return err
		}
		var selection struct {
			Config struct {
				ProviderModelKey string `json:"providerModelKey"`
			}
		}
		if err := json.Unmarshal(raw, &selection); err != nil {
			return err
		}
		if selection.Config.ProviderModelKey != "tx-provider" {
			t.Fatalf("selection read root model: %s", raw)
		}
		if !root.AllowsChannel("root-only") {
			t.Fatal("tx mutated root snapshot")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func TestStep16TransactionSystemAccessDoesNotReadRoot(t *testing.T) {
	repo, svc, _ := newStep16SupportTestService(t)
	if err := svc.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	deps := modelDependencies(repo, svc)
	deps.SystemAccess = func() (*logicalmodel.Access, error) { t.Fatal("root system callback reached"); return nil, nil }
	runtime, err := newTransactionModelRuntime(repo, deps)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := runtime.PublicSystemLogicalModelsRaw()
	if err != nil {
		t.Fatal(err)
	}
	var items []logicalmodel.PublicLogicalModel
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
}
