# 供应商出站审计

审计基准：`0.1.5916+hawk.2` 的发行源码
`88abaabee032f16dc99c9b39de60f391e31a818c`，以及生成它的 fork 主线
`22532c58`。补丁提交为 `5b39a98d`，发行目标为 `v0.1.5933+hawk.2`；
以 GitHub Release 与更新通道清单确认发布完成。旧安装版不包含下面的修复。

## 已复现的遗漏与补丁

| 出站位置 | 已安装版本的遗漏 | 补丁行为 |
| --- | --- | --- |
| Codex 原生后端直通、后台 `/models`、退出后转发器 | 共享头部复制器可保留 HAPI UA、Originator 和宿主专用头 | 在复制到出站请求时恢复已识别的真实 Codex 身份，再清理宿主归属 |
| 供应商 `/api/status`、首页、图标下载 | `User-Agent: magpie` | 省略该头；图标失败仍使用原有本地回退 |
| GLM 搜索 MCP 初始化、调用及会话结束 | `clientInfo.name: magpie-search`，HTTP UA 为 `magpie-search/1` | 中性的搜索客户端名称，所有请求方法清理宿主头 |
| Tavily 搜索额度 `/usage` | `User-Agent: magpie-search/1` | 使用辅助出口的头部清理 |
| 火山语音识别 WebSocket 首帧 | `user.uid: magpie` | 中性的客户端字段 |
| 插件原生 Bun WebSocket | 没有经过 fetch、Node HTTP 或 HTTP/2 的清理 | 握手头使用同一清理规则 |
| 面板测试、协议检测和辅助查询生成的会话标识 | `magpie-*`、`magpie-test-*` 可进入自定义头或请求体 | 新生成的辅助标识使用 `session-*`、`probe-*`，头和体保持一致 |
| ChatGPT API 新授权注册 | URL 的 `agent_name_hint=magpie` | 新注册显示为 `API client`；不修改已签发的客户端 ID |
| 通用远程 MCP、授权发现和动态注册，以及 `/mcp/<server>` 凭据转发 | 默认客户端名称、项目网站及自定义/转发头可暴露宿主 | 中性客户端资料，普通远程 HTTP 和凭据转发出口清理头部，内部网关协议保留 |
| 路由组草拟、无模型压缩和合成响应 | 程序生成的指令、前言或响应 ID 带有宿主名称 | 去掉新生成内容中的产品署名，保留原任务和协议含义 |

对话、原生压缩、图片、视频、嵌入、供应商测试、协议检测、余额/额度、
倍率读取及普通供应商模型列表已有的签名前清理继续使用。
插件 fetch、Node HTTP/HTTPS、HTTP/2 的既有清理继续使用。
测试使用本地假供应商捕获请求，不使用真实账号发起收费模型请求。

## 出口覆盖清单

| 操作 | 查验的出口或共享路径 | 结论及限制 |
| --- | --- | --- |
| 普通对话、流式回复、模型压缩、路由组内部模型调用 | `provider/account.go` 的签名前清理、`gateway/gateway.go` 的签名调用 | 头部经过已有清理；正文、原生压缩密文保持原义 |
| 普通 `/models`、Gemini/Azure 列表、公开图像模型列表 | `provider/models.go`、`remote_magpie.go`、`azure.go`、`catalog/live.go`、`gemini_list.go`、`public.go` | 普通供应商管理头已清理；远程 Magpie 内部协议另行保留 |
| Codex 后端直通、后台模型列表、退出后的转发器 | `gateway/codex_backend.go:copyHeaders` 的三个调用点 | 本次修复；测试在同一转发器上覆盖 models、usage、responses、compact、telemetry 路径，不代表检查了任意遥测正文 |
| 模型测试与协议探测 | `provider/test.go`、`extrabody.go` | 签名清理仍在；本次去掉新生成测试 ID 的署名，保留头与体的一致性 |
| 余额、额度、倍率及限流查询 | `provider/balance.go`、`balance_probe.go`、`key_rate_read.go`、订阅各自的查询代码 | 普通供应商出口已有清理；远程 Magpie 的专用查询属于内部协议 |
| 搜索及搜索额度 | `gateway/search_api.go`、`search_glm.go`、`search_kimi.go`、`search_codex.go`、`search_quota.go` | 本次补齐 GLM MCP 和 Tavily 额度遗漏；供应商自己的客户端字段保持原约定 |
| 图像、视频、嵌入、文件上传、实时语音 | `gateway/draw.go`、`video.go`、`embeddings.go`、`deepseek_files.go`、`realtime.go`、`speech_*.go` | 签名出口沿用清理；火山 ASR WebSocket 首帧的自动署名本次去掉 |
| 插件登录、续期、列表、额度和对话 | `internal/plugin/host.js` 的 fetch、Node HTTP/HTTPS、HTTP/2 和原生 Bun WebSocket | 本次补齐原生 WebSocket 握手；第三方代码的正文、原始 socket 和子进程另有边界 |
| MCP 检查、工具调用、事件流、会话结束、OAuth 注册和续期 | `library/mcp_check.go`、`mcp_modern.go`、`mcpauth/mcpauth.go`、`gateway/mcp.go` | 本次修复默认身份和转发头；透明转发的客户端正文仍属原请求内容 |
| 供应商站点、状态和图标 | `provider/favicon.go` 的状态页、首页和图标请求 | 本次去掉固定 UA；无 UA 被站点拒绝时仍回退为本地图标 |
| 服务商运行状态、代理连通性和 Claude Code 下载 | `internal/upstream`、`internal/egress`、`gui/proxycheck.go`、`internal/claudecode` | 检查到的这些请求没有附加 HAPI/Magpie 身份；HTTP 库的默认特征仍在 |
| 统计、OTel、Agent 自己的遥测 | `internal/stats`、`internal/otlp` 及进程配置 | 独立出口，不属于模型签名清理；当前配置和未核实项见下文 |

