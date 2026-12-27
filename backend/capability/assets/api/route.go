// axis: assets.api.route | root: RouteDecision

package api

// Write route targets selected by the routing decision for a new resource.
const (
	RouteTargetUserOSS  = "user_oss"
	RouteTargetPlatform = "platform"
	RouteTargetLocal    = "local"
)

// RouteDecision is where a new resource's bytes are written. Snapshot carries
// the resolved placement facts for the user OSS or platform target; it is the
// zero value for local.
// seam: assets/route / 内部路由决策（引用 LocationSnapshot），不出 wire
type RouteDecision struct {
	Target   string
	Snapshot LocationSnapshot
}
