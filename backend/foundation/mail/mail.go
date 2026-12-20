// Package mail carries the pure outbound-mail vocabulary shared by
// capability/mail and its consumers. It lives in foundation so a consumer's
// api/ contract can name the delivery shape without importing another
// capability's api package (G2), while capability/mail/api aliases Delivery
// and keeps the full Mail contract.
package mail

// Delivery is one outbound message: the message envelope and nothing else.
// Channel names the delivery family (email today), To is the recipient,
// Template/Purpose describes the message kind and Subject/Body are the
// rendered content. UserID is optional attribution for the delivery log.
type Delivery struct {
	UserID   string `json:"user_id,omitempty"`
	Channel  string `json:"channel"`
	To       string `json:"to"`
	Template string `json:"template"`
	Subject  string `json:"subject"`
	Body     string `json:"body"`
}