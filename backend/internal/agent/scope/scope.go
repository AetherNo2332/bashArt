// Package scope defines the durable business-object identity used by Agents.
// It does not interpret or authorize any business domain.
package scope

type BusinessScope struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
