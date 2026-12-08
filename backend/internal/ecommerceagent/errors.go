package ecommerceagent

// Error is the user-facing ecommerce Agent error contract. The transport layer
// maps Code and Message to its response; the domain never imports app or
// handler errors.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }
