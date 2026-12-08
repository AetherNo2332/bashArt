# S0 媒体边界审计

从 `backend` 运行。四类报告使用 Node 和 `web` 已安装的依赖，TypeScript/TSX 解析复用 `web/eslint.config.js`。

```sh
go run ./cmd/media-boundary-audit --format json --baseline ./cmd/media-boundary-audit/ingest-baseline.json
go run ./cmd/media-boundary-audit --format csv --baseline ./cmd/media-boundary-audit/ingest-baseline.json
go run ./cmd/media-boundary-audit --format ingest-baseline
```

报告覆盖摄取/下载、URL 改写、签名/分发和前端媒体缓存。每行列出能力、符号、文件、行号、属主标记和基线归属。Go 扫描沿用 `architecture.InScope`，匹配 AST 标识符及对应的 URL 改写字符串/JSON 标签。前端扫描 `web/src` 下的生产 TS/TSX，匹配约定的缓存符号。

`ingest-baseline` 格式只扫描 Go，输出按文件、能力、符号聚合的命中次数，可将 stdout 保存为冻结基线。重跑审计时传入该快照，同组内超出冻结次数的触点显示 `inBaseline=false`。所有模式只向 stdout 输出。扫描结果是迁移盘点信号，包含声明、导入和引用。S1 的调用门禁随门面接线启用。
