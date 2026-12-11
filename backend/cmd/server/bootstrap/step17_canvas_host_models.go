package bootstrap

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/access/modelaccess"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/accessstore"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

func (h *step17CanvasHost) commandValidation(ctx context.Context, tx *repository.Repository, p identity.Principal) (commands.ValidationContext, error) {
	v := commands.ValidationContext{Principal: p, ModelInputLimits: map[string]map[string]int{}}
	if h == nil || h.models == nil || tx == nil || ctx == nil {
		return v, canvasapp.ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return v, err
	}
	store := tx.WithContext(ctx)
	runtime, err := h.models(store)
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

func (h *step17CanvasHost) strictCommands(tx *repository.Repository) (*commands.Service, error) {
	if h == nil || tx == nil || h.models == nil {
		return nil, canvasapp.ErrUnavailable
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: tx})
	if err != nil {
		return nil, err
	}
	return commands.NewServiceStrict(tx, commands.ServiceOptions{
		Validation: h.commandValidation, Authorize: canvasadapter.CommandAuthorizer(authorizer), Quota: h.commandQuota,
	})
}
