# Slice 1 并行施工车道：W1 / W2 / W3（W5 不做）— 2026-12-15

User 2026-12-15：允许 W1–W3 并行，**减 W5**（W5 暂不做，等 W1–W3 收口后再决定）。

## 写域隔离（硬规则）

| 车道 | 可写 | 不可写（共享，留给 lead 的 integration lane） |
|---|---|---|
| W1（主车道，已在进行） | `capability/billing/**`、`migrations/00006_billing.sql` | `assembly/**`, `cmd/server/**`（W1-F integration 时 lead 统一收口）、identity/assets/audit/policysettings |
| W2 | `capability/identity/**`、`migrations/00007_identity.sql`（新号）、自己的测试 | `assembly/**`, `cmd/server/**`, `migrations/migrations.go`（W1-A 已改，别碰）、billing/assets/** |
| W3 | `capability/assets/**`、`migrations/00008_assets.sql`（新号）、自己的测试 | `assembly/**`, `cmd/server/**`, `migrations/migrations.go`、billing/identity/** |

- **共享文件 `assembly/slice1.go` / `slice1_wiring_test.go` / `assembly/admin_surface_test.go` / `cmd/server/main.go` 等一律由 lead 的 integration lane 串行收口**；并行期间能力包先完成 + 本包测试通过；集成后由 lead 跑全量 gate。
- 并行期间只跑本包测试（如 `go test ./capability/identity/... -count=1`、`go test ./capability/assets/... -count=1`），**不要在全树 `go test ./...` 上判红**（别的车道可能在半改状态）。最终全量 gate 由 lead 在所有车道结束后跑。
- `go run ./scripts/arch --scope capability/identity`（或 assets）可在本包内自检；最终全量 0 findings 由 lead 验。不许改 guard/baseline。
- 不在其他车道文件中修东西；发现需要改别人文件 → 写进报告/给 lead 消息，不自行改。
- 迁移编号：W1-A 已用 `00006_billing.sql`；W2 用 `00007_identity.sql`；W3 用 `00008_assets.sql`。不要改 00001–00006。若无需新迁移，不要造。
- W2 要注意：`identity/api` 40/40 符号、12/12 interface 已满；**不得新增顶层符号/interface**。保留旧 `Register` 签名，新增方法（方法不计符号）或复用 DTO 字段；改签名时必须列清并同步所有旧调用（`contracttest` 6 处、`identity_test.go`、`surface/http/handler_test.go` fakeAuth、`assembly/admin_surface_test.go`——最后一项共享，尽量别破它）。
- W3 要注意：`assets/api` 37/40 符号、12/12 interface；catalog facade 3/3 导出方法；不能直接加方法破 G1。需要换形/合并，或把新能力放 store/internal。
- W5 暂不做。W4 仍未开始（等 W1–W3）。

## W1 现状（进入并行时）

- W1-A（SettleRequest / usage / token 分档 / 迁移 00006 / store snapshot；18 文件）已实现，**正在独立 review**。
- W1-B（Order read / 整笔退 idem / Restore）、W1-C（原子写）、W1-D（支付）、W1-E（自动退款）、W1-F（钱包 HTTP/返佣 + assembly integration）待 W1-A review 通过后顺序做。
- W1 内部仍然**串行**（同一 billing 文件，不可并行多个 W1 Task）。
