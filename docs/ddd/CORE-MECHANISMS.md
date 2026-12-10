# agent-platform 核心机制迁移：领域设计评审稿

状态：五个核心机制的设计入口（2026-12-06）；2026-12-09 已按后续授权实现 AFS 与 call_agent，见其 Domain/Workflow、[AFS 计划](../plan/agent-afs.md)与[调用计划](../plan/agent-call.md)。2026-12-10 进一步补齐 Project Grant、别名释放与前台持久消费（见 [补全计划](../plan/afs-call-completion.md)）；跨 Workspace Teamwork 已按[完整计划](../plan/teamwork-projects.md)落地，包含项目资源 Saga、可信 Run/Call、平台 UI 与 Go SDK；原生 Memory 与 Builder 仍为待实施设计。本文覆盖矩阵中的 `covered` 表示设计归属，不代表所有能力已开发。

## 结论与边界

五个机制沿现有事实所有权迁移，当前不新增业务服务，也不照搬参考平台的 TypeScript control-plane 模块。业务后端继续使用既有 Go 服务架构，Agent 执行仍属于现有运行时。

| 原机制 | 限界上下文 | Domain / 聚合 | 应用 Workflow | 关键取舍 |
|:---|:---|:---|:---|:---|
| AFS | Control；外部文件系统 | afs_binding：Binding、DirectoryGrant、WorkspaceMount | W5 共享挂载对账 | Control 管许可与意图，提供方管物理字节；持久配置不是实际挂载 |
| call_agent | Gateway；Agent 执行 | agent_call：AgentCall、ResultDelivery；复用 AgentTask | W1 调用执行与交付 | 不复制 Turn 队列；结果绑定确定调用，不取子 Session 最新消息 |
| Teamwork | Control 配置；Gateway 运行关联 | teamwork：Project/Roster；teamwork_runtime：Run/SessionLink | W2 项目生命周期，复用 W1/W5 | 跨 Workspace 项目与同 Workspace Topology 并存，独立 ID/版本 |
| Memory Store | Control；外部运行适配器 | memory_store：Store、Entry/Revision、Attachment、ReflectionRun | W4 记忆反思、W5 挂载对账 | 原生小型文本内容由 Control 管；连接配置兼容保留，FUSE 不是事实源 |
| Builder Mode | Control；Gateway 接入 | change_proposal：Proposal/Decision/Attempt；目标资源仍各自拥有 | W3 审批与应用 | 不复用运行时 AgentRequest；批准与执行成功分开 |

Domain 是同一业务变化原因下的规则集合，聚合是事务一致性边界；Workflow 只协调，不拥有第六套业务事实。上述所有 Domain 都不能越过所属服务直接读另一服务数据库。

```mermaid
flowchart LR
    Auth[Auth / Ory 身份链路] --> C[Control：配置、资源、权限事实]
    Auth --> G[Gateway：会话接入和委派]
    C -->|当前授权 / 版本 / Outbox| G
    G -->|AgentTask：幂等提交及查询| A[Agent：Turn FIFO / Message / Event]
    A -->|经 Gateway MCP 或受限运行适配| G
    G -->|确定执行结局| C
    C -->|挂载期望| R[运行适配器 / Sidecar]
    R -->|观测| C
    R --> F[外部 AFS / 共享卷]
    R -->|原生记忆受权 API| C
```

Ory 及既有 Auth 链路继续负责身份、组织/部门和委托凭据，不保存 Call、Proposal、MemoryEntry 或 Mount 状态。资源权限由 Control/Gateway 各自最终校验。公开可读不推导 invoke/manage；跨用户调用需 Control WorkspaceInvocationGrant 明确区分原始发起人和受限执行主体，不把调用方替换成目标 owner。项目成员许可、目标接收挂载许可、目录访问许可是不同事实。

## 源码依据与当前差距

