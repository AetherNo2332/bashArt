// Package canvas adapts the canvas domain to the global task control plane.
//
// It owns only canvas-specific authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "canvas" target kind.
//   - ResultSink implements task.ResultSink and delegates to the canvas
//     materializer after revalidating the execution lease.
//
// Dependency direction is taskadapters/canvas -> task + canvas + authz. The
// canvas core and the task core never import this package.
package canvas
