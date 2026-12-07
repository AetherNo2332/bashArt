package previs

import (
	"strings"

	"yingce/backend/internal/identity"
)

// Control-plane identity for previs submissions. KindCanvas must match the
// canvas authorizer registration in taskadapters/canvas.
const KindCanvas = identity.ResourceKind("canvas")

// Consumer is the task consumer kind of a previs render job. It is kept as a
// string so this package stays below the task control plane; task.TargetRef is
// an alias of identity.ResourceRef, so TargetForCanvas is assignable to it.
const Consumer = "previs"

// TargetForCanvas is the control-plane target of one canvas document. The ID
// must come from an already-authorized canvas; this function does not validate
// ownership. A submission must also write its canvas task binding with a
// non-empty CanvasID in the same transaction; the retired service-side render
// path is tracked as T1B-PREVIS-01 debt because its submit adapter lives in
// task/canvasbinding.
func TargetForCanvas(canvasID string) identity.ResourceRef {
	return identity.ResourceRef{Kind: KindCanvas, ID: strings.TrimSpace(canvasID)}
}