研究输入为 [core 目录](/home/tao/code/github/agent-learn/agent-platform/core)，五篇分别是 [AFS](/home/tao/code/github/agent-learn/agent-platform/core/0001_afs.html)、[call_agent](/home/tao/code/github/agent-learn/agent-platform/core/0002_call_agent.html)、[Teamwork](/home/tao/code/github/agent-learn/agent-platform/core/0003_teamwork.html)、[Memory](/home/tao/code/github/agent-learn/agent-platform/core/0011_memory_store.html)、[Builder](/home/tao/code/github/agent-learn/agent-platform/core/0021_builder_mode.html)。

文档关联的参考平台版本为 `3d1aee8213698ba5cbae47de581f00ca0f42d761`；本地源码 HEAD 为 `21a74767b29e61eec7f430d1ac76b4b4ffdad9e8`。对已检查的 agent 工具、调用交付、AFS shares、teamwork 路由、memory DB/FUSE 与 builder-mode 路径比较两版本无差异；此结论不扩展到整个仓库。外部 Rust AFS 只依据给定 core 文档及 Control wrapper 判断，其提供方契约仍需独立验收。

| 机制 | 源码证据 | media_agent 当前实现 | 目标新增/改动 |
|:---|:---|:---|:---|
| AFS | [afs-shares.ts](/home/tao/code/github/agent-platform/control-plane/src/services/afs-shares.ts)、[管理路由](/home/tao/code/github/agent-platform/control-plane/src/routes/workspaces/afs-shares.ts)、[工具](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/afs.ts) | [Binding 服务](/home/tao/code/github/media_agent/media_control/biz/service/afs_binding/service.go) 主要是 CRUD，observed_state 可来自调用参数，不证明完成运行挂载 | 授权/挂载实例观测分离，提供方适配与可恢复对账 |
| call_agent | [agent.ts](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/agent.ts)、[交付](/home/tao/code/github/agent-platform/control-plane/src/services/chat/agent-call-delivery.ts)、[记录](/home/tao/code/github/agent-platform/control-plane/src/services/db/agent-calls.ts) | 已有 AgentTask 和 Agent FIFO，尚无本稿 AgentCall/ResultDelivery | 所有调用先持久受理，确定结果关联与持久接收回执 |
| Teamwork | [路由](/home/tao/code/github/agent-platform/control-plane/src/routes/teamwork.ts)、[服务](/home/tao/code/github/agent-platform/control-plane/src/services/teamwork.ts) | 已有 Topology 及运行版本投影/Inbox，不等于已有跨 Workspace Project/Run 全流程 | Project/Roster、协调员与成员 Session 关联、资源准备状态 |
| Memory | [DB](/home/tao/code/github/agent-platform/control-plane/src/services/db/memory.ts)、[memory-stores 路由](/home/tao/code/github/agent-platform/control-plane/src/routes/memory-stores.ts)、[workspace 路由](/home/tao/code/github/agent-platform/control-plane/src/routes/workspace/memory.ts)、[FUSE 服务](/home/tao/code/github/agent-platform/control-plane/src/services/memory-fuse.ts) | [memory_store](/home/tao/code/github/media_agent/media_control/biz/domain/memory_store/memory_store.go) 只有配置模型，没有原生条目、历史和 FUSE | platform_text 类型、条目/修订/CAS、Attachment、整理窗口；不自动转换 external 连接 |
| Builder | [define-action](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/builder-mode/define-action.ts)、[请求记录](/home/tao/code/github/agent-platform/control-plane/src/services/db/agent-requests.ts)、[审批路由](/home/tao/code/github/agent-platform/control-plane/src/routes/workspaces/agent-requests.ts) | 已有配置/Prompt/Skill/Schedule；没有本稿 Proposal 和 WorkspaceCommand 领域 | 固定命令审批、共享 Go 用例校验、原子变更凭证、可靠续接 |

必须有意改变的源行为：