模型目录下载（models.dev）、插件市场、软件更新、备份和远程 Magpie 内部协议
仍可能带 Magpie 名称。它们不是普通模型供应商 API，不能据本审计声称整个软件
所有外网流量都已匿名化；若将可配置地址指向服务商，也需要单独审查。

## “服务商永远看不到 HAPI/Magpie”仍不成立

- **任务内容可见。** 用户消息、系统提示、工具名称/定义、工具返回、
  工作目录和历史记录可能直接包含这些名字。替换全部字符串会改变任务、
  工具调用及引用，不能当作普通请求头修复。
- **既有身份和会话有连续性要求。** 密钥、已注册 OAuth 客户端、
  客户端提供的会话 ID 和加密压缩内容不会被重写。无原生会话 ID 时，
  网关派生的 `magpie-<hash>` 还用于本地账本、亲和路由和会话关联，
  并可能进入会话模板或插件/Kilo 的会话字段；本补丁保留这项旧约定。
  若要迁移它，必须同时处理旧会话连续性，不能只改前缀。
- **独立网络进程不受这些 HTTP 钩子控制。** Agent 自己的遥测、
  插件原始 socket 或外部子进程可能直接访问服务商。
  Magpie 自身统计、用户配置的 OTel 导出也各有独立开关；OTel 启用后
  仍会导出 `magpie.agent` 等属性到用户指定的目的地。
- **传输特征仍在。** Go/Bun 的 TLS、HTTP 实现及请求时序不会变成
  原生 Agent 的网络栈。去掉产品名不等于消除全部可识别特征。

本次读取的用户配置中，Magpie `noStats=true`，OTel 未启用且没有导出地址。
Windows 和 WSL 的 Codex 配置均未显式设置 `analytics.enabled=false`；
运行进程是否通过其他来源关闭遥测尚未验证。没有修改这些设置。
MidCode-GPT、5x、Andrew-hh 当前均未配置会话占位符或 ExtraBody。

## 证据位置

工作区审计目录：`/root/magpie-work/audits/2026-12-08/vendor-egress`。
`red.log`、`plugin-red.log`、`mcp-red.log`、`body-red.log`、
`mcp-relay-red.log`、`search-aux-red.log` 记录修复前的失败。

在发行源码加补丁的工作树上完成了以下验证：

- 五个受影响包的定向捕获和回归测试通过。插件测试使用发行源码指定的
  Bun 1.4.2，实际连接本地 HTTP、HTTPS、HTTP/2 和 WebSocket 服务。
- `plugin`、`library`、`mcpauth` 全包测试通过。`provider` 全包运行发现
  两个仍要求旧辅助 ID 前缀的断言；更新预期并保留凭据、独立 ID 等检查后，
  两个失败用例复测通过，记录在 `release-provider-followup.log`。
- 网关全包运行在 20 分钟总时限处中断，没有报告断言失败；当时正在执行
  `TestTurnDoneSaidAtTheTurnsEnd`。从它开始补跑的剩余 446 个测试通过
  （153.980 秒，`release-gateway-remaining.log`）。全包起跑后追加的 MCP
  转发和搜索辅助出口修复另有定向验证；旧 Exa 来源头预期修正后的最后一次
  复测也通过。首次全包运行本身仍应记录为超时，不能写成单次全绿。
- 五个受影响包的 Linux 和 Windows/amd64 `go vet -tags nogui` 均通过；
  修改文件的 `gofmt` 和 diff 空白检查通过。

随后在上游 `v0.1.5933` 合入补丁的实际发行源码
`65cc7ed9eb611aed4d57dff8b5338f1f6bba6d31` 上，GitHub Actions
`48062281123` 的发行回归、路由界面检查、Windows amd64/arm64 构建及
实际启动检查均通过，Intel Mac 构建也通过。ARM Mac 任务排队 15 分钟后
被 GitHub 以运行机器容量不足取消，完整签名发布及更新清单更新未执行。
`macos-latest` 和 `macos-15` 均遇到同一容量限制，临时切换镜像的调整
已撤回。需要 GitHub ARM Mac 容量恢复后完成构建及签名发布，才能升级。

没有执行全仓库测试或真实服务商账号验证。
本报告证明上述源码路径和本地测试结果，不证明任意第三方插件、任意配置及
未来上游版本都无泄露。安装版需升级到包含本补丁的版本才会生效。
