package assembly

import (
	"encoding/json"
	"fmt"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	dramaapi "bashart/backend/modules/drama/api"
)

// s2SettingSpecs is the construction-time catalogue of the dynamic switches
// Slice 2 consumes. It is injected through policysettings.Deps.Keys, so the
// capability keeps its frozen built-in table while Slice 2 gets typed,
// validated keys without a runtime registration path.
//
// Both workbench switches start closed. The task runtime limits now live in the
// task-owned task.policy document registered by capabilityPolicySettingSpecs.
func s2SettingSpecs() []policysettingsapi.KeySpec {
	return []policysettingsapi.KeySpec{
		{
			Key:     policysettingsapi.KeyWorkbenchImageEnabled,
			Kind:    "bool",
			Default: json.RawMessage(`false`),
		},
		{
			Key:     policysettingsapi.KeyWorkbenchVideoEnabled,
			Kind:    "bool",
			Default: json.RawMessage(`false`),
		},
		{
			// Drama owns the switch key; the catalogue entry lives in the
			// composition root so the capability package keeps its frozen
			// built-in table. Closed by default until an administrator opts in.
			Key:     dramaapi.FeatureDramaEnabled,
			Kind:    "bool",
			Default: json.RawMessage(`false`),
		},
	}
}

func validateIntBetween(min, max int64) func(json.RawMessage) error {
	return func(raw json.RawMessage) error {
		var v int64
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("must be a JSON integer")
		}
		if v < min || v > max {
			return fmt.Errorf("must be between %d and %d", min, max)
		}
		return nil
	}
}
