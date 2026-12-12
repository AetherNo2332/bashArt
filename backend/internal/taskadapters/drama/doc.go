// Package drama adapts the drama production domain to the global task control
// plane.
//
// It owns only drama-specific target authorization, submission/binding shapes
// and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "drama_project"
//     target kind.
//   - ResultSink implements task.ResultSink and delegates to a drama
//     materializer after revalidating the execution lease.
//   - Target/Submission/Binding build the canonical target ref, the consumer
//     submission and the durable TaskControlBinding row.
//   - LeaseMaterializer is the production materializer for a domain
//     ResultApplier; PendingMaterializer stays the fail-closed default until the
//     drama result write path is moved behind ExecutionLease.
//
// The target kind and consumer literals are declared here and in
// internal/drama; capability packages cannot import business domains, so the
// domain test pins the same values instead.
//
// Dependency direction is taskadapters/drama -> task + authz + identity +
// kernel + model. The drama core, task core, and canvas adapter never import
// this package.
//
// Wiring status:
//   - Registered: cmd/server/task_runtime.go builds this authorizer
//     (buildTaskTargetRegistry) and registers this sink with the single
//     SinkRouter (buildTaskSinkRouter) using LeaseMaterializer over the app
//     drama ResultApplier.
//   - Wired: the drama submit path (app.persistDramaTask) mints the grant with
//     GrantForTarget and writes Target/Submission/Binding-shaped authority in
//     the same transaction as the task and DramaJob rows. The task row carries
//     the same target/consumer/grant/epoch tuple so lease fencing can read it.
//
// Migration debt:
//   - DRAMA-ADAPTER-02: legacy drama submissions still call
//     CreateTask(userID, ...); the production path now writes a
//     TaskControlBinding in the task transaction, but this package must not be
//     used to deepen any binding-free bypass.
//   - DRAMA-MATERIALIZER-01: PendingMaterializer stays as the fail-closed
//     default for fixtures; the composition root must keep wiring
//     LeaseMaterializer. Do not replace the fail-closed default with a success
//     stub.
package drama
