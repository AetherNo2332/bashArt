# Studio · 二春视频超分

视频节点画质增强：私有上传、幂等提交、异步轮询与鉴权保存结果。

依据二春 /v1/models 实时合同（2026-11-17）。视频必须先私有上传获取 media_id。仅发送 model、input_videos、resolution、frame_rate；不发送时长、画幅、音轨开关或码率。Studio 按源资源时长预扣，按输出时长结算。源文件上限 256 MiB，Studio 处理时长上限 180 秒；沿用现有工具源尺寸限制。帧率开放 30/60/120 fps。创建 202 后保存任务 ID，完成后鉴权下载 content，不重复提交。