- 源调用依赖 SSE 解析、部分来源自动登记和后台扫描；目标所有调用先记录，通过 Task/Turn 的权威状态结算，SSE 仅低延迟提示。源前台等待约 30 秒、后台 session.started 等待约 10 秒不是持久执行的生命周期。
- 源 Builder 在真实业务副作用前 CAS 为 applied，失败可能留假成功；目标必须以业务 mutation + receipt 为成功依据，未知结果查询原操作。
- 源 AFS 授权/卸载包含 best-effort 步骤；目标保留可恢复残留状态。RevokeDir 不可直接解释成永久废止密钥或删除目录。
- 源 Memory Invalidate 不足以证明已加载节点缓冲刷新；目标明确缓存版本契约。REST/FUSE 使用相同条目校验，不能沿用入口规则分歧。
- 源 reflect_review_mode 仅证实为字段，未证实完整审批执行；本稿的 review 模式为可选扩展，不算已存在的源能力。

## 领域与工作流索引

| 标识 | 目标文档 |
|:---|:---|
| D1 | [AFS Binding](media_control/domain/0007-afs_binding/afs_binding.md) |
| D2 | [Agent Call](media_agent_gateway/domain/0008-agent_call/agent_call.md) |
| D3 | [Teamwork Project](media_control/domain/0006-teamwork/teamwork.md)、[Teamwork Run](media_agent_gateway/domain/0004-teamwork_runtime/teamwork_runtime.md) |
| D4 | [Memory Store](media_control/domain/0011-memory_store/memory_store.md) |
| D5 | [Change Proposal](media_control/domain/0012-change_proposal/change_proposal.md) |
| D6 | [Workspace Command](media_control/domain/0013-command/command.md) |
| W1 | [Agent 调用执行与交付](workflow/0011-agent-call-execution/agent_call_execution.md) |
| W2 | [协作项目生命周期](workflow/0012-teamwork-project-lifecycle/teamwork_project_lifecycle.md) |
| W3 | [审批与应用](workflow/0013-approved-change-application/approved_change_application.md) |
| W4 | [记忆反思](workflow/0014-memory-reflection/memory_reflection.md) |
| W5 | [共享挂载对账](workflow/0015-shared-mount-reconciliation/shared_mount_reconciliation.md) |

## 能力覆盖矩阵

范围为五篇 core 及其直接调用的路由、MCP、后台任务与管理入口，不是整个平台所有功能。状态仅用 covered、external-owner、deprecated-with-reason、missing。**covered 表示已经指定设计归属与一致性规则；“落地情况”单独标注当前差距。** 查询/单聚合本地写无需独立 Workflow，标为“本地用例”。外部所有者不能替代平台自己的授权与故障观测。

### AFS

| 原能力 / 入口 | 目标上下文 / Domain / 聚合或读模型 | Workflow | 状态 | 落地情况 |
|:---|:---|:---|:---|:---|
| share_folder、GET/POST Workspace afs/shares | Control / D1 / Binding | W5 | covered | CRUD 部分已有，物理创建新增 |
| DELETE afs/shares/{id}、unshare_from_all | Control / D1 / Binding/Grant | W5 | covered | 新增撤销与收敛，不默认删文件 |
| grant_access；GET/POST/DELETE members | Control / D1 / DirectoryGrant | W5 | covered | 既有成员字段需迁移，不等于 WorkspaceMount |
| GET grants、PUT/DELETE grants/{teamId} | Control / D1 / 团队 Grant | W5 | covered | 新增，Auth 提供当前成员事实 |
| GET afs/available、POST afs/mounts | Control / D1 / 可挂载投影、WorkspaceMount | W5 | covered | 新增接收许可与目标环境校验 |
| GET afs-mounts bootstrap、启动重挂、reconcileTeamMounts | Control D1 + Gateway 实例；Mount/Observation | W5 | covered | 新增可信实例/世代对账 |
| CreateDir/Mount/RevokeDir 与凭据引用适配 | Control D1 / Binding 提供方状态 | W5 | covered | 新增端口与未知结果恢复 |
| FUSE/RWX 数据读写、缓存、卷生命周期 | 外部 AFS Provider / Runtime Adapter | W5 观测契约 | external-owner | 提供方能力与缓存需独立验收 |

### Agent 调用

