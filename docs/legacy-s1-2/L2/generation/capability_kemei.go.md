# `capability_kemei.go`

> 域：generation · 角色：Kemei Seedream 5.0 官方精确像素预设表 · 迁移判断：收敛合并 · 代码量：约 27 行（非空）

## 1. 角色（承担什么）

为 `km-kemei-seedream` 协议提供 3 档 × 8 比例的精确像素尺寸表（1k/1.5k/2k，共 24 项），供默认能力配置使用。注释强调档位不能由通用像素阈值推断（`:1-6`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 比例顺序：`1:1,4:3,3:4,16:9,9:16,3:2,2:3,21:9`；每档 8 个精确尺寸（如 1k：`1024x1024/1152x864/864x1152/1424x800/800x1424/1248x832/832x1248/1568x672`；2k 最大 `3136x1344`）（`capability_kemei.go:8-26`）。
- ✅ 生成预设 `ImageSizePreset{Tier,Ratio,Width,Height,Size}`；供 `DefaultImageCapabilityConfig("km-kemei-seedream")` 使用，默认尺寸 `2048x2048`（`capability_defaults.go:31-41`）。
- ✅ 无校验逻辑；纯数据，非法不了（宽高直接 `Atoi`，表内均合法）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_defaults.go:34`。
- 下游：无（纯数据）。
- 跨域边：属于“渠道能力种子数据”，不构成独立业务边；绿地归 `channeladmin` 的协议/模型种子模板或 provider manifest。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：精确的供应商像素表是真实渠道知识，不能丢；注释点出“档位不能由像素阈值推断”很关键（对应绿地的显式预设、不做相似度猜测）。
- 反例：模型专用数据硬编码在 generation 核心包并随代码发版；新模型要改核心包。绿地应数据化（种子 JSON/manifest）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin`（模型默认能力模板种子）或 `capability/provider` 的 manifest 数据；不进 `capability/generation` 规则代码。
- 保留：24 个精确尺寸与档位/比例对应。
- 改变：不猜档位；不内嵌在引擎。
- 最小测试：表 24 项、每项 Size == `WxH`、档位映射与默认 `2048x2048` 命中 2k/1:1。

## 6. 证据

- `backend/internal/generation/capability_kemei.go:8-26` — 完整预设表。
- 使用点：`backend/internal/generation/capability_defaults.go:31-41`。
