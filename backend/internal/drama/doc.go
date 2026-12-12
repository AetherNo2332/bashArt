// Package drama owns the short-drama production domain: the project settings
// contract, the episode state machine predicates, the segment grouping and
// reference-numbering rules, the browser JSON contracts, the dispatch priority
// rules, character looks, billing attribution and the pure planning/estimate
// arithmetic.
//
// Boundaries:
//   - No persistence, transport or composition-root imports. The package may
//     consume production (prompt contracts), model (rows), kernel, identity,
//     authz and the task public contract only.
//   - app keeps the repository transactions, provider quoting, job scheduling
//     and the export archive; it calls in here for the rules and the request
//     contracts instead of keeping a second copy. The narrow Store/Tx/Task
//     ports in ports.go describe the surface a later migration must satisfy;
//     they are not yet wired to repository.
//
// Migration debt (registered for the Phase 2 coordinator):
//   - DRAMA-APP-01: app still owns provider capability screening
//     (dramaVideoProfile), model catalog assembly, image/video request
//     previews, export/render jobs and the scheduler loop.
//   - DRAMA-STORE-01: app reads/writes drama rows through
//     *repository.Repository directly; the Store/Tx ports are contract-only.
//   - DRAMA-SUBMIT-01: closed in the composition root. app.persistDramaTask
//     mints the grant with ControlService.GrantForTarget, stamps the task row
//     with the same target/consumer/grant/epoch tuple and writes the
//     TaskControlBinding in the task+DramaJob transaction. target.go supplies
//     the TargetRef/consumer/binding constructor that path uses.
//   - DRAMA-MATERIALIZER-01: app.DramaTaskResultApplier now applies a routed
//     terminal result through the scheduler's own sync path, serialized with
//     the scheduler tick by the production lease. PendingMaterializer remains
//     only as the fail-closed fixture default.
//   - DRAMA-SETTINGS-01: IsAutomaticVideoResolution mirrors the provider option
//     helper in app; unify them in a foundation helper when provider options
//     move out of app.
package drama
