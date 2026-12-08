# Windows 和 macOS 下游发行版

在仓库 Releases 中选择带 `+hawk.N` 的版本。Windows 使用 `magpie-windows-amd64.exe` 或 `magpie-windows-arm64.exe`。退出托盘中的 Magpie，再从「下载」打开对应程序。已经装有相同或更新官方版本时，退出后将下载件复制到原安装目录并命名为 `magpie.exe`。Mac 选 `magpie-darwin-arm64.dmg`（Apple Silicon）或 `magpie-darwin-amd64.dmg`（Intel），退出 Magpie，将应用拖到「应用程序」。本 fork 首次发行的 Mac 应用采用 ad-hoc 代码签名。首次打开如果遇到 Gatekeeper 提示，可在系统设置的「隐私与安全性」核对并允许这份应用。

在设置中使用默认更新来源，选择「尝鲜版」并启用更新检查，即可接收已发布的预发行版和正式版。稳定、每日按本仓库成功发布的时间每周、每日选版，更新文件来自本仓库。首次迁移建议保留现有可执行文件或 `.app` 的副本，方便换回。

「稳定版」和「每日版」的默认查询、主更新源失败后的备用查询，以及「仅 GitHub」来源，都读取本仓库 `update-feed` 分支的通道清单。切换通道会重新检查更新；通道版本低于或等于已安装版本时，继续使用当前版本，不降级、不重装。备用查询读不到通道清单时报告错误，不改追尝鲜版；安装包仍须通过本仓库的签名校验。

## 自动压缩接续

在同一个主对话里明确选择 Responses provider，会先把原压缩项交给目标线路。原写入 Key 已移除或停用时，同一 provider 下的当前 Key 也可以尝试；不会因为 provider 名称未变而在本地拒绝。原写入者仍可参与调度时，保持其会话归属；隐式 Codex 登录路由、旁路任务和向原写入者索取摘要沿用各自的边界。

能直接读取时只调用目标线路。目标开启错误透传（`passErrors`）时，上游拒绝直接交给 Agent，不启动恢复；关闭透传时，新线路明确拒绝密文后，Magpie 会先排除独立的推理项，再尝试以下恢复方式。

1. 新版本在原生压缩成功时从压缩前可读消息和工具结果截取最多 24 KiB 文字，和写入者记录一起加密保存到本机。每项摘录最多 4 KiB，总体保留开头和最近部分。最近 128 个检查点保留摘录，最长 30 天。接续优先使用匹配的摘录，原账号欠费、停用或离线均可。
2. 对同机旧对话，Magpie 还可从当前 Codex 主目录的活动或归档 JSONL 记录中读取摘录，要求本机直连、线程与压缩密文同时匹配，只读取截至该次压缩的可见内容。
3. 找不到本地材料时，已知的原写入者可提供可读摘要。写入者也失败时，普通对话仍会把当前请求中可见的消息交给目标，并要求它说明早期上下文缺失、在需要时向你补问。只有密文、连写入者身份也未知且无匹配本地记录时，保留目标端错误。恢复单份压缩项，旁路任务及 Codex 隐式登录路由沿用上游规则。

`/responses/compact`、`/responses` 加 `compaction_trigger`、`/responses` 加摘要提示是不同的生成方式。前两种可以产生原生密文，下一轮按实际收到的压缩项处理；第三种如果返回可读摘要，下一轮直接沿用它。转发 `/responses/compact` 时保留上游返回的 `output`，在账号适配层用 trigger 模拟该端点时，Magpie 会保留输入中的 user 消息，再追加原生压缩项。普通 trigger 的流式输出由上游决定。

在「路由」里点开请求，可以看到本轮携带的原生压缩项由谁生成。请求成功后，详情会显示实际应答的服务商，以及它使用了原压缩项、本地摘录、写入者摘要，还是仅使用了可见消息。

### 参考实现中的取舍

