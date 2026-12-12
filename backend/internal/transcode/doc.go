// Package transcode 提供无业务语义的媒体探测、播放副本转码与尺寸修复决策。
//
// Owner：ffprobe 容器探测（显示旋转宽高换算、时长与容器标签）、MP4 codec 判定、
// ffmpeg H.264/AAC 浏览器兼容播放副本生成、缺失宽高的修复决策。
//
// Non-goals：不负责 OSS 鉴权与上传下载策略、HTTP Range 响应、资源/素材数据库事务、
// 计费，也不感知 task/canvas/drama 等消费者语义。远端读取由调用方通过窄
// SourceOpener 注入，尺寸回填通过窄 DimensionStore 端口写回。
package transcode
