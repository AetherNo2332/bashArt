package runops

import (
	"context"
	"encoding/json"
	"sync"

	"yingce/backend/internal/access/modelaccess"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
	taskmod "yingce/backend/internal/task"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// CommandValidation projects the process model catalog into the command
// service's field limits. Each invocation resolves models from the tx store.
func CommandValidation(ctx context.Context, tx *repository.Repository, models func(*repository.Repository) (*logicalmodel.Runtime, error), p identity.Principal) (commands.ValidationContext, error) {
	v := commands.ValidationContext{Principal: p, ModelInputLimits: map[string]map[string]int{}}
	if tx == nil || models == nil || ctx == nil {
		return v, canvasapp.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return v, err
	}
	store := tx.WithContext(ctx)
	runtime, err := models(store)
	if err != nil {
		return v, err
	}
	if runtime == nil {
		return v, logicalmodel.ErrRuntimeUnavailable
	}
	snapshot, err := modelaccess.SystemAccessFromStore(accessstore.New(store))
	if err != nil {
		return v, err
	}
	access := &logicalmodel.Access{AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
	raw, err := runtime.PublicSystemChannelCatalogStateRaw(access, nil)
	if err != nil {
		return v, err
	}
	catalog, err := logicalmodel.DecodeCatalogState(raw)
	if err != nil {
		return v, err
	}
	profiles := []canvasapp.CommandModelProfile{}
	for _, channel := range catalog.Channels {
		for _, item := range channel.Models {
			profile, err := json.Marshal(item.CapabilityConfig)
			if err != nil {
				return v, err
			}
			profiles = append(profiles, canvasapp.CommandModelProfile{Capability: item.Capability, Available: item.Available, CapabilityJSON: profile})
		}
	}
	limits, err := canvasapp.CommandReferenceLimits(profiles)
	if err != nil {
		return v, err
	}
	for _, item := range limits {
		v.ModelInputLimits[item.Mode] = map[string]int{"image": item.Image, "video": item.Video, "audio": item.Audio}
	}
	return v, nil
}

// StrictCanvasCommands builds the production command service bound to the
// caller's transaction. Model validation stays lazy until a command runs.
func StrictCanvasCommands(tx *repository.Repository, models func(*repository.Repository) (*logicalmodel.Runtime, error)) (*commands.Service, error) {
	if tx == nil || models == nil {
		return nil, canvasapp.ErrUnavailable
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: tx})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(tx, commands.ServiceOptions{
		Validation: func(ctx context.Context, tx *repository.Repository, p identity.Principal) (commands.ValidationContext, error) {
			return CommandValidation(ctx, tx, models, p)
		},
		Authorize: canvasadapter.CommandAuthorizer(authorizer),
		Quota:     commandQuota,
	})
}

// Each read constructs only the policy owner on tx, never an app.Service copy.
// The fresh instance cannot use a root connection's policy cache.
func runtimePolicy(tx *repository.Repository) (platform.RuntimePolicySetting, error) {
	if tx == nil {
		return platform.RuntimePolicySetting{}, canvasapp.ErrUnavailable
	}
	return platform.New(tx, nil, nil).RuntimePolicy()
}

func StructuredWriteQuota(tx *repository.Repository, ownerID, kind string, countDelta, deltaBytes int64) error {
	if tx == nil {
		return canvasapp.ErrUnavailable
	}
	policy, err := runtimePolicy(tx)
	if err != nil {
		return err
	}
	usage, err := tx.UserStructuredStorageUsage(ownerID)
	if err != nil {
		return err
	}
	if countDelta <= 0 {
		return taskmod.ValidateStructuredQuota(usage, kind, false, deltaBytes, policy.Resource)
	}
	count, bytes := usage.CanvasCount+countDelta, usage.CanvasBytes+deltaBytes
	if kind == "asset" {
		count, bytes = usage.AssetCount+countDelta, usage.AssetBytes+deltaBytes
	}
	return taskmod.ValidateStructuredReplacementQuota(usage, kind, int(count), bytes, policy.Resource)
}

func commandQuota(tx *repository.Repository, ownerID string, creating bool, delta int64) error {
	count := int64(0)
	if creating {
		count = 1
	}
	return StructuredWriteQuota(tx, ownerID, "canvas", count, delta)
}

// NewHoldingRunCreator keeps admission and the holding task/run/order under the
// existing process storage lock; the repository supplies the atomic DB write.
func NewHoldingRunCreator(repo *repository.Repository, storage sync.Locker) func(*model.CloudAgentExecution, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, ...[]model.AgentConversationSkill) error {
	return func(run *model.CloudAgentExecution, task *model.Task, order *model.BillingOrder, policy platform.RuntimePolicySetting, skillRows ...[]model.AgentConversationSkill) error {
		if repo == nil || missing(storage) || run == nil || task == nil {
			return canvasapp.ErrUnavailable
		}
		storage.Lock()
		defer storage.Unlock()
		usage, err := repo.UserStorageUsage(task.UserID)
		if err != nil {
			return err
		}
		incoming := int64(len([]byte(task.Prompt)) + len([]byte(task.InputJSON)) + len([]byte(task.Error)))
		if err = taskmod.ValidateTaskQuota(usage, incoming, policy.Resource); err != nil {
			return err
		}
		return repo.CreateCloudAgentHoldingTask(task, order, run, policy.Task.ActiveTaskLimit, skillRows...)
	}
}
