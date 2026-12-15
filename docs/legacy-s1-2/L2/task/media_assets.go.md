# `media_assets.go`

> 域：task · 角色：媒体产物归属/时长/素材登记 · 迁移判断：改判修订 · 代码量：约 157 行

## 1. 角色（承担什么）

媒体产物落库后的三件事：解析归属项目、读取音频实测时长、按恢复检查点登记为已确认素材。

## 2. 业务逻辑（可验证的事实）

- ✅ `MediaTaskProject`：ProjectID 空→空；先查画布项目映射取 ProjectID；再查项目；项目不存在时若 ecommerce 项目存在→空串（只进素材库）；否则 404；归档项目拒绝（`media_assets.go:25-56`）。
- ✅ `AudioOutputDuration`：非 audio→0；结果缺资源 ID、资源不存在、`DurationMs<=0` 都报错（不静默按 0 计费）（`:60-76`）。
- ✅ `RegisterRecoveredMediaAssets`：逐检查点项；已有 assetVersion 表示已登记→跳过；资源必须 ready；素材 ID 确定性 `GenerationMediaAssetID(taskID,index)`；已存在则保留用户编辑；写 asset 前校验结构化配额；`metadata.source=generation-task`、`generationEffectKey=materialize:<taskID>:<index>`（`:79-164`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/media_recovery.go` 的登记流程、终态 `RegisterTaskOutputFromTask`；下游：`repository`（CanvasProjectForUser / ProjectForUser / EcommerceProject / AssetRepresentationsForTask / AssetForUser / UpsertAsset / LinkAssetToProject…）、`platform`、`assets`。跨域边：task → assets、canvas 项目、ecommerce（待撤）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task 直接 import gorm 与 repository，判 `gorm.ErrRecordNotFound`，跨域读画布/电商项目；ecommerce 残留；素材构造与结构化配额（assets 域规则）写在 task 包。做得好：确定性素材 ID + `generationEffectKey` 幂等，重放不重复建素材且不覆盖用户编辑；音频时长缺失进费用核对（不能按 0 计费）。

## 5. 绿地重写落点（What if rewriting）

素材登记归 `capability/assets`（幂等键 taskID+index）；task 只通过 assets api / `ResultSink` 调用，本域 `view` 输出资源引用。删 ecommerce 分支；task 不 import database/sql/gorm（G5）。`AudioOutputDurationMs` 走 assets api。最小测试：重复登记不产生第二素材、保留用户编辑；缺时长报错。

## 6. 证据

`backend/internal/task/media_assets.go:25-56,60-76,79-164`；ecommerce 退役 PR13 README §三；共享 ID 规则 `assets.GenerationOutputID`。
