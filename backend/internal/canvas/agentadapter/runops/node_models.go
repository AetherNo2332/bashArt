package runops

import "yingce/backend/internal/canvas/agentadapter/canvasruntime"

// NodeHostsSource resolves the per-transaction node identity and projection
// hosts. Composition roots own the repository binding; this package only
// applies the shared nil/error degradation rules.
type NodeHostsSource func() (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)

// NodeModelsFrom builds the node model view, degrading a failed host lookup to
// an error-carrying projection instead of granting a working identity.
func NodeModelsFrom(source NodeHostsSource) *canvasruntime.NodeModels {
	var identity canvasruntime.NodeModelHost
	var projection canvasruntime.NodeProjectionHost = &NodeProjectionHost{}
	if source != nil {
		modelHost, projectionHost, err := source()
		if err != nil {
			projection = &NodeProjectionHost{Cause: err}
		} else {
			identity, projection = modelHost, projectionHost
		}
	}
	return canvasruntime.NewNodeModels(identity, projection)
}

// NodeProjectionFrom resolves only the projection host and keeps the previous
// degradation: unavailable sources return an empty host, lookup failures keep
// their cause and a nil host is replaced by an empty one.
func NodeProjectionFrom(source NodeHostsSource) canvasruntime.NodeProjectionHost {
	if source == nil {
		return &NodeProjectionHost{}
	}
	_, host, err := source()
	if err != nil {
		return &NodeProjectionHost{Cause: err}
	}
	if host == nil {
		return &NodeProjectionHost{}
	}
	return host
}

func NodeFieldProjectionFrom(source NodeHostsSource) *canvasruntime.NodeFieldProjection {
	return canvasruntime.NewNodeFieldProjection(nil, NodeProjectionFrom(source))
}