| 原能力 / 入口 | 目标上下文 / Domain / 聚合或读模型 | Workflow | 状态 | 落地情况 |
|:---|:---|:---|:---|:---|
| call_agent 前台/后台、新建/复用子 Session、start 参数 | Gateway / D2 / AgentCall；Control invoke 授权 | W1 | covered | Task/Session 基础已有，Call 新增 |
| get_agent_result(session_id) | Gateway / D2 / 确定 CallResult | W1；读取为查询 | covered | 新接口按 call_id；旧查询歧义拒绝，不取 latest reply |
| running/needs_input/ended/failed 与续聊 | Gateway / D2 / CallResult revision | W1 | covered | 需 Agent 权威结果/请求关联 |
| 自动回传、前台消费、轮询、父忙时处理 | Gateway / D2 / ResultDelivery；Agent receipt | W1 | covered | 需持久工具结果/Turn 接收回执，不能以 GET 认消费 |
| 嵌套调用等待、下游返回后的总结 | Gateway / D2 / 调用链、execution 关联 | W1 | covered | 新增；不以整个 Session 历史判断等待 |
| sweep、lease、重试、摘要上限、交付预算、防环 | Gateway / D2 / 恢复及预算投影 | W1 | covered | 新增可配置策略；不照抄源硬编码阈值 |
| Turn 串行、软中断、取消与晚到结果 | Agent Runtime / Turn；Gateway Task/Call 意图 | W1 | covered | FIFO 已有，关联与结算扩展 |

### Teamwork

| 原能力 / 入口 | 目标上下文 / Domain / 聚合或读模型 | Workflow | 状态 | 落地情况 |
|:---|:---|:---|:---|:---|
| GET/POST /teamwork；GET/PATCH/DELETE /{id} | Control / D3 / Project | W2；查询本地用例 | covered | Project 新增，保留 Topology |
| GET roster-candidates；GET/POST/DELETE participants | Control / D3 / Roster、候选读模型 | W2 | covered | 新增，成员加入不等于授予全部资源权 |
| GET/POST sessions；POST chat | Gateway / D3 / Run/SessionLink | W2 + 既有 Session Startup | covered | 跨 Workspace 运行关联新增 |
| 协调员身份、私有成员 fallback、普通公开目标 | Control 准入；Gateway D2/D3 可信 Run/Call | W1/W2 | covered | 不能从提示词或 task_context 推导授权 |
| 项目共享目录、grant-to-team、成员挂载与增删清理 | Control / D1/D3 / Project 与独立资源意图 | W2/W5 | covered | 新增 Saga；失败保留 degraded |
| 参与者状态、结果时间线、共享文件入口 | Gateway D2/D3 读模型；Control D1 资源授权 | W1/W2/W5；文件查询适配 | covered | 新增稳定 ID 投影；实际字节由 AFS 提供方负责 |
| 删除项目、成员退出、保留会话与在途结果 | Control Project；Gateway Call/Run | W2 | covered | 不隐式取消已接受 Turn，不删物理文件 |

### Memory Store

