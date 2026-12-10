# Media Agent 业务上下文总览

## 限界上下文

- [认证上下文](media_auth/CONTEXT.md) — 用户身份、企业、部门、成员关系、API Token 与 OAuth 凭据
- [控制上下文](media_control/CONTEXT.md) — 部门所属 Workspace、个人模型连接、运行环境、Agent 配置、定时计划与 Teamwork 拓扑
- [Agent 网关上下文](media_agent_gateway/CONTEXT.md) — Agent Session 注册、访问控制、执行任务接入、SSE 协议适配、MCP 服务注册目录与统一 MCP 入口
- [Agent 执行上下文](media_agents/CONTEXT.md) — Runtime Session、Turn 队列、模型/工具执行、交互记录与可恢复事件
- [Plugin 上下文](media_plugin/CONTEXT.md) — 具体 Plugin 能力、Workspace 启用关系与外部 OAuth MCP 连接
- [对象存储上下文](media_storage/CONTEXT.md) — 由 S3 兼容服务提供对象读写、临时地址与物理生命周期
- [通知上下文](media_notification/CONTEXT.md) — 用户通知、投递偏好和渠道投递
- [共享资源访问语言](resource_access/CONTEXT.md) — Scope、Visibility、Grant 与有效权限的跨服务统一语义
- [工作流上下文](media_workflow/CONTEXT.md) — 媒体工作流定义、校验与执行
- [素材上下文](media_materials/CONTEXT.md) — Material、Generated Asset、Product 与 Virtual IP
- [生成上下文](media_gen/CONTEXT.md) — 媒体生成执行、转写与发布
- [客户端 Worker 上下文](media_worker/CONTEXT.md) — 执行任务、生成引用与待交付结果
- [抓取上下文](media_crawler/CONTEXT.md) — 抓取任务、断点与平台数据
Runtime Controller 是 Agent 资源创建的环境实现：Gateway 使用 Kubernetes 客户端提交自定义资源 manifest，由自定义控制器创建 StatefulSet 等资源；Docker 环境由 Gateway 调用有 Docker 权限的创建服务。Browser、Sandbox、Channel Gateway 和 AFS 是外部上下文。平台仅保存其引用或状态投影，不复制其内部模型。

## 上下文关系

- `media_auth/application` 持有平台接入应用信任与短期代表凭证；User 与外部身份继续归 auth、identity，由本地 Workflow 原子建立托管关系。应用注册不创建 Organization、Team、Workspace 或 Agent。

- `media_auth` 是 Organization、Team 及成员关系的权威来源；Organization 表达企业及其可用功能上限，Team 表达企业内部门。
- `media_control` 为 Team 创建和管理 Workspace；每个 Workspace 只属于一个 Team，并由该 Team 的 Organization 确定企业归属。
- `media_auth` 是 API Token 管理与验证的业务入口，保存 Token 元数据和 Talos Key 引用；Talos 持有 Secret 生命周期，Edge/Gateway 将有效 API Token 换成短时 Internal Identity JWT。
- Agent 是 User 的委托 Actor：创建 Agent 时 `media_agent_gateway` 请求 `media_auth` 签发绑定该 Agent 的 API Token；运行时 Agent 只经 `media_agent_gateway` 代理访问内部服务，JWT 使用 `sub=User`、`act.sub=Agent` 表达委托。
- Personal Worker 是 User 的委托 Actor，只能经统一网关进入系统：Edge 将 opaque API Token 换成 `sub=User`、`act.sub=Worker` 的短时 Internal Identity JWT，`media_workflow` 再执行 Organization、Job 所有权与 Capability 授权；Conductor 不接受客户端连接或 API Token。
- `media_auth/worker_identity` 持有 Personal Worker 的稳定身份、不可变 owner/Organization 和停用事实；`media_workflow` 持有 Dispatch/lease/执行事实，客户端进程实例不成为授权主体。Agent 的配置和业务生命周期仍归 `media_control`，不迁入 Worker 身份领域。
- Managed Worker 属于 `media_workflow` 内部运行时，不使用 API Token 或 Talos；它只领取 Capability Version 指定的 Managed Execution Domain，并以内部运行身份写入 Dispatch 审计。
- 资源服务使用共享访问语言实现本地 ACL；共享词典不拥有资源或授权数据。
- `media_control` 持有 Workspace、Agent 期望配置与 Placement；Gateway 据此提交 Agent 资源 manifest 或请求 Docker 创建服务，并直接与 Agent 通信。Kubernetes StatefulSet 维护副本，kubelet 执行探针；自定义 Runtime Controller 不承担 Agent 探活、执行状态或调度。Docker 本期不考虑扩缩容。
- `media_control` 是 Workspace 与 Agent 配置的权威来源；`media_agent_gateway` 消费其运行上下文，但不修改控制配置。
- `media_agent_gateway` 创建 Agent Session Registration 并向 `media_agents` 注册同 ID 的 Runtime Session；两侧只共享稳定 ID，不共享数据库表。
- `media_agents` 是 Turn、Message、Universal Event、Chat Status 和 Session sequence 的权威写入上下文；`media_agent_gateway` 通过 Agent 命令/查询接口和 Session Event Bus 适配 Web API 与 SSE。
- 同一 Runtime Session 的 Turn 由 `media_agents` 持久化排队并串行执行；Gateway 不以进程内锁、SSE 连接或节点亲和性决定执行顺序。
- `media_agent_gateway` 是 MCP Definition 的权威来源，持有注册目录；`media_plugin` 通过 Gateway 接口查询定义，不共享目录表。
- `media_plugin` 发布 Plugin Binding 变更；Gateway 据此重建快照；Agent 运行期统一连接 Gateway，由 Gateway 代理平台内业务 MCP。
- `media_workflow` 编排 `media_crawler`、`media_gen` 和 `media_materials`，各服务保留自身任务事实。
- `media_worker` 通过公开 Worker Gateway 使用 `media_workflow` 的调度与资格事实，拥有本地执行和交付事实；豆包和 GPT 分别通过独立 Domain/Workflow 隔离生成器；任务执行与交付是公共运行契约，不划为 execution Domain。
- `media_workflow` 是客户端 Capability Worker 与内部 Conductor 之间的防腐层：客户端只见 Worker Gateway API 和不透明 Dispatch，Conductor Task Definition、Task Domain 与 Task ID 均留在内部。
- 所有需要二进制对象的业务服务通过 S3 Storage Port 依赖逻辑 `media_storage`；本地部署由 SeaweedFS 提供，生产可切换 MinIO、Aliyun OSS、AWS S3 等兼容实现。业务归属、分享、读取授权和删除决策仍归业务服务。
- 各业务服务发布通知请求，`media_notification` 负责投递，不反向拥有业务事件。

