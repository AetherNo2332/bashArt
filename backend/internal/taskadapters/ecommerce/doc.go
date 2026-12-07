// Package ecommerce adapts the ecommerce domain to the global task control
// plane.
//
// It owns only ecommerce-specific target authorization and result delivery:
//   - Authorizer implements authz.TargetAuthorizer for the
//     "ecommerce_project" target kind.
//   - ResultSink implements task.ResultSink and delegates to an ecommerce
//     materializer after revalidating the execution lease.
//
// Dependency direction is taskadapters/ecommerce -> task + authz + identity +
// ecommerce domain types. The ecommerce core, task core, and canvas adapter
// never import this package.
//
// Migration debt:
//   - ECOMMERCE-ADAPTER-01: closed. BuildTargetRegistry registers this
//     authorizer under "ecommerce_project" and BuildResultSink registers the
//     sink under the "ecommerce" consumer. Registration is strict.
//   - ECOMMERCE-ADAPTER-02: closed by R5b. The task core no longer reads
//     metadata.ecommerceProjectId; the app admission host resolves explicit
//     project ownership and passes only a boolean into the generic feature
//     gate.
//   - ECOMMERCE-MATERIALIZER-01: the app materializer now persists a validated
//     planning result behind the sink's lease/binding check and verifies that
//     stored directions exist. It stays dormant until ecommerce submissions
//     create control bindings.
//   - ECOMMERCE-BINDING-01: NewProjectBinding is ready and tested, but
//     production ecommerce submissions still use the legacy CreateTask/
//     ClaimNextTask path. Writing a binding without SubmitTaskControlPlane
//     would let both claim paths select the same task, so binding creation must
//     move together with control-plane submission in the composition root.
package ecommerce
