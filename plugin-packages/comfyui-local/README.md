# 本地 ComfyUI 视频

局域网内的 ComfyUI 没有 AutoDL.Art 那种「工作流包装成异步任务」的网关层，插件直接对接 ComfyUI 原生接口：先把参考图传到 `/upload/image`，再把工作流图提交给 `/prompt`，然后用 `/history/{prompt_id}` 轮询，最后从 `/view` 取回 mp4 交宿主转存。

当前内置的工作流是 MiniMax H3 多参考图生视频（`dancai14`，单采 14 步拟合特效的显存优化版）：`MiniMaxH3ReferenceToVideo` 有 6 个参考图槽位，`ResolutionSelector` 决定画幅与像素预算，`PrimitiveFloat` 决定时长，`UnloadTextEncoder` 在采样前卸掉文本编码器与 VAE 释放显存，`VHS_VideoCombine` 输出 h264 mp4。参考图不足 6 张时，剩余槽位沿用工作流自带的 `example.png` 占位；噪波种子每次请求随机生成。

## 渠道怎么配

1. 后台「新增渠道」：名称随意，Base URL 填 ComfyUI 地址（例如 `http://192.168.1.20:8188`），API Key 填 `local` 占位（插件不发送鉴权头）。
2. 该渠道「新增模型」：能力选视频，调用协议选「本地 ComfyUI」，模型 ID 填 `minimax_h3_dancai14`。
3. 模型分辨率从 6 个「画幅 · 像素预算」档里选（`16:9 · 1.0MP`、`16:9 · 2.0MP`、`9:16 · 1.0MP`、`9:16 · 2.0MP`、`21:9 · 1.0MP`、`21:9 · 2.0MP`），默认 `16:9 · 1.0MP`。前半段决定 `ResolutionSelector.aspect_ratio`，后半段决定 `megapixels`。
4. 每个分辨率档都要配价格档，否则画布上该档位置灰、不可选。
5. 渠道最大并发建议设为 1：ComfyUI 单机串行执行，多开只会让任务排在它的队列里。

## 前置条件

- ComfyUI 需以 `--listen 0.0.0.0` 启动，否则局域网内其他机器访问不到。
- ComfyUI 的 input 目录里要保留工作流自带的 `example.png`，缺位槽位靠它占位。
- ComfyUI 侧要装好 `UnloadTextEncoder` 自定义节点（显存优化用的采样前卸载），装不上时 `/prompt` 会直接报 `node_errors`。
- 后端环境变量 `CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS` 必须放行 ComfyUI 的主机名或 IP，否则渠道保存与出站请求都会被拦。

接口细节、字段映射与限制见 [docs/interface.md](docs/interface.md)。
