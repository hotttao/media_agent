# @media/platform-ui-sdk

平台自身和嵌入应用共用的浏览器会话核心与 React 组件。由 `ui_platform` 已接入的会话实现提取，服务端继续使用 `platform-go-sdk`。

当前为仓库内包，通过 `file:../packages/platform-ui-sdk` 接入。公共入口为 TypeScript source，适用于 Vite 等 TypeScript bundler；尚未发布到 npm。构建生成 `dist` 供验证，不把源码可编译等同于已经发布。

## 目录

```text
src/
  types.ts                     # 公共会话、消息、事件、Agent Request 投影
  session/session-runtime.ts   # 唯一会话状态机与消费侧端口
  session/session-events.ts    # SSE 解码、游标和取消
  session/session-projection.ts# 历史/增量/持久项合并
  session/use-session-state.ts # React 订阅与所有者生命周期
  components/                  # Transcript、Composer、AgentRequestCard
  relay-session-api.ts          # 同源应用 Go Relay 的端点适配
  index.ts                     # 显式公共导出
```

SDK 仅依赖 React peer，不依赖 `ui_platform`、Router、Slot、业务 domain 或后端内部模型。平台 L2 提供公开 Gateway API adapter，页面 L3 注入 Workspace、身份和 URL 导航。依赖检查通过 TypeScript AST 检查生产代码的 import/export 和动态加载边界。

## 应用接入

```tsx
import {
  createSessionRuntime, createRelaySessionAPI,
  useSessionState, useSessionLifecycle,
} from '@media/platform-ui-sdk';

const runtime = useMemo(() => createSessionRuntime({
  api: createRelaySessionAPI({basePath: '/api/agent', workspaceKey: 'me'}),
  effects: {onTurnComplete() { refreshBusinessJobs(); }},
}), [authenticatedUserID]);
useSessionLifecycle(runtime); // 只有宿主所有者调用，支持 React StrictMode
const state = useSessionState(runtime); // 多个子视图可安全订阅
useEffect(() => { void runtime.load(selectedSessionID); }, [runtime]);
```

`authenticatedUserID` 或 Workspace 改变时必须创建新实例，销毁旧实例；不能跨身份复用。工作区 key 只表示应用自己的资源选择，最终身份、Workspace 与 Session 归属由 Go Relay 和平台验证。所有路由必须是同源路径，adapter 只发送应用 cookie，拒绝重定向；不需要浏览器持有 ClientSecret 或应用用户 token。

Go 端接入见 `packages/platform-go-sdk/README.md` 的 `NewRelay`；固定路由为 `basePath/workspaces/:key/sessions` 及其 messages/requests/turns/interrupt/events/resolve 子路由。浏览器自动附带写请求 Origin，Go handler 将其与配置值比较。

## 状态与操作

- `getState()` / `subscribe(listener)`：稳定快照和无参数变更通知，适配 `useSyncExternalStore`。
- `load(preferredID?)`：查询最新列表并恢复已选或首个 Session；不自动创建新 Session。
- `selectSession(id)`：取消旧显示读取，加载最新列表、历史和请求，再建立持续事件订阅。递增代次阻止旧请求写入新状态，包括 A→B→A。
- `addSession(title?)`：显式创建并选择新 Session。
- `send(text)`：返回是否被确认接收，不自动重试；显式重试同一失败输入沿用 idempotency key。失败不伪造持久消息。
- `interrupt()`：提交明确中断；连接断开或页面卸载不会中断 Agent。
- `resume()` / `canResume`：仅 API adapter 提供 resume 时可用，使用当前 epoch 和稳定 operation id；Go Relay 尚无该端点，因此 canResume=false，不伪造恢复能力。
- `resolveRequest(request, response)`：回应当前服务端请求。失败保留查询投影，表单保留输入。
- `syncRemoteTurn()`：显式重新查询最新投影。外部 Turn 通常由持续 Session Event 自动发现；不默认添加全局轮询。
- `destroy()`：取消读请求、显示流和重连计时器，清空消息、游标和内部草稿，停止通知。

`connection` 为 stopped/connecting/connected/reconnecting/denied；网络失败从 durable cursor 有界退避重连，401/403 停止。只有合法持久事件 id 推进游标，连接控制事件忽略；历史项按 item_id 去重。Turn 终态重新读取服务端，历史回放中的旧失败不直接覆盖较新的运行状态。

`effects` 支持 onSessionSelected/onSessionCreated/onTurnComplete，仅供宿主刷新列表/业务投影。完成回调不保证业务事务完成，不能根据聊天文本更新 Job 状态。

## 输入和渲染

`Composer` 完全受控：宿主提供 value/onChange/onSubmit/onInterrupt 和标签。支持 Shift+Enter、IME，不在提交前清空草稿。运行层提供按 Session 隔离的内存草稿，也可注入 `drafts: {get(sessionID), set(sessionID,value)}` 对接宿主草稿端口。外部草稿生命周期由宿主负责，不应持久化秘密。

```ts
const id = runtime.getState().sessionId;
const accepted = await runtime.send(text);
if (accepted && runtime.getDraft(id) === text) runtime.setDraft('', id);
```

上述检查防止晚到的确认清空新会话或用户刚修改的文本。不要在 send 失败后丢弃草稿。

`Transcript` 展示消息和结构化工具名称/结果；React 默认按文本转义，不执行模型 HTML，不显示完整调用参数。可通过 markdown / renderTool 注入宿主渲染器，注入方负责 HTML 清洗与安全 URL。长文本按容器换行。`AgentRequestCard` 支持 permission/confirm/input 的现有契约，不推测未知选项含义；标签均由宿主注入，平台使用现有 i18n。

见 `examples/application-chat.tsx` 的基本接线。生产宿主需补自身认证、会话选择、请求卡片标签和业务刷新策略。当前不暴露后端尚无的排队消息、文件、删除、语音能力。

## 检查

安装包开发依赖后：

```sh
npm run typecheck
npm run build
npm test
npm run dep-check
```

Go Relay 组合验证（仓库根目录构建 fixture，再在 SDK 目录执行）：

```sh
go build -o /tmp/platform-ui-go-relay-fixture ./packages/platform-go-sdk/e2e/ui-relay-fixture
GO_RELAY_FIXTURE=/tmp/platform-ui-go-relay-fixture npm run test:integration
```

fixture 使用实际 Go SDK 与 NewRelay handler，确定性模拟平台 HTTP 响应；它验证协议和鉴权边界，不代表真实模型推理验收。平台浏览器测试通过 `ui_platform/playwright.session.config.ts` 执行，使用独立 HTTP fixture，覆盖刷新、切换、失败草稿、外部 Turn、暂停恢复、认证和退出。
