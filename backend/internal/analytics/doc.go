// Package analytics owns the read-only operational statistics of the admin
// workspace: overview and trend aggregation, finance rollups, API call log
// decoration, enrichment and CSV export.
//
// Owner:
//   - pure aggregation of task, activity and upstream-call snapshots into
//     KPI, trend, model, user and failure views;
//   - settled-order finance rollups and their allocation to KPI/trend/model
//     rows;
//   - redaction-safe API call log decoration, upstream payload enrichment and
//     CSV formatting.
//
// Non-goals:
//   - any write path (pricing, billing, task state, API call log persistence);
//   - direct database/repository access; callers load snapshots and pass them
//     in;
//   - HTTP handling, permission checks and admin-only authorization decisions;
//   - importing internal/app, internal/handler, internal/service,
//     internal/repository, internal/task or internal/billing (v0.1 of this
//     package only consumes read-only model snapshots and caller-provided
//     callbacks, including credit cost);
package analytics
