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

### `teamwork_project_runs`（目标）

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | Run ID |
| project_id | text | Control 项目引用 |
| roster_version | bigint | 创建时的名单快照版本 |
| coordinator_session_id | text | 协调会话 |
| status | text | active/closed |
| created_at | timestamptz | 创建时间 |

### `teamwork_project_session_links`（目标）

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
