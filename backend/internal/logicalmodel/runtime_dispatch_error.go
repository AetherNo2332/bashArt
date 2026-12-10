package logicalmodel

// NewRouteDispatchUncertain preserves the error identity used by route recovery.
func NewRouteDispatchUncertain(message string) error {
	return routeDispatchUncertainError{message: message}
}
