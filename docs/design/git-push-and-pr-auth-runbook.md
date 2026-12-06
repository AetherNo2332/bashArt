# Git 推送与 PR 创建故障排查手册

状态：操作记录。适用于 Windows 工作站、Git for Windows、独立 worktree 和 GitHub HTTPS remote。

本文只记录工具链排障，不改变仓库业务代码、部署方式或凭据策略。

## 1. 先分清三类失败

| 现象 | 类别 | 判断依据 |
| --- | --- | --- |
| `schannel: failed to receive handshake`、`gnutls_handshake()`、`unexpected eof while reading` | 代理或 TLS 链路 | `git ls-remote` / `git fetch` 在认证前失败 |
| `fatal: not a git repository: <拼接后的路径>`，或 `git status` 显示了另一个工作树 | worktree 路径混用 | `git rev-parse --show-toplevel` 不是当前 worktree |
| 命令在 `CreateProcess` 阶段被拒绝，或明确提示 blocked by policy | 本地工具安全策略 | 没有发出 HTTP 请求，也没有 GitHub 状态码 |
| GitHub 返回 `401` / `403` | GitHub 认证或权限 | 请求已到达 GitHub，响应体有 API 错误 |

处理顺序固定为：先确认 worktree，再确认 TLS，再处理认证或 PR。不要把 TLS 握手失败当成 GitHub 登录失败。

## 2. worktree 路径

独立 worktree 的 `.git` 通常是指向主仓库 `worktrees/<name>` 元数据的文件，不是完整仓库目录。

在 worktree 根目录先执行：

```powershell
git rev-parse --show-toplevel
git status --short
```

`--show-toplevel` 必须指向当前 worktree。`git status` 只能出现本次预期文件；如果突然出现主工作树的大量修改，立即停止操作，不要提交。

### 不要混用 WSL 与 Windows 路径

在 WSL 中手动设置 `GIT_DIR` / `GIT_WORK_TREE`，再去操作 Windows worktree，容易出现：

```text
fatal: not a git repository: /mnt/.../F:/.../.git/worktrees/...
```

路径同时出现 `/mnt/...` 和 `F:/...` 就说明 shell 层级已经混了。优先在 Windows PowerShell 的 worktree 根目录运行原生 `git.exe`；如果必须使用 WSL，先确认实际 Git 可执行文件和 `git rev-parse --show-toplevel`，不要凭路径猜 `GIT_DIR`。

## 3. 代理与 Windows TLS

本机设置了 `HTTP_PROXY` / `HTTPS_PROXY` 时，Git 和 curl 都可能先走代理。代理握手失败和 GitHub 认证失败的表现完全不同。

### 最小连通性检查

```powershell
git ls-remote --heads <remote> <branch>
curl.exe -I --max-time 20 https://github.com
curl.exe --ssl-no-revoke --noproxy '*' -I --max-time 20 https://github.com
```

如果带代理失败、绕过代理成功，问题在本地代理或代理到 GitHub 的 TLS 链路，不在仓库权限。

### 临时直连推送

只在确认代理链路故障且需要临时直连时，按命令清理代理并按需关闭 schannel 吊销检查：

```powershell
$env:HTTP_PROXY = ''
$env:HTTPS_PROXY = ''
$env:ALL_PROXY = ''
$env:NO_PROXY = 'github.com,api.github.com'
$env:GIT_TERMINAL_PROMPT = '0'

git -c http.proxy= `
    -c https.proxy= `
    -c http.sslBackend=schannel `
    -c http.schannelCheckRevoke=false `
    push -u <remote> <branch>
```

约束：

- `http.schannelCheckRevoke=false` 只允许作为当前命令的临时参数，不要写入全局 Git 配置。
- 不要用 `http.sslVerify=false` 绕过证书校验；那会扩大到中间人风险。
- `http.sslBackend=openssl` 可用于观察不同 TLS 错误，但不等于修复。
- 如果组织策略要求吊销检查，应修代理、CRL 或网络出口，不要长期关闭检查。

### 推送后的核验

```powershell
git rev-parse HEAD
git ls-remote --heads <remote> <branch>
```

