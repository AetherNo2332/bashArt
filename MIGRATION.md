# bashArt 仓库迁移

bashArt 从 `AetherNo2332/open-ai-canvas4AI` 迁入，继续保留原始提交、合并关系与 MIT 署名。影策上游为 `ddcat-ai/open-ai-canvas`；迁移不代表上游维护者对本分支的背书。

冻结源基线 S：`799f3266c8f812684018ec5669afd0175224d4b3`（tree `92c63f14cbe5e43c194d33de69dc1da283aeb2e0`），由源仓库 PR #190 合并；其中包含 #179–#189 的原始提交与合并祖先。

## 获取源码

```bash
git clone https://github.com/AetherNo2332/bashArt.git
cd bashArt
# 已有检出可保留原 origin，另加明确的新 remote：
git remote add bashart https://github.com/AetherNo2332/bashArt.git
git fetch bashart
```

## 独立发布

新构建使用以下镜像，均须固定到对应 Release 或 digest：

- `ghcr.io/aetherno2332/bashart-backend`
- `ghcr.io/aetherno2332/bashart-web`
- `ghcr.io/aetherno2332/bashart-agent`
- `ghcr.io/aetherno2332/bashart-docs`

仓库管理员审核命名空间与质量门禁后，才可显式设置 `BASHART_PUBLISH_ENABLED=true`。`quality.yml` 独立运行，不受发布开关影响。官方文档自动部署还需单独配置 `DOCS_AUTO_DEPLOY`，迁移本身不启用它。

首次应用 Release 前，必须先通过独立 docs 工作流构建、验证并发布新的 `bashart-docs:docs-main`，应用发布才能生成有效的 `docs-image.json`。文档 digest、OCI 源码仓库和 revision 必须对应 bashArt；不能借用同 owner 的旧文档镜像。

Host Updater 默认读取新仓库。显式配置 `open-ai-canvas` 或 `open-ai-canvas4AI` 时仍解析其原有 `open-ai-canvas-*` 镜像，旧部署不会仅因 owner 相同而切换到新镜像。安装脚本把所选仓库写入更新器的受限环境文件。`CANVAS_*` 配置名、安装/状态目录、Socket、systemd 服务名及 `open-ai-canvas-host-updater-linux-{amd64,arm64}` 文件名继续保留，避免破坏运维合同。

历史 Release、镜像、更新器二进制与回退证据保留在原仓库，链接继续指向原来源。新仓库不把旧二进制重新标记为 bashArt 构建，也不把导入的旧 tag 当成新发布。请选择新仓库中实际生成并验证的 Release。

仓库迁移与生产上线、数据库升级、停机窗口及回退是独立操作。本变更不修改现有服务器部署、数据或凭据；生产迁移必须另行备份和验证。
