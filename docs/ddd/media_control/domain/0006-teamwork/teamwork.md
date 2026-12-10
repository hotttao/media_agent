---
name: teamwork
description: 多 Agent 成员与协作拓扑的版本化控制配置
dependencies:
    - workspace
    - agent_configuration
related_workflow:
  - project_share_and_result_consumption
  - teamwork_runtime_change
---

## 一句话职责

Teamwork 负责同 Workspace Topology 与跨 Workspace Project/Roster 的版本化控制事实，是运行期协作配置与项目资源意图的权威来源。

## 边界

### 做什么
- 创建、更新、查询和删除 Teamwork Topology。
- 校验成员引用、边引用、入口成员和拓扑可达性。
- 管理跨 Workspace 项目、名单与独立挂载许可，发布 Project 事件并保留资源 Saga 意图。
- 发布版本变化供 Gateway 限制新任务。

### 不做什么
- 不管理用户 Team；用户团队归 `media_auth`。
- 不保存运行中的 Turn 或 Session Link。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 管理拓扑 | CRUD 版本化 Teamwork | `TeamworkService.Create/Get/List/Update/Delete` |
| 管理成员 | 修改 Agent 成员和协作边 | `UpdateMembers/UpdateEdges` |
| 项目元数据 | 名称/说明 CAS 更新，创建键幂等 | `TeamworkProjectService.CreateProject/UpdateProject` |
| 项目候选 | 当前组织/owner 权限/显式 invoke 资格；跨过滤页游标 | `ListRosterCandidates` |
| 项目当前上下文 | 当前 coordinator owner 的受权名单与工作空间投影；返回前复核名单版本 | 私有 `GetProjectContext` |
| 获取运行配置 | 通过内部 acting-user 身份返回当前 active 版本的只读拓扑 | `TeamworkService.GetRuntimeContext` |

## 领域事件

`TeamworkTopologyChanged` 在 Topology Create、Update、Delete 的同一事务写入 Outbox，载荷只包含 `event_id`、`workspace_id`、`topology_id`、`topology_version` 和 `status`。事件不包含成员配置、Runtime Context 或 Provider API Key。

## 数据模型

### `teamwork_topologies`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text PK | Teamwork Topology ID |
| workspace_id | text | 所属 Workspace |
| name | text | 拓扑名称 |
| entry_member_id | text | 入口成员 ID |
| version | bigint | 拓扑版本 |
| status | text | active/archived/deleted |
| created_at | timestamptz | 创建时间 |
| updated_at | timestamptz | 最后更新时间 |

### `teamwork_members`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| topology_id | text | 所属 Topology |
| member_id | text | Topology 内成员 ID，与 topology_id 联合主键 |
| agent_config_id | text | 成员使用的 Agent Configuration |
| name | text | 成员显示名称 |
| created_at | timestamptz | 创建时间 |

### `teamwork_edges`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| topology_id | text | 所属 Topology |
| from_member_id | text | 上游成员 ID |
| to_member_id | text | 下游成员 ID |
| mode | text | delegate/handoff/broadcast 等协作模式 |
| configuration | jsonb | 协作边参数 |

### UUID 生成规则

Topology 和 Member 使用 ULID；更新以 `expected_version` 乐观并发控制。

## 能力详细说明

### Update

1. 校验 Workspace 与 expected_version。
2. 校验成员引用同一 Workspace，边端点存在且满足拓扑规则。
3. 原子写入新版本并发布 `TeamworkTopologyChanged`。

### GetRuntimeContext

1. 仅接受 Control 内部服务令牌建立的 acting-user 身份，并按该用户校验 Workspace owner。
2. 只投影当前 `active` Topology 的 ID、Workspace、版本、入口成员、成员与边。
3. 创建、更新和投影时均校验成员的 `agent_config_id` 属于同一 Workspace；当前一个 Workspace 只有一个 active Agent Configuration，多个成员可以复用该配置。
4. Provider API Key 不属于 Teamwork 投影；Gateway 仍通过 Workspace Runtime Context 按单次运行请求获取。

## 跨 Workspace 协作项目

Teamwork Project 是本 Domain 的新增聚合，不是把 Topology Member 的 agent_config_id 改成任意 Workspace。既有 Topology、版本事件和同 Workspace 校验继续保留。项目与拓扑可以关联，但版本不可混用。

### 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| TeamworkTopology | 原成员和边、版本 | 已有同 Workspace 配置 | 原有引用、版本、准入约束保留 |
| TeamworkProject | 所有者、协调员、ProjectRoster、资源引用 | 项目配置与名单版本 | 一个稳定 coordinator；成员 Workspace 去重、同企业、加入资格明确 |

- Project 是持续协作范围，不是一次运行；Turn 完成不删除项目、名单或目录。
- 加入名单不等于 Workspace manage，也不等于能给别人安装挂载。调用资格、目标执行授权、挂载接收许可分别检查。
- 私有成员解析只能来自可信父 Session → Teamwork Run → Project，且父 Workspace 必须是该项目 coordinator；Prompt 的 task_context 不授予权限。
- 普通授权已允许的目标仍按普通规则解析；名单提供私有成员授权范围，不默认限制所有普通调用只能在名单内。
- 新项目默认同企业。跨用户公开调用需要目标显式 invoke 授权；不能把原平台 user/public 可见性机械等同于当前服务的 owner-only Session 权限。
- 资源引用与跨域副作用通过 [项目生命周期](../../../workflow/0012-teamwork-project-lifecycle/teamwork_project_lifecycle.md) 协调。删除/移除默认撤销后续准入及挂载，不删除历史 Session，也不自动中断已交给 Agent 的 Turn。