远端 SHA 与本地 `HEAD` 一致才算推送成功。不要只看 `To https://...` 或 GitHub 输出的 `Create a pull request ...` 提示。

### 重写已推送分支

只有在确认分支归本次工作所有、没有其他人基于它开发时才重写历史。使用完整远端 ref 做租约保护：

```powershell
git ls-remote --heads <remote> <branch>
git push --force-with-lease=refs/heads/<branch>:<old-remote-sha> `
    <remote> <branch>:refs/heads/<branch>
```

`--force-with-lease=<ref>:<expect>` 的 `<ref>` 使用远端完整 ref。只写远端跟踪分支的简写时，Git 可能不把租约绑定到目标 ref，最终表现为：

```text
! [rejected] <branch> -> <branch> (non-fast-forward)
```

先核对 `<old-remote-sha>` 与远端当前值一致，再执行强制更新；推送后重新核对远端 SHA。不要用无租约的 `--force` 替代。

## 4. 凭据和 PR 创建

### Git push 与 API 是两条认证路径

`git push` 由 Git 自己调用 credential helper，凭据留在 Git 进程内，因此可以直接成功。

本次被本地策略拒绝的是一个组合命令：先用 `git credential fill` 取出 token，再写入 `Authorization: Bearer`，最后用 curl 调 GitHub API。拒绝发生在 `CreateProcess` 阶段，没有 HTTP 状态码；这不是 GitHub API 返回 401/403。直接读取或复制浏览器 Cookies 数据库也同样会被拒绝。

因此：

- 不要从 credential helper、浏览器配置或凭据文件里抽取 token 拼进命令。
- 不要把 token 写进 URL、日志、临时脚本输出或 PR 正文。
- 不要通过读取浏览器 Cookies 绕过登录。

### PR 不是 Git 协议能力

`git push` 只能创建或更新远端分支，不能创建 GitHub Pull Request。安全路径是：

1. 在已登录 GitHub 的浏览器打开比较页：

   ```text
   https://github.com/<owner>/<repo>/compare/<base>...<branch>?quick_pull=1
   ```

2. 或使用已安装并完成认证的 GitHub CLI：

   ```powershell
   gh pr create --draft --base <base> --head <branch> --title "<title>" --body-file <body-file>
   ```

3. 如果宿主环境已经提供 `GH_TOKEN` / `GITHUB_TOKEN`，让 `gh` 或 API 客户端直接读取环境变量；不要把变量值打印到终端，也不要回显到工具输出。

### 交付时必须分开报告

- 分支已推送：给出远端分支名和远端 SHA。
- PR 已创建：给出真实 PR URL；只有分支推送不能写成“PR 已创建”。
- 如果 PR 未创建：说明阻塞点是浏览器登录、gh 未安装还是本地凭据策略，并给出可直接打开的比较页链接。

## 5. 推荐收口流程

1. 在 worktree 根目录确认 `git rev-parse --show-toplevel` 和 `git status --short`。
2. 用 `git ls-remote` 确认远端基线没有前进；必要时先 rebase。
3. 需要时按命令临时直连并推送；不要全局关闭 TLS 校验或吊销检查。
4. 用远端 SHA 与本地 `HEAD` 核对推送结果。
5. 检查版本号和 changelog；有版本变更时运行 `node scripts/changelog.mjs --check`。
6. 通过浏览器或已认证的 `gh` 创建 PR；失败时保留真实错误，不伪造 PR 状态。

## 6. 反模式

- 把 `schannel` 握手失败误判成 GitHub 账号或仓库权限问题。
- 在 WSL 和 Windows Git 之间反复切 `GIT_DIR` / `GIT_WORK_TREE`，直到 `git status` 指向错误工作树。
- 为了“让命令过”而长期关闭证书吊销检查或证书校验。
- 为了创建 PR 而读取 credential helper、浏览器 Cookies 或密码管理器。
- 只凭 `git push` 成功或 GitHub 的网页提示就宣称 PR 已创建。
- 在失败原因未分类前连续重试；每类失败最多验证一次，然后切换路径或请求用户决策。
