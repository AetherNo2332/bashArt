// Package drama adapts the drama production domain to the global task control
// plane.
//
// It owns only drama-specific target authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "drama_project"
//     target kind.
//   - ResultSink implements task.ResultSink and delegates to a drama
//     materializer after revalidating the execution lease.
//
// The target kind and consumer literals are declared here and in
// internal/drama; capability packages cannot import business domains, so the
// domain test pins the same values instead.
//
// Dependency direction is taskadapters/drama -> drama + task + authz +
// identity + kernel + model. The drama core, task core, and canvas adapter
// never import this package.
//
// Wiring status:
//   - Registered: cmd/server/task_runtime.go builds this authorizer
//     (buildTaskTargetRegistry) and registers this sink with the single
//     SinkRouter (buildTaskSinkRouter).
//
// Migration debt:
//   - DRAMA-ADAPTER-02: legacy drama submission still calls
//     CreateTask(userID, ...) and writes DramaJob rows directly, without a
//     TaskControlBinding. It is the drama equivalent of CANVAS-SUBMIT-01 and
//     exits in R6 cleanup; this package must not be used to deepen that bypass.
//     internal/drama.NewControlBinding plus GrantForTarget are the intended
//     construction path for the replacement submission.
//   - DRAMA-MATERIALIZER-01: PendingMaterializer fails closed until the drama
//     result write path is moved behind ExecutionLease; the real materializer
//     exits in R6 cleanup. Do not replace it with a success stub.
package drama
