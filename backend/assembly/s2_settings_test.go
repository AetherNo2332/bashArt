package assembly_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// TestSlice1_S2SettingsCatalogue proves the S2 key definitions reach the real
// composition root: BuildSlice1 seeds the closed workbench switches and the
// documented concurrency default, leaves the timeout absent, rejects values
// outside the declared domains, and keeps an admin write durable through the
// ordinary revision-checked policy path.
func TestSlice1_S2SettingsCatalogue(t *testing.T) {
	g := newAdminSurfaceGraph(t)
	ctx := context.Background()

	seeded := map[string]string{
		policysettingsapi.KeyWorkbenchImageEnabled: `false`,
		policysettingsapi.KeyWorkbenchVideoEnabled: `false`,
		policysettingsapi.KeyTaskMaxConcurrency:    `8`,
	}
	for key, want := range seeded {
		setting, ok, err := g.graph.Policy.Get(ctx, key)
		if err != nil || !ok {
			t.Fatalf("%s seeded: ok=%v err=%v", key, ok, err)
		}
		if string(setting.Value) != want || setting.Revision != 1 || setting.UpdatedBy != "system:seed" {
			t.Fatalf("%s seeded = value %s revision %d by %q, want %s at revision 1 by system:seed",
				key, setting.Value, setting.Revision, setting.UpdatedBy, want)
		}
	}
	if setting, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyTaskExecutionTimeoutSeconds); err != nil || ok {
		t.Fatalf("task timeout was unexpectedly seeded: setting=%+v ok=%v err=%v", setting, ok, err)
	}

	// The timeout is a create-only first write (expected revision 0) and must be
	// a positive integer.
	created, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyTaskExecutionTimeoutSeconds, json.RawMessage(`30`), 0)
	if err != nil || created.Revision != 1 {
		t.Fatalf("create task timeout = (%+v, err=%v), want revision 1", created, err)
	}
	if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyTaskExecutionTimeoutSeconds, json.RawMessage(`0`), created.Revision); !errors.Is(err, policysettingsapi.ErrInvalidValue) {
		t.Fatalf("task timeout 0 err = %v, want ErrInvalidValue", err)
	}
	if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyTaskExecutionTimeoutSeconds, json.RawMessage(`"30"`), created.Revision); !errors.Is(err, policysettingsapi.ErrInvalidValue) {
		t.Fatalf("task timeout string err = %v, want ErrInvalidValue", err)
	}

	// max_concurrency is bounded 1..999 and advances the revision when accepted.
	cur, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyTaskMaxConcurrency)
	if err != nil || !ok {
		t.Fatalf("read max_concurrency: ok=%v err=%v", ok, err)
	}
	for _, raw := range []string{`0`, `1000`, `"8"`, `8.5`} {
		if _, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyTaskMaxConcurrency, json.RawMessage(raw), cur.Revision); !errors.Is(err, policysettingsapi.ErrInvalidValue) {
			t.Fatalf("max_concurrency %s err = %v, want ErrInvalidValue", raw, err)
		}
	}
	updated, err := g.graph.Policy.Set(ctx, g.admin.UserID, policysettingsapi.KeyTaskMaxConcurrency, json.RawMessage(`12`), cur.Revision)
	if err != nil || updated.Revision != cur.Revision+1 || string(updated.Value) != `12` {
		t.Fatalf("update max_concurrency = (%+v, err=%v), want value 12 at revision %d", updated, err, cur.Revision+1)
	}

	// A second seed must not overwrite the admin's value nor insert anything.
	inserted, err := g.graph.Policy.SeedDefaults(ctx)
	if err != nil || inserted != 0 {
		t.Fatalf("second SeedDefaults = (inserted=%d, err=%v), want (0, nil)", inserted, err)
	}
	after, ok, err := g.graph.Policy.Get(ctx, policysettingsapi.KeyTaskMaxConcurrency)
	if err != nil || !ok || string(after.Value) != `12` || after.Revision != updated.Revision {
		t.Fatalf("max_concurrency after reseed = (%+v, ok=%v, err=%v), want value 12 unchanged", after, ok, err)
	}
}
