# bashArt (Greenfield)

全新架构重写的 **bashArt** 主仓（原 v1 代码基线已完整归档于远端分支 `legacy/main`）。

## 仓库结构

- `backend/`：Go 模块，严格遵循五层职责边界（`cmd/`、`assembly/`、`foundation/`、`capability/`、`modules/`）与 `migrations/` 唯一迁移目录，由 `backend/scripts/arch/` 执行 G1–G7 零豁免静态与孤立构建门禁。
- `docs/greenfield/`：整体施工 Map 与各分片设计/验收文档。

## 本地验证（Backend Slice 1）

```powershell
Set-Location D:\DevProjects\bashArt-greenfield\backend
powershell -ExecutionPolicy Bypass -File .\scripts\arch\check.ps1
go test -count=1 -race ./...
```

## 施工文档索引

- **总索引与裁决对照表**：[docs/README.md](docs/README.md)
- [整体施工 Map](docs/greenfield/00-overall-construction-map.md)
- [第一分片施工规范（Day 0 + W1-A）](docs/greenfield/01-slice-day0-and-w1a-spec.md)
- [第二分片施工规范（W1-B & W1-C：Batch 2A / 2B）](docs/greenfield/04-slice2-w1bc-spec.md)
- [Agent SDK 2.0 对齐稿（Slice 4 前瞻）](docs/greenfield/02-slice4-agent-sdk-v2-alignment.md)
- [Agent SDK 2.0 边界裁决记录](docs/greenfield/03-slice4-boundary-decisions.md)
- [Gen2 架构定稿归档](docs/design/gen2/domain-package-discipline-2026-12-14.md) · [前端绿地施工总纲](docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md) · [Canvas 2.0 设计总览](docs/design/gen2/canvas2/README.md)