| 项目与审阅版本 | 与此 fork 有关的实现 |
|---|---|
| [CC-Switch](https://github.com/farion1231/cc-switch/blob/f19a9d4/src-tauri/src/proxy/opaque_state_rectifier.rs) | 转发原生 Responses 时有按拒绝结果整流的路径。它自己封装的摘要可以还原成文字；第三方密文在整流时可能换成占位说明。本 fork 借用先试再处理的顺序，通过写入者取得有内容的摘要。 |
| [gpt-load](https://github.com/tbphp/gpt-load/blob/cfc6a6d/internal/codexrecovery/sanitize.go) | 按错误类型与被拒密文清理 reasoning 等可拆状态，保留无法重建的 compaction。这里同样区分推理项和唯一的历史摘要。 |
| [sub2api](https://github.com/Wei-Shaw/sub2api/blob/00c51f0/backend/internal/service/account.go) | 在账号层记录 compact 能力，支持自动判定、强制开关和独立模型映射。账号能生成压缩，与它能读取某份外来密文是两件事。 |
| [new-api](https://github.com/QuantumNous/new-api/blob/cb074d3/relay/responses_handler.go) | 有专用 compact 分支，按端点允许的字段构造请求，再交给渠道适配器。 |
| [FanAPI](https://github.com/Fansky123/FanAPI/blob/9f6d649/internal/handler/llm_upstream.go) | 在 Responses 渠道上把压缩请求送往独立的 `/responses/compact` 地址。 |

## 同步与恢复

`main` 维护 fork 改动。每个上游版本对应一个独立合并后的源码提交，发布 tag 指向该提交。`fork-sync.yml` 每 15 分钟检查上游已经发布的 Releases。构建任务在指定上游 tag 上通过 `git apply --3way` 合入 fork 相对基线的改动。冲突或验证失败将停止该版本的发布，上一份已发布安装包继续可用。维护者在 `main` 解决冲突后，可以手动运行 `fork-release.yml` 并传入对应的上游 tag。

当前补丁基线为上游 `v0.1.5874`（`5850ca2f`）。升级基线时先在 `main` 合并上游，逐处保留上述定制，再更新 `fork/prepare.sh` 中的基线提交。发布验证同时覆盖 HAPI 身份、压缩接续、请求头清理、错误透传、并发，以及上游的首字超时与 T3 Code 识别。

Windows 自更新需要 `.exe`，Mac 自更新需要 `.zip`，首次安装用 `.dmg`。CI 生成 `SHA256SUMS`，用本仓库的 Ed25519 私钥签名，并生成 GitHub 构建来源证明。更新通道的指针在 `update-feed` 分支。仓库设置中的 `FORK_UPDATE_SIGNING_KEY` 是后续版本的签名凭证，客户端内置公钥在 `internal/update/signed.go`。

## HAPI 托管的 Agent 与更新监测

候选版本 `v0.1.5371+hawk.1`（尚未发布）将 HAPI 托管的 Codex 请求依据 HAPI 客户端名和 Codex 请求头识别，路由和用量显示为 Codex，专用转发处理也按 Codex 执行。HAPI 启动的 Claude Code SDK 保留 Claude Code 请求头，使用对应的模型档位和辅助请求处理。旧的请求记录保留原来的名字。无需新增配置选项。

同步流程每次优先构建最新的缺失版本，最多同时构建两个版本。相同源码对一个失败版本最多自动尝试两次；修复源码后会重新尝试。所有上游版本仍会被发现，积压版本随后补齐。合并冲突或任何必需检查失败均不发布。

`magpie-updates-watch.timer` 每 30 分钟检查同步任务。同步超过 45 分钟没有启动且当前没有运行时，`watch_updates.py` 用本机已登录的 GitHub CLI 触发一次同步。GitHub 若明确返回 `Actions has been disabled for this repository`，巡检记录拒绝时间并暂停自动提交。之后继续查询运行记录，发现同仓库有新同步或发布任务时恢复调度。用 `systemctl status magpie-updates-watch.timer` 查看计划，用 `journalctl -u magpie-updates-watch.service` 查看调度状态。GitHub 解除禁用后，可先手动启动 `fork-sync.yml` 以确认恢复。

HAPI 拉起 Codex 时，上游收到 Codex TUI 的整组客户端头：`Originator: codex-tui`、`codex-tui/<传入版本>` User-Agent，以及原有的会话、轮次和功能请求头。版本、系统、架构和终端取自传入请求，不固定到本机版本。已有明确身份的 `codex_exec`、`codex_cli_rs` 等独立入口保持原样。HAPI 拉起 Claude Code 时，上游收到 Claude Code 原有的客户端和 SDK 请求头。

这些 Agent 请求在应用透传头及供应商自定义头之后，会清除 HAPI/Magpie 的归属标识。已识别 Agent 的 User-Agent 和 Originator 优先；供应商固定值仅作未识别客户端的兜底。因此同一供应商保存 `Originator: codex-tui`，也不会把 `codex_exec` 或 Claude Code 变成 TUI。五个会话及功能透传项可以保留，认证、会话及轮次状态等不透明值保持原样。图片、嵌入等辅助 API 也沿用调用者的身份。

网关之间的内部通信协议保留，最终向普通供应商发送时再处理。工具定义、系统提示词和聊天正文不因这个功能而改写；HAPI 提示词中的署名等内容仍属于正文。这项修改约束请求头身份，不把网络传输实现变成 Agent 原生网络栈。默认生效，无需新开关。

## 所有供应商出口的请求头清理

`v0.1.5371+hawk.2` 将请求头清理扩展到没有 Agent 来源的请求。
Windows 文件版本写入第四段 fork 修订号（本版为 `0.1.5371.2`），让下载文件能覆盖同一上游版本的旧修订。
供应商测试、协议检测、模型列表（含 Gemini、Azure、Kilo）、余额检测与读取、倍率读取，
以及网关的压缩、摘要、路由判定、图片、视频、嵌入和实时连接，都在对应的发送路径清理
Magpie/HAPI 的归属标识。插件宿主的 fetch、Node HTTP/HTTPS 和 HTTP/2 出口也执行清理。
普通供应商在签名前清理，公共发送方法再次检查；内部远程网关协议在到达最终供应商前保留。

已识别的 Codex/Claude Code 继续使用实际传入的客户端身份和版本。面板请求没有真实 Agent
来源时省略 User-Agent，不虚构 Codex 或 Claude Code。选择“以客户端测试”时使用原有的
客户端身份来源。旧的“关闭发送 Agent User-Agent”设置现在表示省略该头；清洁的自定义值
仍可使用。设置里不再有“关闭后以 magpie 身份发送”的提示，不需要新增开关或修改配置。

清理覆盖请求头名称及归属值，包括 User-Agent、Originator、Via、Referer、X-Title、
X-Magpie-* 和 X-Hapi-*。认证值和不透明的会话、线程、轮次标识不按词匹配改写。
自定义路由头中用 `${sessionId}`、`${threadId}` 等占位符传递的标识也保留；模板里明确写出的归属标识仍会清理。
原生压缩项、聊天正文、提示词和工具定义不因这项改动改变；TLS 和其他网络实现也不改变。
插件直接操作原始 socket、启动外部程序或自行实现网络协议不属于宿主 HTTP 接口的控制范围。
请求头清理不能证明第三方无法从正文或传输行为辨认中转。

后续出站审计及尚不能保证的边界见 [供应商出站审计](OUTBOUND-AUDIT.zh-CN.md)。

`v0.1.5371+hawk.3` 修正清理时的协议边界：上传格式、HTTP/2 路径和敏感头标记保留，
fetch 不再为清理头部而重新构造 Request、转移请求体流。Bun 自动升级前先检查头部处理
所需接口，不兼容的候选版本沿用现有回退机制，保留可用运行时。发布测试从合并后的源码
读取 Bun 最低版本，避免上游升级后测试因旧运行时而跳过。Agent 版本仍取自实际请求，
没有新增设置。Windows 文件版本为 `0.1.5371.3`。

`v0.1.5933+hawk.2` 补齐 Codex 后端直通、后台模型列表、图标、GLM 搜索、
Tavily 额度、MCP 与插件原生 WebSocket 的出口清理，以及新生成的辅助身份资料。
Windows 文件版本为 `0.1.5933.2`，无需修改配置。发布 CI 在实际合并源码上检查
这些出口及内部 MCP 协议的兼容性。具体范围和剩余边界见上述审计记录。
