---
name: teamwork_runtime
description: Teamwork 拓扑版本与运行中 Agent Session 的关联
dependencies:
    - agent_session
    - agent_task
    - media_control/teamwork
related_workflow:
    - teamwork_runtime_change
---

## 一句话职责

Teamwork Runtime 负责把版本化协作拓扑实例化为 Agent Session 关联，并控制拓扑变化后的新任务准入。

## 边界

### 做什么
- 为 Teamwork Turn 创建成员 Session 关联。
- 记录每个运行实例使用的 topology version。
- 拒绝旧版本新任务并取消尚未开始的任务。

### 不做什么
- 不修改成员和协作边定义。
- 不强制终止已经开始的 Turn。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 创建协作 Turn | 按拓扑版本建立 Session Link | 待 IDL/用例定义（当前未实现） |
| 查询运行会话 | 返回拓扑实例关联 | 待 IDL/用例定义（当前未实现） |
| 应用拓扑变更 | 更新新任务准入版本 | `HandleTeamworkTopologyChanged` |
| 校验任务版本 | 只允许当前 Allowed Topology Version 的新任务 | `AllowsTask` |

## 数据模型

### `teamwork_session_links`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text PK | Teamwork Session Link ID |
| topology_id | text | Control 中的 Topology ID |
| topology_version | bigint | 实例化时使用的拓扑版本 |
| teamwork_turn_id | text | 一次 Teamwork Turn ID |
| member_id | text | 拓扑成员 ID，同一 Turn 内唯一 |
| session_id | text | 对应 Agent Session ID |
| status | text | active/finishing/finished/cancelled |
| created_at | timestamptz | 创建时间 |
| finished_at | timestamptz nullable | 自然结束时间 |

### UUID 生成规则

Link 与 Teamwork Turn 使用 ULID，Control 的 topology ID/version 原样引用。

### `teamwork_topology_versions`

保存每个 `topology_id` 的不可变 Workspace 归属、Allowed Topology Version 与 active/deleted 状态；版本只能单调递增，后续事件不得转移归属。新 Task 的 `workspace_id` 必须与该归属一致。

### `teamwork_topology_inbox`

以 Control `event_id` 为主键保存已应用事件，保证至少一次投递不会重复产生取消副作用。

## 能力详细说明

### HandleTeamworkTopologyChanged

1. 按 topology ID/version 幂等消费事件。
2. 将旧版本标记为不接受新 Task，取消尚未领取的任务。
3. running Link 保持到 Turn 自然结束，再进入 finished。

Agent Task 仅在显式携带 `topology_id + topology_version` 时受该准入规则约束；两个字段必须同时存在。事件应用事务只取消旧版本的 `queued/retry_wait` Task，已经进入 `running/waiting_turn` 的 Task 与 Turn 自然结束。

## Project 的运行期关联

Teamwork Run 为跨 Workspace Project 的新增运行聚合，不改变既有 Topology Link 及 Allowed Topology Version。

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| TeamworkRun | 项目/名单版本、coordinator Session、成员 Session 关联 | 一次协调会话运行 | Session 必须属于所声明的成员 Workspace；记录版本不授予超出当前权限的能力 |

### `teamwork_project_runs`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | Run ID |
| project_id | text | Control 项目引用 |
| roster_version | bigint | 创建时的名单快照版本 |
| coordinator_session_id | text | 协调会话 |
| status | text | active/closed |
| created_at | timestamptz | 创建时间 |

### `teamwork_project_session_links`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| run_id | uuid | 协作运行 |
| member_id | text | Control 稳定名单身份 |
| workspace_id | text | 校验后的成员 Workspace |
| session_id | text | Gateway Session |
| role | text | coordinator/member |
| call_id | uuid nullable | 成员来源调用 |

唯一(run_id,session_id)，不依赖提示词或前端登记的 parent_session_id 进行结果路由。关系只保存引用，结果路由由 Agent Call 决定。

会话列表、时间线与只读子聊天来自 Run/Call/Task/Agent 查询投影；不能解析助手文本判断项目成功。项目可以跨多轮继续，Run 关闭不删除 Project；Project 删除不自动删除 Session。项目版本事件以独立 project admission projection + Inbox 收敛，不能复用 topology_id 字段存 project_id。纯关联查询不额外创建 Workflow。

## Project 协调会话与事件准入

Run 创建键在 owner 范围唯一，规范化请求 hash 固定 Project/显式 Session/标题；相同 key 返回原 Run，异载荷冲突。新 coordinator Session、Run 和唯一 SessionLink 同事务写入；登记已有 Session 必须校验当前 owner、协调员 Workspace 和有效状态，并且不能从别的 Run 迁移。只有实际 Call 能登记 member Link，不接受前端 parent_session_id 作为可信来源。

协调聊天保留 ProjectInput（run/request_key/input_hash/roster_version/task_id），与 AgentTask/Outbox 原子提交。public AgentTask 不能伪造 teamwork_chat source。聊天与 Run 使用当前受权 Control 上下文，要求配置的共享资源 ready；重复输入返回原 Task，换内容冲突。关闭 Run 保留会话与历史，不删除 Project。

独立 ProjectAdmission/Inbox 拥有不可变组织/协调员及单调 Project version；同 event ID 不同事实拒绝，同版本不同状态拒绝，旧事件忽略，退出身份不可复活。事件与当前快照可更新该投影；更新时取消尚未形成远程提交意图的旧输入，同时写取消 Outbox。submission_started 或已关联 Turn 的执行沿原有结局处理。运行查询只在当前项目 owner 权限内返回关联，外部目标完整私有 Session 历史不因 Link 而公开。

### 可信 Project Call 与委派结果

协调员 Turn 的项目身份来源为原生受管理 Runtime 当前 execution epoch/instance/active Turn 所证明的 `Turn.idempotency_key`（Gateway Task ID），再匹配 teamwork_chat 的不可变 ProjectInput，或精确的 Call Delivery→parent Task。只有 SessionLink、客户端传入的项目身份、普通用户在协调会话发起的 Turn 都不能继承。成员执行保留 execution owner 身份，不取得协调员项目私有上下文；其嵌套调用继续走原有显式 invocation 授权与 Call 树结果汇总。

Call 保存可选不可变 project_run_id/member_id/roster_version；子 Session Link 与 Call/Execution/Task 原子提交，复用同一 Run/member 的子会话保留最初创建来源，后续调用仍逐条记录在 Call 时间线。元数据不是 invoke grant，也不限制调用者原有的独立授权目标。`platform__teamwork_context` 无 project_id 参数，仅在可信项目协调 Turn 返回当前 brief/roster/资源状态，不返回凭据或执行 owner 私有配置。

Dispatcher 提交前先在事务外读取当前 Control 授权，再将 Project Inbox 投影、Run 状态、任务未提交状态与 submission_started 串行化。未受理任务因项目变化取消并写 cancellation Outbox，资源恢复中保留 retry_wait；已写 submission intent 或已知 Turn 的执行保留原生命周期，结果 continuation 不因新项目准入关闭而丢失。时间线仅向 Run owner 在当前管理权限内提供委派 Call 结果；SessionLink 不授予读取成员完整历史的权限。
