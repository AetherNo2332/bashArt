// Package shortplay adapts the shortplay domain to the global task control
// plane.
//
// It owns only shortplay-specific target authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the "shortplay" target
//     kind.
//   - ResultSink implements task.ResultSink and delegates to a shortplay
//     materializer after revalidating the execution lease.
//
// Dependency direction is taskadapters/shortplay -> task + authz + identity +
// kernel + model. The shortplay core, task core, and canvas adapter never
// import this package.
//
// Migration debt:
//   - SHORTPLAY-ADAPTER-01: the adapter is not registered in the composition
//     root yet; composition-root wiring remains pending after R6c.
//   - SHORTPLAY-ADAPTER-02: legacy shortplay submission still calls
//     CreateTask(userID, ...) and links ShortplayJob rows directly. It is the
//     shortplay equivalent of CANVAS-SUBMIT-01 and must exit after R6c; this
//     package must not be used to deepen that bypass.
package shortplay
