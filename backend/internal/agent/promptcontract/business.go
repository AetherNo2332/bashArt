package promptcontract

// BusinessPolicy is the domain-owned contribution to a run's frozen prompt.
type BusinessPolicy struct {
	Suffix       string
	Rules        []RuleSnapshot
	SegmentLabel string
	SegmentText  string
}
