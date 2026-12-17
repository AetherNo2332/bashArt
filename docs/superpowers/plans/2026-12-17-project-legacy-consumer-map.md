# Project 旧分镜/候选/导入入口 · 静态消费者去向表（2026-12-17）

范围：仅只读核对 `legacy-main` 旧实现与本轮 `integration/s4-platform` 决定。搜索是对旧 Web 源码的静态字面引用核对，不把旧 service/repository 单测当消费者，也不把旧入口恢复为兼容层。

| 旧能力 | 旧后端路由（`legacy-main/backend/internal/handler/project_workflow_routes.go`） | 旧 Web wrapper（`legacy-main/web/src/services/api/projects.ts`） | 静态调用线索 | 本轮决定 |
|---|---|---|---|---|
| CreateProjectShot | `POST /projects/:id/shots` (L73) | `saveProjectShot` (L594) | `legacy-main/web/src/services/api/project-agent-tools.ts:61` 内调用；该文件无静态 importer | 待核、不实现、不恢复 |
| ReplaceProjectUnitShots | `PUT /projects/:id/units/:unitId/shots` (L92) | `replaceProjectUnitShots` (L602) | 无 Web 调用方 | 同上 |
| CreateShotRevision | `POST /projects/:id/shots/:shotId/revisions` (L111) | `createShotRevision` (L614) | 无 Web 调用方 | 同上 |
| DeleteProjectShot | `DELETE /projects/:id/shots/:shotId` (L130) | `deleteProjectShot` (L598) | 无 Web 调用方 | 同上 |
| LinkShotAsset | `POST /projects/:id/shots/:shotId/assets` (L142) | `linkShotAsset` (L606) | `project-agent-tools.ts:66` 内调用；该文件无静态 importer | 同上 |
| UnlinkShotAsset | `DELETE /projects/:id/shots/:shotId/assets/:referenceId` (L161) | `unlinkShotAsset` (L610) | 无 Web 调用方 | 同上 |
| CreateProjectAssetCandidates | `POST /projects/:id/asset-candidates` (L173) | `createProjectAssetCandidates` (L618) | `project-agent-tools.ts:51` 内调用；该文件无静态 importer | 同上 |
| ConfirmProjectAssetCandidate | `POST /projects/:id/asset-candidates/:candidateId/confirm` (L215) | `confirmProjectAssetCandidate` (L622) | `project-agent-tools.ts:54` 内调用；该文件无静态 importer | 同上 |
| ListProjectAssetCandidates | `GET /projects/:id/asset-candidates` (L192) | `listProjectAssetCandidates` (L379) | 无 Web 调用方 | 同上 |
| ImportProjectUnits（候选/导入） | `POST /projects/:id/units/import` (`legacy-main/backend/internal/handler/project_unit_routes.go:80`) | `importProjectUnits` (L455) | 无 Web 调用方 | 同上 |

核对补充：

- 旧 Web 中仅 `project-agent-tools.ts` 引用了 `saveProjectShot`、`linkShotAsset`、`createProjectAssetCandidates`、`confirmProjectAssetCandidate`；在 `legacy-main/web/src` 搜索该文件名、`runProjectAgentTool`、`projectAgentToolNames` 均无 importer（除该文件自身定义）。故这些旧函数没有本仓现存 UI/路由消费者证据。
- `project-agent-tools.ts` 自身以及 `listProjectAssetCandidates`、`importProjectUnits` 在旧 Web 中也没有调用方；旧后端 service 测试只证明旧契约行为，不证明这个重写版本的消费者。
- 新模型由 Drama 拥有作品/分集/镜头/角色与相关编排，Project 保留项目头、素材目录、生命周期/写闸与资产引用；不建 shot/unit/candidate 表。没有新消费者证据前不恢复旧六个分镜方法、候选或导入入口，也不搬迁旧阈值。
- 搜索基准：`legacy-main` 只读；新实现 `backend/modules/project`、`backend/modules/drama`（2026-12-17 `integration/s4-platform`）。若后续旧页面迁移需求出现，必须重新补实际消费者与安全边界后再决定。
