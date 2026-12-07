// Package payment owns fiat payment orders for the hosted workbench: top-up
// products, provider configuration rules, plugin callback verification,
// order state transitions, trade-bill reconciliation and CSV exports.
//
// Owner:
//   - order creation rules (product snapshot, settlement currency conversion,
//     idempotency, payment method selection, active-order cap);
//   - close/query state machines and the credit/closed evidence checks that
//     decide whether an order may be granted;
//   - verified notification inbox semantics (signature verification result is
//     supplied by the provider adapter, dedupe and single-credit rules live
//     here);
//   - reconciliation comparison, explicit difference reporting and CSV
//     assembly;
//   - provider manifests, option parsing and provider-config update rules.
//
// Non-goals:
//   - no database access: persistence is injected through the narrow Store
//     ports in ports.go and is implemented by internal/repository adapters at
//     the composition root;
//   - no wallet balance truth: granting credits or storage is one call into the
//     injected WalletCreditPort (the repository transaction that owns the
//     ledger), and this package never stores or derives balances;
//   - no HTTP routing, admin audit trail, plugin process lifecycle or secret
//     encryption; those stay in internal/app and the handler layer.
package payment
