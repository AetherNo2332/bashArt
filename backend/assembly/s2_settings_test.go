package assembly_test

import (
	"context"
	"encoding/json"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	taskapi "bashart/backend/capability/task/api"
)

// TestSlice1_S2SettingsCatalogue proves the S2 key definitions reach the real
// composition root: BuildWorkbench seeds the closed workbench switches, registers
// the three capability-owned policy documents as custom JSON keys with their
// owner (without seeding a default), and keeps an admin write durable through
// the capability's own revision-checked policy path.
func TestSlice1_S2SettingsCatalogue(t *testing.T) {
	g := newAdminMountsGraph(t)
	ctx := context.Background()
	policy := g.graph.Slice1.Policy

	seeded := map[string]string{
		policysettingsapi.KeyWorkbenchImageEnabled: `false`,
		policysettingsapi.KeyWorkbenchVideoEnabled: `false`,
	}
	for key, want := range seeded {
		setting, ok, err := policy.Get(ctx, key)
		if err != nil || !ok {
			t.Fatalf("%s seeded: ok=%v err=%v", key, ok, err)
		}
		if string(setting.Value) != want || setting.Revision != 1 || setting.UpdatedBy != "system:seed" {
			t.Fatalf("%s seeded = value %s revision %d by %q, want %s at revision 1 by system:seed",
				key, setting.Value, setting.Revision, setting.UpdatedBy, want)
		}
	}

	// The three capability-owned policy documents are registered through
	// Deps.Keys, carry their owner in the read-only catalogue and have no seed
	// default: a fresh install reports the capability's built-in defaults at
	// revision 0 without inventing a row.
	owners := map[string]string{
		taskapi.KeyTaskPolicy:         "task",
		identityapi.KeyIdentityPolicy: "identity",
		assetsapi.KeyAssetsPolicy:     "assets",
	}
	catalog := map[string]policysettingsapi.KeyDescriptor{}
	for _, entry := range policy.KeyCatalog() {
		catalog[entry.Key] = entry
	}
	for key, owner := range owners {
		entry, ok := catalog[key]
		if !ok {
			t.Fatalf("%s is not in the policysettings catalogue", key)
		}
		if entry.Kind != "json" || entry.Prefix || entry.Builtin || entry.Owner != owner {
			t.Fatalf("%s descriptor = %+v, want json custom non-prefix owner %q", key, entry, owner)
		}
		if len(entry.Default) != 0 {
			t.Fatalf("%s descriptor default = %s, want none", key, entry.Default)
		}
		if setting, ok, err := policy.Get(ctx, key); err != nil || ok {
			t.Fatalf("%s was unexpectedly seeded: setting=%+v ok=%v err=%v", key, setting, ok, err)
		}
	}

	// The task policy document is writable through the task module under CAS.
	created, err := g.graph.Task.SaveTaskPolicy(ctx, g.admin.UserID, taskapi.TaskPolicy{WorkerConcurrency: 12}, 0)
	if err != nil || created != 1 {
		t.Fatalf("save task policy = (%d, %v), want revision 1", created, err)
	}
	taskPolicy, revision, err := g.graph.Task.GetTaskPolicy(ctx)
	if err != nil || revision != 1 || taskPolicy.WorkerConcurrency != 12 {
		t.Fatalf("get task policy = (%+v, %d, %v), want worker concurrency 12 at revision 1", taskPolicy, revision, err)
	}
	raw, ok, err := policy.Get(ctx, taskapi.KeyTaskPolicy)
	if err != nil || !ok {
		t.Fatalf("read persisted task.policy: ok=%v err=%v", ok, err)
	}
	var decoded taskapi.TaskPolicy
	if err := json.Unmarshal(raw.Value, &decoded); err != nil || decoded.WorkerConcurrency != 12 {
		t.Fatalf("persisted task.policy = %s (err=%v), want worker concurrency 12", raw.Value, err)
	}
	if _, err := g.graph.Task.SaveTaskPolicy(ctx, g.admin.UserID, taskapi.TaskPolicy{WorkerConcurrency: 13}, 0); err == nil {
		t.Fatal("stale revision create on existing task.policy was accepted")
	}

	// A second seed must not overwrite the admin's value nor insert anything.
	inserted, err := policy.SeedDefaults(ctx)
	if err != nil || inserted != 0 {
		t.Fatalf("second SeedDefaults = (inserted=%d, err=%v), want (0, nil)", inserted, err)
	}
	after, ok, err := policy.Get(ctx, taskapi.KeyTaskPolicy)
	if err != nil || !ok || after.Revision != raw.Revision {
		t.Fatalf("task.policy after reseed = (%+v, ok=%v, err=%v), want unchanged at revision %d", after, ok, err, raw.Revision)
	}
}