## 全局不变量

- Organization 是企业客户与功能授权边界；Team 是 Organization 内的部门，不能脱离 Organization 存在。
- 资源归属边界由权威上下文声明：Workspace 私有的运行数据持 `workspace_id`；Organization 内共享的 Material、Virtual IP、Product 与 Generated Asset 持 `organization_id`。Workspace 只属于一个 Team/Organization，跨边界引用必须同时校验 Organization 与业务 Scope。
- 每项业务事实只有一个权威写入上下文；跨上下文只引用 ID，不共享表或建立跨库外键。
- 直接调用服务身份与被代表用户身份是两个独立维度。
- Internal Identity JWT 的 `sub` 表示被代表主体；委托调用使用 RFC 8693 `act.sub` 表示当前 Agent/Worker Actor。API Token Credential、Actor、Worker Instance 与 Kratos Identity 是独立审计维度，不得混为授权主体。
- 资源所属上下文执行最终资源授权。

应用协议跨域协作：Auth/application持有应用信任、Team Grant和MCP Target；Control/workspace持有不可变Application Agent Binding；Gateway复用Session/Turn并签发出站Application Caller。见 [应用访问工作流](media_agent_gateway/workflow/0012-application_access/application_access.md) 与 [Agent绑定工作流](media_control/workflow/0005-application_agent_binding/application_agent_binding.md)。

## 核心机制迁移目标（待 review）

本节是目标边界补充，不表示代码已具备全部能力。[评审入口、源码依据及能力矩阵](CORE-MECHANISMS.md) 覆盖 AFS、Agent Call、Teamwork、Memory Store 和 Builder Mode；[ADR 0019](adr/0019-core-agent-collaboration-boundaries.md) 为 proposed。

| 事实 | 权威上下文 / Domain | 其他上下文 |
|:---|:---|:---|
| 共享目录授权、Workspace 挂载期望 | Control / [afs_binding](media_control/domain/0007-afs_binding/afs_binding.md) | Gateway 提供实例绑定；外部 AFS 负责物理文件与卷 |
| 调用关系、确定结果版本、结果交付 | Gateway / [agent_call](media_agent_gateway/domain/0008-agent_call/agent_call.md) | Agent 继续独占 Turn、Message、Event 与接收凭证 |
| 跨 Workspace 项目、协调员、名单 | Control / [teamwork](media_control/domain/0006-teamwork/teamwork.md) | Gateway 拥有 Run/SessionLink；现有 Topology 不变 |
| 原生文本记忆、修订、挂接和整理检查点 | Control / [memory_store](media_control/domain/0011-memory_store/memory_store.md) | Runtime Memory Adapter 提供文件视图；Catalog 仅引用 |
| 固定业务变更、用户决定、应用凭证 | Control / [change_proposal](media_control/domain/0012-change_proposal/change_proposal.md) | Gateway 提供工具/可靠通知；不复用 AgentRequest |
| Workspace 命名快捷命令与模板覆盖 | Control / [command](media_control/domain/0013-command/command.md) | Agent 配置选择固定版本，Gateway 适配读取 |

应用编排见全局 Workflow [调用](workflow/0011-agent-call-execution/agent_call_execution.md)、[协作](workflow/0012-teamwork-project-lifecycle/teamwork_project_lifecycle.md)、[审批](workflow/0013-approved-change-application/approved_change_application.md)、[反思](workflow/0014-memory-reflection/memory_reflection.md)、[挂载](workflow/0015-shared-mount-reconciliation/shared_mount_reconciliation.md)。Workflow 不拥有领域表，也不改变媒体工作流与 Conductor 的职责。

Workspace Invocation Grant 与 Workspace Retirement 归 Control 的 Workspace；Invocation Initiator 与 Execution Principal 归 Gateway 的调用/会话语言，跨服务协作见 [退出与授权工作流](workflow/0016-workspace-access-lifecycle/workspace_access_lifecycle.md)。

### Project 共享、别名释放与前台消费（2026-12-10）

Control/teamwork 拥有 Project 与需接收 owner 确认的 roster；Control/afs_binding 拥有 DirectoryGrant、WorkspaceMount 与单调 AliasSlot。Runtime Controller 的 managed FUSE 是原生提供方协议适配，不新增业务 Domain。Gateway/agent_call 拥有 ForegroundClaim/Delivery；media_agents/runtime_session 的持久工具事件提供消费证据。跨边界通过窄查询端口与生成协议协调，见 [Workflow 0017](workflow/0017-project-share-and-result-consumption/project_share_and_result_consumption.md)。Project roster 不授予 invoke 或接收 Workspace 管理权。
