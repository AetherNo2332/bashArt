// Package drama adapts the drama production domain to the global task control
// plane.
//
// It owns only drama-specific target authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "drama_project"
//     target kind.
//   - ResultSink implements task.ResultSink and delegates to a drama
//     materializer after revalidating the execution lease.
//
// Dependency direction is taskadapters/drama -> task + authz + identity +
// kernel + model. The drama core, task core, and canvas adapter never import
// this package.
//
// Migration debt:
//   - DRAMA-ADAPTER-01: the adapter is not registered in the composition root
//     yet; composition-root wiring remains pending and exits in R6 cleanup.
//   - DRAMA-ADAPTER-02: legacy drama submission still calls
//     CreateTask(userID, ...) and writes DramaJob rows directly. It is the
//     drama equivalent of CANVAS-SUBMIT-01 and exits in R6 cleanup; this
//     package must not be used to deepen that bypass.
//   - DRAMA-MATERIALIZER-01: PendingMaterializer fails closed until the drama
//     result write path is moved behind ExecutionLease; the real materializer
//     exits in R6 cleanup. Do not replace it with a success stub.
package drama