| 原能力 / 入口 | 目标上下文 / Domain / 聚合或读模型 | Workflow | 状态 | 落地情况 |
|:---|:---|:---|:---|:---|
| 库 list/get/create/update/archive/delete | Control / D4 / Store | 本地用例；生命周期协调 | covered | 配置 CRUD 已有，原生生命周期新增 |
| 条目 list/get/put/delete、元数据快照与正文分离 | Control / D4 / Entry/Revision | 本地写 + W5 失效 | covered | 新增；REST/FUSE 同一校验 |
| CAS SHA、create-only、路径冲突、move/rename | Control / D4 / Entry | 本地用例 | covered | 新增，严格并发另支持 revision |
| 历史 list/detail/rollback | Control / D4 / 不可变 Revision | 本地用例 + W5 | covered | 新增；回滚形成新版本 |
| Workspace attach/list/patch/detach、库反查附件 | Control / D4 / Attachment | W5 | covered | 新增，跨 Workspace 不自动共享 |
| Workspace 启动默认库/挂接与自愈 | Control / D4/Workspace | W5；既有 Workspace 生命周期 | covered | 新增稳定默认关联键 |
| sidecar bootstrap/鉴权、读写 API、失效与重建 | Control D4；Gateway 实例投影 | W5 | covered | 新增版本化挂载契约 |
| FUSE 本地文件、frontmatter 解析适配、缓存执行 | 外部 Runtime Memory Adapter | W5 | external-owner | 可参考 Go sidecar；修正加载节点缓存后验收 |
| reflect 自动计划、启停与窗口预留 | Control / D4/Schedule / ReflectionRun | W4 | covered | 新增，与 Schedule 生命周期可靠对账 |
| list_recent_activity、get_activity_digest | Gateway 活动查询 / Agent 权威历史 | W4 | covered | 新增有界、受权、排除调度自身的查询 |
| reflect/end、成功 checkpoint、失败恢复 | Control / D4 / ReflectionRun/Store | W4 | covered | 新增，验证 Task 权威结局而非 success 参数 |
| reflect_review_mode 字段 | Control / D4 + D5 / Review 关联 | W4/W3 | covered | 可选目标扩展，源完整行为未确认，不列为现有实现 |
| read_memory、update_memory 旧工具 | 原平台已停用，采用文件视图及受权 API | 无 | deprecated-with-reason | 保持明确迁移提示，不恢复第二套内容写入口 |

### Builder Mode

动作证据见 [workspace.ts](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/builder-mode/workspace.ts)、[global.ts](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/builder-mode/global.ts)、[read.ts](/home/tao/code/github/agent-platform/control-plane/src/mcp/tools/builder-mode/read.ts)。14 个动作各展开 propose/apply 两个工具，共 28 个写工具；不是 28 个领域。

| 原能力 / 入口 | 目标上下文 / Domain / 聚合或读模型 | Workflow | 状态 | 落地情况 |
|:---|:---|:---|:---|:---|
| schedule create/update/delete（3 对工具） | Control / Schedule + D5 | W3 + 既有调度流程 | covered | 目标用例部分已有，审批新增 |
| command create/update/delete/set_disabled（4 对） | Control / D6 Command + D5 | W3 | covered | Command 新增；模板只读及 override 规则独立 |
| skill enable/disable（2 对） | Control / AgentConfiguration 的 Skill 选择 + D5 | W3 + 既有元数据更新 | covered | 不改全局 Skill 或自动升级旧 Session |
| config update、prompt source set（2 对） | Control / AgentConfiguration + D5 | W3 + 既有元数据更新 | covered | 复用 Go 命令，固定版本引用 |
| prompt create/update/delete（3 对） | Control / Catalog Prompt + D5 | W3 | covered | global 表示工具能力范围，不代表跨企业资源权限 |
| list_prompts、get_prompt | Control / Prompt 受权读模型 | 本地查询 | covered | 复用已有能力，MCP 适配待补 |
| list_schedules、list_commands、get_command | Control / Schedule、D6 读模型 | 本地查询 | covered | Schedule 已有；Command 新增 |
| list_skills、get_skill、list_providers、get_workspace_config | Control / Catalog、AgentConfiguration 读模型 | 本地查询 | covered | 复用已有读取，不能透出秘密 |
| list_sessions、get_session_export_urls | Gateway / Session 及受权导出读模型 | 查询/导出适配 | covered | 受权导出按实际事件历史生成，不直读 Agent DB |
| agent-requests GET、resolve approve/reject | Control / D5 / Proposal/Decision | W3 | covered | 平台业务提案新增，运行时 Request 保持独立 |
| 动作契约、schema 校验、资源引用预览 | Control 共享 Command；Gateway/UI 适配 | W3 | covered | 版本化契约；未知 kind 禁止批准 |
| apply、审批后续聊、panel refresh、恢复扫描 | Control / D5 Receipt；Gateway Task/Inbox | W3 | covered | receipt + Outbox 新增，不依赖浏览器在线 |

枚举范围无 missing；原平台已经停用的工具和外部文件系统实现已明确归属。可选 review 扩展不阻塞五个机制的基线设计；当前实施范围仅 AFS 与 call_agent。

## 架构映射与依赖关系

