// Package text owns the provider wire rules for text generation: request and
// response projections for the text wires, thinking-chain configuration,
// streaming usage projection, SSE and agent stream parsing, @mention
// normalization, and text replay read rules.
//
// The package is deliberately transport-free. It never performs network
// requests, never opens database connections and never touches task state.
// Callers (cmd/server/bootstrap and the task control plane) own transport,
// persistence and lifecycle:
//
//   - thinking and usage rules project onto request/response maps;
//   - stream parsing consumes bytes handed in by the caller and reports
//     deltas through callbacks;
//   - agent request expansion converts the protocol-neutral canonical request
//     into per-wire bodies;
//   - replay rules read through the ReplayStore port so the package never
//     imports repository or task.
//
// Non-goals: this package does not own the task state machine, retries,
// leases, billing, cloud agent conversations, HTTP clients, SSRF policy, or
// media storage. Those stay in their own domains; text only answers "how is
// this text wire encoded and decoded".
package text
