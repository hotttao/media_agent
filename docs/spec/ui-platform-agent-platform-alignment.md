# UI Platform 会话对齐实现规格

按已批准的对照计划实现：现有平台先接入单一会话运行模型，再提取为共用 UI SDK。遵循 ADR 0008、UI 四层依赖及现有 Gateway Session Event 协议。

核心契约：getState/subscribe、load/selectSession/createSession、send、interrupt、resume（可选 adapter 能力）、resolveRequest、syncRemoteTurn、destroy。API/SSE、effects 和草稿通过实例注入。React 使用 useSyncExternalStore；不增加进程级全局 endpoint 或 store。

加载并行查询最新会话列表、历史和请求；只提交当前代次结果。同一会话重复选择保留已加载状态；加载失败允许重试。历史与实时项按 item_id 合并，持久项不重复回放。只使用合法 SSE id 推进恢复游标；错误后的重连有界退避，401/403 停止重连。destroy 取消请求/流/计时器，清空查询和草稿引用。外部 Turn 使用同一持续 Session Event，终态重新读取后端投影。

发送不自动重试；显式重试同一失败输入沿用 idempotency key。草稿保留到命令确认；快速切换不能清空新会话草稿。中断成功等待事件/查询确认；暂停时禁止 send。resume 以当前 execution_epoch 和稳定 operation_id 提交，不重放失败输入。resolve 失败保留原请求和表单输入。

Transcript / Composer / Request 组件与 store 独立。工具块展示标题、状态与文本结果，未知格式保留可读文本；不输出模型 HTML 或完整私有参数。支持注入 Markdown/工具 renderer 和语言标签，窄 Slot 可换行；输入支持 IME 与 Shift+Enter，不因组合输入提交。原 Shell/Slot 入口与 Workspace 配置兼容性提示保持。

最终 SDK 通过平台 adapter 和同源 Go Relay adapter 使用同一个核心和组件。Relay adapter 只使用应用 cookie，不引入服务端凭证，拒绝跨源 endpoint/重定向。公开路径与 Go SDK README 一致，请求卡片从 payload_json/response_json 解码；resume 能力缺失显式可见。

验证：纯状态机覆盖切换/过时结果/写入/恢复；组件覆盖受控草稿、权限交互与工具安全显示；浏览器覆盖平台页面刷新、会话切换、外部 Turn、401/403、退出与暂停恢复。发布前执行类型、测试、依赖边界、构建，并记录真实执行范围。
