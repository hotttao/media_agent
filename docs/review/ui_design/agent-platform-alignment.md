# ui_platform 与 agent-platform 源码对照

2026-11-10。范围：先对齐平台自身的 UI 实现，再提取应用 UI SDK。此记录是源码审查，不代表已经运行浏览器验收。

## 初始结论（实现前）

media_agent 的 `ui_platform` 已有 Shell/Slot、会话列表、聊天、Agent Request、SSE 回放、中断与暂停恢复；尚未形成 agent-platform 中“平台自身和嵌入应用共用同一个 session store、Transcript、Composer”的实现结构。当前 ChatPage 同时承担宿主组合、会话编排和事件投影。直接另写独立 UI SDK 会产生第二套状态机，应先完成平台内部收敛。

对齐目标是状态生命周期、共享组件和可注入端口，不是逐文件照搬。保留本仓库 L0/L1/L2/L3 架构、后端事实所有者及既有 Session Context Version / execution_epoch 规则。

## 初始证据与差距

| 能力 | agent-platform 实现 | 当前 ui_platform 实现 | 状态与处理 |
|---|---|---|---|
| Workspace 宿主与 Slot | `web/src/pages/WorkspacePage.tsx`、workspace 组件 | `src/pages/chat/index.tsx`、`foundation/providers/slot-provider.tsx`、WorkspaceLayout | partial：已有宿主抽象；本轮不重建 Shell，先减薄页面 |
| 平台与应用共享会话状态机 | `web/src/stores/agent-session-store.ts` 直接导出 UI SDK 的 createAgentSessionStore | ChatPage 内 useState/useRef、selectSession、send、applyEvent | missing：先在 L2 chat 内提取并由平台页面实际使用，验证后才提取 SDK |
| API / SSE / effects / drafts 注入 | `internal/ui-sdk/src/session/agent-session-store.ts` 的 AgentSessionDeps | chat-client 直接 fetch；页面编排、路由和状态互相引用 | partial：client 已分离；补消费侧端口，宿主提供导航、草稿和刷新回调 |
| 快速切会话 | shared store 管理切换生命周期 | requestVersion、activeSessionId、historyReadySessionId | partial：已有过时结果保护；统一多次加载、取消、错误路径及 A→B→A 场景验证 |
| 历史与实时增量投影 | shared store / to-chat-message / Transcript | 页面 itemMessageIds、itemTexts、seedCompletedItems、applyEvent | partial：提取消息投影规则；保护已持久化项去重与增量合并 |
| Session Event 恢复 | store 的 SSE 端口与恢复逻辑 | chat-client decodeSessionEventFrame、按 Session cursor、持续订阅及 500ms 重连 | partial：已有恢复，不得重写成只订阅当前 Turn；补连接错误分类及游标生命周期测试 |
| 后端发起的新 Turn | useRemoteTurnSync 按可见性和业务窗口轮询 | 当前订阅是持续 Session Event，不局限当前浏览器发起的 Turn | partial：先验证持续事件能否满足发现需求；不能因为参考有 5 秒轮询就重复加轮询 |
| Transcript / 工具呈现 | Transcript、ToolCallBlock、renderer registry、markdown 注入 | MessageBubble 对 content_json 提取纯文本，tool 只区别样式 | partial：补结构化消息与工具呈现契约，再对齐可复用组件；工具结果不是业务 Job 状态 |
| Composer / 草稿 | 受控 Composer、DraftStore、平台 preset | ChatApp 本地 input；提交前立即清空 | partial：先明确失败保留和按 Session 隔离，再做受控组件；不能丢失被拒绝的输入 |
| Agent Request | AskUserQuestionPanel 与 store request 流程 | 独立 AgentRequestCard、DTO 解码、resolve，已有组件测试 | partial：复用现有能力；保持 permission/confirm/input 与服务端 JSON 契约，不硬套旧 respond 接口 |
| 中断与暂停恢复 | 平台 store 的执行控制 | interrupting、resuming、execution_epoch、稳定 resume operation_id | partial：提取时保留当前更明确的 paused/resume 规则；中断不等于取消显示流 |
| 排队输入 / 文件 / 删除 / commands / skills | 参考 store 和 Composer 提供多类能力 | 应用 Relay 只有当前已定义的固定端点 | missing/协议待核实：先核对平台公开 API、权限及持久化语义，不能在 UI 模拟成功或先显示无后端能力的入口 |
| 身份/Workspace 隔离 | store/context 生命周期与 destroy | Workspace 路由、Auth Provider、组件 effect cleanup | partial：增加退出、切身份、Workspace 切换的生命周期验证；游标与消息不能跨边界复用 |

表中 missing 表示没有相应共享抽象或公开协议；partial 不表示已确认存在运行缺陷，尚需测试定位。

## 当前代码中优先验证的位置

1. `ChatApp.submit` 在等待 send 前清空 input，失败时仅撤销乐观消息并显示错误，需明确并补齐草稿恢复。
2. `selectSession` 使用列表缓存的 chat_status，并与 URL 变化触发的加载 effect 并行，需统一详情/历史加载和过时结果保护。
3. SSE 订阅错误后统一 500ms 重连，需要区分认证失效、权限拒绝与临时网络故障。
4. 页面聚合多种状态及异步流程，先提取到 L2 并保持行为，不另起未接入页面的状态机。

## 改造顺序

P0：确认本对照范围和能力优先级。

