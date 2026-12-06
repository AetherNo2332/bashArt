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
//   - ECOMMERCE-ADAPTER-01: the adapter is not registered in the composition
//     root yet; R5b owns the real wiring.
//   - ECOMMERCE-ADAPTER-02: generic task admission still special-cases
//     metadata.ecommerceProjectId; R5b/R6 must replace it with this
//     TargetAuthorizer.
package ecommerce
