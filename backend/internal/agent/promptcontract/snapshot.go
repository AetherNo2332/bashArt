// Package promptcontract defines shared prompt facts without runtime policy dependencies.
package promptcontract

type HarnessPart struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type RuleSnapshot struct {
	Source   string `json:"source"`
	Revision int64  `json:"revision"`
	Text     string `json:"text"`
}