P1：在 ui_platform 内收敛会话运行模型。`domains/chat/types.ts` 维护契约，`domains/chat/lib/` 放 session store、事件投影与 API/SSE 适配，`domains/chat/hooks/` 放 React 订阅。页面只装配 Workspace、身份、URL、Slot 和 effects。先保留现有外观与 API，并用状态机测试验证切换、恢复、发送失败、请求回应、中断和 resume。

P2：平台页面实际接入共享状态与消息/输入组件，对齐 Transcript、Composer、工具与请求呈现。按 UI 四层规则测试宿主组合，补浏览器刷新、切换和权限异常场景。

P3：从平台已经使用并通过验收的实现中提取 packages/platform-ui-sdk；平台和应用共用其核心。分别注入平台 API adapter 与 Go Relay adapter，不共享凭证或 URL 全局配置。

P4：应用接入及后续能力扩展。pending/files 等能力先按后端协议与权限建模补齐，再进入 UI，不把参考的旧协议当成本项目已有能力。

## 本次工作区处理

此前刚创建但未完成的新 UI SDK 草稿已移出工作区暂存；未修改平台页面。已提交并推送的应用认证、Go/JS Server SDK 不受影响。UI 改造按本对照重新起步。

## 实现验收（2026-12-05）

上方为初始源码审查。现已按计划完成平台接入，再提取同一实现为 `packages/platform-ui-sdk`。当前证据如下：

| 设计声明 | 实现位置 | 测试证据 | 状态 |
|---|---|---|---|
| 平台与应用共享单一会话核心 | SDK `src/session/session-runtime.ts`；平台 `domains/chat/hooks/use-session-runtime.ts` | SDK 状态测试与平台完整单测；页面已实际接入 | aligned |
| API/SSE/effects/drafts 实例注入 | SessionAPI / SessionDependencies；平台 adapter 与 relay-session-api | SDK adapter 测试和实际 Go Relay 组合测试 | aligned |
| 刷新恢复、快速切换、旧结果隔离 | generation、取消与 Session 查询 | 状态测试 A→B→A；浏览器刷新及快速切换场景 | aligned |
| 历史/增量/工具去重 | session-projection.ts 与 session-events.ts | 投影、UTF-8 分片、游标/取消、断线恢复测试 | aligned |
| 外部 Turn 发现与完成刷新 | 持续 Session Event、syncRemoteTurn | 浏览器外部 Turn 测试；不重复提交 Turn | aligned |
| 受控输入与失败草稿保留 | Composer + DraftAdapter；页面确认后清草稿 | 组件 IME 测试、失败提交/切换草稿浏览器测试 | aligned |
| 请求权限与表单状态 | 共享 AgentRequestCard、平台标签 wrapper | 现有请求卡片测试继续通过；Go Relay payload_json/response_json 组合验证 | aligned |
| paused/epoch/resume 规则 | 可选 SessionAPI.resume，平台 adapter 提供实现 | 固定 operation id/epoch 状态测试与浏览器显式恢复 | aligned |
| 退出/身份边界 | useSessionLifecycle、按身份/Workspace 建立 runtime、Workspace 查询过期保护 | StrictMode/切身份 hook 测试；浏览器退出与重新登录场景 | aligned |
| 桌面/窄 Slot 工具呈现 | 共享 Transcript 与工具 renderer 端口 | 浏览器桌面/390px 视口无横向溢出；截图已人工检查 | aligned |
| SDK 不反向依赖宿主或后端 | SDK AST 边界检查、平台 dependency-cruiser | 两类 dep-check 通过 | aligned |

当前 Go Relay 未定义 resume、排队输入、文件或删除路由；SDK 对这些保持明确的能力边界，平台自身既有 resume 继续可用。未复制参考平台的旧 chat/reconnect HTTP 协议。未声称完整移植 agent-platform 全部功能；本次覆盖已批准对齐计划和当前公开协议。

### 自测范围

- `ui_platform`：完整 Vitest、TypeScript、依赖检查和生产构建。
- `platform-ui-sdk`：核心/adapter/事件/投影 Vitest、TypeScript、声明构建、AST 依赖检查。
- 实际 Go `NewRelay` handler 的组合测试：历史、创建/提交、请求回应、SSE 游标、跨 Session 404 与无应用 cookie 401。平台上游为确定性 HTTP fixture，没有调用模型。
- Go SDK `go test -race ./packages/platform-go-sdk/...` 通过。
- Chrome Playwright 的 7 个浏览器场景通过，使用真实页面和确定性 HTTP fixture。它验证 UI 交互和恢复，不冒充新的真实 Ory/模型验收。
- 桌面截图：[session-desktop.png](artifacts/session-desktop.png)；移动截图：[session-mobile.png](artifacts/session-mobile.png)。

使用与复现命令见 [UI SDK README](../../../packages/platform-ui-sdk/README.md)。

最终自测计数：平台 50 项、SDK 17 项、实际 Go Relay 组合 2 项、Chrome 浏览器场景 7 项全部通过。TypeScript（含 SDK 接线样例）、SDK 声明构建、Vite 生产构建、平台 dependency-cruiser、SDK AST dep-check、i18n key 检查、Go SDK architecture check 和 `-race` 通过。Biome 检查无 error/warning（保留少量非阻断的模板字符串风格建议）。新增 Yarn lock 项遵循现有 CRLF，空白检查使用 `core.whitespace=cr-at-eol`。
