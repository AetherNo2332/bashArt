package capability

import "fmt"

// MergePolicy is the single declaration of how concurrent writes to a field
// are arbitrated. An empty declaration means MergePolicyExactCAS so existing
// fields keep whole-value CAS without repeating the default in every table.
type MergePolicy string

const (
	MergePolicyExactCAS     MergePolicy = "exact-cas"
	MergePolicyLWWTimestamp MergePolicy = "lww-timestamp"
	MergePolicyHighWater    MergePolicy = "high-water"
	// MergePolicyTaskFence marks task observer results that follow the newest
	// task timestamp while the task identity fence still holds.
	MergePolicyTaskFence MergePolicy = "task-fence"
)

var declaredMergePolicies = []MergePolicy{
	MergePolicyExactCAS,
	MergePolicyLWWTimestamp,
	MergePolicyHighWater,
	MergePolicyTaskFence,
}

// OrDefault resolves the implicit default used by undeclared fields.
func (policy MergePolicy) OrDefault() MergePolicy {
	if policy == "" {
		return MergePolicyExactCAS
	}
	return policy
}

func (policy MergePolicy) valid() bool {
	for _, declared := range declaredMergePolicies {
		if policy == declared {
			return true
		}
	}
	return false
}

// validateDeclaredMergePolicy rejects unknown policies and missing arbitration
// metadata. It is called by the same normalizer that owns every Field table.
func validateDeclaredMergePolicy(field Field) error {
	policy := field.MergePolicy
	if policy == "" {
		return nil
	}
	if !policy.valid() {
		return fmt.Errorf("unsupported merge policy %q", policy)
	}
	if policy == MergePolicyLWWTimestamp && field.TimestampPath == "" {
		return fmt.Errorf("merge policy %q requires a timestamp path", policy)
	}
	if policy == MergePolicyTaskFence {
		if field.FencePath == "" || field.TimestampPath == "" {
			return fmt.Errorf("merge policy %q requires fence and timestamp paths", policy)
		}
	}
	return nil
}
