package runtime

import "errors"

type PolicyIdentity struct {
	ID, Hash string
	Version  int
}
type CurrentPolicy struct {
	Compiler, CapabilityVersion, CapabilityHash string
	System, General, Media                      PolicyIdentity
	Profiles                                    []PolicyIdentity
}

func ValidatePolicyCompatibility(snapshot PolicyValidation, current CurrentPolicy) error {
	if err := ValidatePolicyHeader(snapshot, current.Compiler, current.CapabilityVersion); err != nil {
		return err
	}
	identity := PolicyIdentity{snapshot.SystemPolicyID, snapshot.SystemPolicyHash, snapshot.SystemPolicyVersion}
	matches := identity == current.System || identity == current.General || MatchesPolicyProfile(snapshot, current.Profiles)
	if !matches || snapshot.MediaPolicyID != current.Media.ID || snapshot.MediaPolicyVersion != current.Media.Version {
		return errors.New("Agent runtime policy version is unsupported")
	}
	if snapshot.MediaPolicyHash != current.Media.Hash || snapshot.CapabilitySetHash != current.CapabilityHash {
		return errors.New("Agent runtime policy or capability contract has changed")
	}
	return nil
}
func ValidatePolicyHeader(snapshot PolicyValidation, compiler, capabilityVersion string) error {
	if err := ValidateCloudAgentPolicySnapshotStructure(snapshot); err != nil {
		return err
	}
	if snapshot.CompilerVersion != compiler {
		return errors.New("Agent runtime policy compiler is unsupported")
	}
	if snapshot.CapabilitySetVersion != capabilityVersion {
		return errors.New("Agent runtime capability contract is unsupported")
	}
	if !validValidationReasoningMode(snapshot.ReasoningMode) {
		return errors.New("Agent runtime reasoning mode is invalid")
	}
	return nil
}
func MatchesPolicyProfile(snapshot PolicyValidation, profiles []PolicyIdentity) bool {
	identity := PolicyIdentity{snapshot.SystemPolicyID, snapshot.SystemPolicyHash, snapshot.SystemPolicyVersion}
	for _, profile := range profiles {
		if identity == profile {
			return true
		}
	}
	return false
}
