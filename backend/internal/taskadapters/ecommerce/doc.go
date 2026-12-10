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
//   - ECOMMERCE-MATERIALIZER-01: closed for the planning submission path. The
//     app materializer persists a validated planning result behind the sink's
//     lease/binding check and verifies that stored directions exist, and
//     cmd/server builds the sink through BuildResultSink.
//   - ECOMMERCE-BINDING-01: closed for ecommerce-agent planning submissions
//     (stages planning, creative-directions and product-understanding). The
//     shared creation platform and the direct task-create path both mint
//     GrantForTarget and write the binding plus the task-side
//     target/consumer/grant/epoch tuple in the task transaction. Workbench
//     image/video submissions remain legacy because the ecommerce materializer
//     has no result stage for them.
package ecommerce
