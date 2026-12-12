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
//   - ECOMMERCE-ADAPTER-01: closed by R5b. The app composition root registers
//     this authorizer under "ecommerce_project" and this sink under the
//     "ecommerce" consumer. Registration is strict and cached on failure.
//   - ECOMMERCE-ADAPTER-02: closed by R5b. The task core no longer reads
//     metadata.ecommerceProjectId; the app admission host resolves explicit
//     project ownership and passes only a boolean into the generic feature
//     gate.
//   - ECOMMERCE-MATERIALIZER-01: the ecommerce materializer still returns a
//     stable pending error. Moving workbench result persistence behind
//     ExecutionLease is R6, not this adapter.
package ecommerce
