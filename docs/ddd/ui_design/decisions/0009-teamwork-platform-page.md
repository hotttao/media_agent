# ADR 0009：跨 Workspace Teamwork 使用平台页面

状态：接受。

Project 横跨多个 Workspace；其资源与名单权限归 Control，Run/Call 归 Gateway。把 Project 管理绑定到某个 Workspace Slot 会混淆当前 Workspace 与协调员及接收方身份。

采用平台级受保护 `/teamwork` 页面。URL 仅选择 Project/Run，页面按 principal 和 Run 生命周期销毁会话 store。L3 组合 L2 Teamwork 与 Chat adapter；SDK 会话核心继续共享。普通 Workspace Chat 保持其发送协议，项目 Chat 经 Task 准入。

项目管理 Go SDK 使用个人 `api.access` 平台凭证，通过既有 Ory 用户凭证入口校验；应用 UserClient 的 workspace/session scope 不扩权。公开 SDK 契约与生成 client 的适配分层沿用仓库规范。
