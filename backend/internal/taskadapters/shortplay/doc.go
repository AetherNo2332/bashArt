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
// Composition root (reported, not changed by the shortplay slice):
//
//	shortplaySink, err := shortplayadapter.NewResultSink(shortplayadapter.SinkOptions{
//	    Repository:   repo,
//	    Materializer: materializer, // shortplayadapter.NewMaterializer(svc.ShortplayTaskResultApplier())
//	    Now:          now,
//	})
//	router.Register(shortplayadapter.ConsumerShortplay, shortplaySink)
//
// Migration debt:
//   - SHORTPLAY-ADAPTER-01: the adapter is registered in cmd/server, but the
//     sink still uses PendingMaterializer until the composition root switches
//     to NewMaterializer(svc.ShortplayTaskResultApplier()).
//   - SHORTPLAY-ADAPTER-02: legacy shortplay submission still calls
//     CreateTask(userID, ...) and links ShortplayJob rows directly. It is the
//     shortplay equivalent of CANVAS-SUBMIT-01 and exits in R6 cleanup; this
//     package must not be used to deepen that bypass.
//   - SHORTPLAY-MATERIALIZER-01: LeaseMaterializer and the app result applier
//     exist, but the production sink is not switched over yet; keep
//     PendingMaterializer fail-closed until the composition root change lands.
package shortplay