遵循 [architecture.md](/home/tao/code/github/media_agent/harness/contributing/architecture.md)：入口只绑定并转换 Command；单聚合写入放 service/domain/policy；上述 W1–W5 放所属服务的 biz/workflow，各服务只负责自己的那一段。消费侧声明窄端口，生成 client/DTO 只在 biz/shared/client 适配。DAL 实现领域仓储，不承接编排；不在事务内调用外部系统，不跨 Domain service 直接 import，不跨服务建外键。

Go SDK 与 UI SDK 只消费公开协议、呈现审批和查询结果，不拥有这些领域。新 API 尚待 IDL 定义，后续客户端通过现有生成链路产生；此稿不手写新接口或新增一份 TypeScript 业务后端。

```mermaid
flowchart TD
    B[已有身份 / Workspace / Session / Task / FIFO] --> I[明确 invoke 许可与结果接收契约]
    I --> C[AgentCall 和可靠结果交付]
    B --> M[MemoryStore 原生内容 / CAS / Attachment]
    B --> F[AFS Grant / Mount 对账]
    C --> T[Teamwork Project / Run]
    F --> T
    B --> P[ChangeProposal / 共享 Command / WorkspaceCommand]
    M --> R[自动反思 / 固定窗口 / 检查点]
    C -.复用执行结局设施，不强依赖 Call 业务.-> R
    P -.可选 review 模式.-> R
```

这是领域依赖图，不是实施排期：普通 AgentCall 不依赖 Teamwork/AFS；原生记忆不依赖 AFS；直接写反思不依赖 Builder 审批。媒体 Conductor Job 与上述会话委派保持现有边界。

## 请优先 review 的决定

1. 保留现有服务边界：原生文本记忆和配置审批都先放 Control，不单独创建 Memory/Builder 服务；吞吐隔离以后可经端口拆分。
2. 新增跨 Workspace Project/Run，保留已有同 Workspace Topology 的语义与版本；Auth Team 不是协作项目。
3. AgentCall 依赖确定 Task/Turn 结果与持久输入回执，接受相对源实现的可靠性补强；不搬迁 CP 的 turn_claim。
4. ChangeProposal 与 AgentRequest 分开；领域动作由 Go 应用用例统一校验，applied 以真实 receipt 为准；Command 是缺失的独立业务能力。
5. AFS 与原生 Memory 分别授权和对账；不承诺旧提供方无法保证的强撤销/即时缓存刷新。反思 review 模式是可选扩展，需单独确认是否进入基线范围。

其余聚合、事务、幂等、撤销及晚到消息规则见各 Domain/Workflow。边界取舍记录于 [ADR 0019](adr/0019-core-agent-collaboration-boundaries.md)，状态为 proposed。

## AFS / call_agent 实现索引

本节覆盖上表的历史基线差距：Control 原生共享 Workflow、生成的 AfsSharingService、Gateway 私有实例执行、外部 AFS 生成 gRPC 适配和 Docker/Kubernetes FUSE 装配已实现；Call 持久受理、嵌套结算、needs_input、自动交付、取消和未知提交恢复已实现。入口为 managed Agent 的平台 MCP 工具。

跨用户 invoke 与 Workspace 退出已由调用治理实现。2026-12-10 补齐权威 Project/Roster 与 Project Grant、持久 AliasSlot/managed FUSE 内核卸载屏障及安全复用、Runtime 工具事件消费回执与自动回退仲裁。具体证据见 [补全计划](../plan/afs-call-completion.md)和[审查记录](../review/afs-call-completion.md)。初始矩阵的“落地情况”保留为迁移前基线。

仍待开发：原生 Memory Entry/Revision/CAS/Attachment/FUSE/Reflection；Builder ChangeProposal/Decision/ApplyReceipt 与 Workspace Command；Memory/Builder 对应的平台 UI 和 Go SDK 封装。Teamwork 的公开 UI/Go SDK 已实现并验证。AFS 物理文件删除与 Web 文件浏览未纳入当前实现。真实模型推理 E2E、真实 Kubernetes FUSE 属于验收事项，不能与未开发功能混列。
