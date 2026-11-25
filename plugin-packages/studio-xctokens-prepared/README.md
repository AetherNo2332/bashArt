# Studio · XC TOKENS

XC H3 与视频创作台接口适配；各模型由管理员实测后逐个启用。

报价来源 https://api.xctokens.com/pricing 与 /api/pricing（2026-11-06）。H3 合同来自同站公开创作台 /static/js/async/4671.fd80738f37.js。H3 支持 6 种比例；公开表单为 4–30 秒而报价只覆盖 4–15 秒，当前取交集。H3 高于 1080P 为原生生成后超分；供应商注明审核失败可能不退上游费用。Wan / Seedance 使用同站模型专用 JSON /v1/videos 合同；通用创作台的像素 size 与 Wan 的 resolution 冲突，因此不发送 size 和 content。当前仅开放16:9和文生视频。当前普通用户价格=成本/0.7、特邀用户=成本×1.25，向上保留三位小数。构建脚本不读取密钥、不调用模型；默认关闭全部型号，由部署测试结果决定启用。