### 当前数据模型（迁移 000031 / 000033 / 000034）

#### `teamwork_projects`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text | 项目 ID（UUID 字符串） |
| organization_id | text | 企业边界 |
| owner_user_id | text | 管理主体 |
| coordinator_workspace_id | text | 协调员 |
| name | text | 名称 |
| description | text | 任务说明，不承担授权 |
| version | bigint | 名单/项目元数据 CAS 版本 |
| shared_enabled / shared_binding_id | bool / text | 专属共享请求及 Control AFS Binding 引用 |
| state | text | active/deleting/deleted；逻辑生命周期 |
| resource_state / resource_version | text / bigint | none/pending/needs_consent/ready/degraded/unknown/releasing/released；独立观测 CAS |
| resource_error_code | text | 可恢复资源故障投影 |
| request_key / request_hash | text | owner 范围创建幂等键及原载荷 hash |

项目、名单与 Outbox 同库；外部目录和运行会话不参与同一事务。逻辑 active 不表示资源 ready；开始新 Run/输入前验证协调员与要求的共享能力，部分挂载失败是 degraded/pending，不回滚已发生的外部创建后再丢记录。

#### `teamwork_project_roster`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| project_id | text | 项目引用 |
| id | text | 名单内稳定 member 身份 |
| workspace_id | text | 跨 Workspace 成员 |
| mount_consent | bool | 实际接收 owner 的独立挂载许可 |
| mount_id | text | 当前/历史 AFS Mount 引用 |
| state | text | pending_consent/active/removed |

coordinator 由 Project.coordinator_workspace_id 判定；invoke 每次读取当前权威决策，不复制 grant 快照。UNIQUE(project_id,workspace_id)，稳定 member ID 不复用。候选名单是权限查询投影，查询可见不等于已加入。

### 目标领域事件

`TeamworkProjectChanged(project_id,organization_id,roster_version,status,event_id)` 与项目配置同事务写 Outbox。它与 `TeamworkTopologyChanged` 是不同契约，旧消费者不得把两者合并。新任务按当前有效名单准入；已提交到 Agent 的任务沿既有生命周期处理。Gateway 用 Inbox 和单调版本收敛，不复制可写名单。

## 项目目录授权的成员契约

Project Grant 使用真实 Project/Roster。跨用户成员状态为 pending_consent -> active -> removed，只有 Workspace owner 在其当前管理权内确认后才 active；同 owner 提议可直接确认。项目 owner 的当前团队权、协调员有效状态及同组织边界持续核验。删除项目保留 deleted 墓碑，当前项目许可失效，不物理删除共享目录。成员变更 CAS project roster version，稳定 member ID 不重用。

当前 Project Grant 实现存入迁移 000031 的 `teamwork_projects`（state=active/deleted、version）与 `teamwork_project_roster`（state=pending_consent/active/removed），经 `TeamworkProjectService` 管理。项目变更已有持久 Outbox，独立 Project Outbox→Gateway Inbox/Run 准入已落地；共享授权读取实时 Project/Roster 并持续对账。Topology 仍按既有版本事件运行。

### 项目变更与创建幂等

Project 保存非空 request_key 的 owner 范围唯一键与规范化创建载荷 hash；同键同载荷返回原项目，异载荷冲突，编辑后不改变原创建身份。创建/编辑/成员变更/删除与 TeamworkProjectChanged Outbox 同事务提交；独立 `project_id + project_version`，不复用 Topology 事件。候选查询先限定组织，只有 own 或明确 InvocationGrant 的目标可见，运行状态单独表示 can_invoke；授权错误不能解释成不存在。内部运行上下文仅 coordinator owner 的服务身份可读，成员当前 owner 失权或退出则不进入上下文，名单变更中的快照返回冲突以重取。

### 专属共享资源与退出

创建时 shared_directory 是明确的资源请求，非空创建键固定该选择。协调员对其自有目录的接收许可随创建记录；其他成员的 mount_consent 只能由实际接收 owner 设置，成员确认可与同意同一命令提交，但二者仍是独立事实。撤销同意立即使专属目录 Plan 无凭据，并对账释放旧 Mount；重新同意使用新的 Mount/alias epoch。普通 Project Grant 目录与专属目录分开，专属目录的 managed_project_id 不允许被其他项目/普通 share 收养。

Project 保留 shared_enabled/shared_binding_id/resource_state/resource_version/resource_error_code；资源观测独立 CAS，不伪造名单版本。名单或项目元数据变更先标 pending，所有已同意成员的真实挂载收敛后 ready；缺同意为 needs_consent。创建 unknown 不另建目录，恢复沿现有 AFS 授权发现接口。删除共享项目先 deleting，关闭本地 share/mount 受理 fence；专属共享 revoked 且逐实例释放后才发布 deleted，保留物理字节。无共享请求的旧元数据项目仍直接保留 deleted 墓碑。
