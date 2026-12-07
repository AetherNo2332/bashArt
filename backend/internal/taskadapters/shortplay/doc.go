// Package shortplay adapts the shortplay domain to the global task control
// plane.
//
// It owns only shortplay-specific target authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "shortplay" target
//     kind.
//   - ResultSink implements task.ResultSink and delegates to a shortplay
//     materializer after revalidating the execution lease.
//   - Target/Submission/Binding build the canonical target ref and control
//     binding after ControlService.GrantForTarget mints a grant.
//   - LeaseMaterializer implements Materializer and delegates to a domain
//     ResultApplier that applies terminal results from the lease alone.
//
// Dependency direction is taskadapters/shortplay -> task + authz + identity +
// kernel + model. The shortplay core, task core, and canvas adapter never
// import this package.
//
// Composition root (wired in cmd/server/task_runtime.go):
//
//	shortplayMaterializer, err := shortplayadapter.NewMaterializer(svc.ShortplayTaskResultApplier())
//	shortplaySink, err := shortplayadapter.NewResultSink(shortplayadapter.SinkOptions{
//	    Repository: repo, Materializer: shortplayMaterializer, Now: now,
//	})
//	router.Register(shortplayadapter.ConsumerShortplay, shortplaySink)
//
// Submission side: the legacy shortplay submit path still calls
// CreateTask(userID, ...), but when a ControlService is wired it mints the grant
// with GrantForTarget and writes the TaskControlBinding in the same task-create
// transaction (app/shortplay_job_recovery.go). The grant target is the
// shortplay work ID, never the project ID.
//
// Migration debt:
//   - SHORTPLAY-ADAPTER-02: legacy shortplay submission does not yet go through
//     ControlService.Submit, so task control does not own shortplay lease
//     allocation or idempotency there. It is the shortplay equivalent of
//     CANVAS-SUBMIT-01 and exits when all consumers submit through the control
//     plane; this package must not be used to deepen that bypass.
//   - SHORTPLAY-RESULT-01: the app-level ResultApplier still owns the
//     extract/image/audio persistence orchestration because it shares the job
//     tick loop. Moving it into the domain needs a TaskResultStore port for
//     assets, media and canvas cards.
package shortplay
