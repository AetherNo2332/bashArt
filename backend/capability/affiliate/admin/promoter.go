package admin

// effectiveRate applies the policy default only when a promoter carries no
// per-promoter override (0 bps). A zero override is the affiliate-owned
// "use the snapshot rate" sentence, not a free commission rate.
func effectiveRate(profileBPS, defaultBPS int64) int64 {
	if profileBPS == 0 {
		return defaultBPS
	}
	return profileBPS
}
