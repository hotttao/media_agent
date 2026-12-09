---
name: workspace
description: Team 所属 Workspace 的业务隔离、生命周期与访问决策
dependencies:
    - media_auth/organization
    - media_auth/team
related_workflow:
    - agent_session_startup
    - workspace_lifecycle
    - runtime_context_assembly
    - team_decommission
---

## 一句话职责

Workspace 负责企业部门下业务资源与运行数据的隔离、可运行状态和访问决策，是其他控制配置与业务资源的归属锚点。

## 边界

### 做什么
- 在一个 active Organization 的 Team 下创建、查询、更新和删除 Workspace。
- 执行 start、stop、restart、rebuild 生命周期命令。
- 基于 Organization 状态、Team Membership、Team 有效功能与 Workspace 状态判断 action。

### 不做什么
- 不保存 Agent Session 或媒体资源。
- 不代理 Workspace 内服务流量。
- 不拥有 Organization、Team Membership 或 Team Entitlement，企业和部门事实归 `media_auth`。
- 不把 Workspace 当作企业或部门；一个 Team 可以拥有多个 Workspace。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 管理 Workspace | 创建、查询、更新和删除业务隔离边界 | `WorkspaceService.Create/Get/List/Update/Delete` |
| 控制生命周期 | 改变 Workspace 期望运行状态 | `Start/Stop/Restart/Rebuild` |
| 检查访问 | 批量或单个判断用户对 Workspace 的 action | `CheckWorkspaceAccess/BatchCheckWorkspaceAccess` |

## 数据模型

### `workspaces`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text PK | Workspace ID，跨服务稳定引用 |
| organization_id | text | 所属 Organization ID，不建跨服务外键；创建后不可变 |
| team_id | text | 所属 Team ID，不建跨服务外键；创建后不可变 |
| created_by | text | 创建 Workspace 的 User ID，仅作审计，不代表组织所有权 |
| name | text | 显示名称 |
| desired_state | text | 期望状态：stopped/running/deleted |
| version | bigint | 乐观锁版本，每次写入递增 |
| created_at | timestamptz | 创建时间 |
| updated_at | timestamptz | 最后更新时间 |

### UUID 生成规则

`workspace_id = ULID()`，由 Control 创建并全局唯一。

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| Workspace | Workspace 状态与组织归属 | 单次 Workspace 配置或状态变更 | 必须属于一个 Team；Team 必须属于同一 Organization；organization_id/team_id 创建后不可变 |

## 能力详细说明

### CheckWorkspaceAccess

1. 按 `workspace_id` 加载真实 `organization_id`、`team_id` 与状态。
2. 向 Auth 查询 Organization active、调用者 Team Membership 及该 Team 对 action 所需功能的有效授权。
3. 企业管理员在其企业授权范围内具有管理能力；Team admin/member 按 action policy 判断。
4. 状态或功能授权不允许该 action 时拒绝；资源服务仍需执行本地资源授权。

Organization/Team 查询失败时 fail closed。Workspace 创建时验证 Team 属于 Organization；由于 Team 不允许迁移 Organization，后续不需要跨服务外键维持该不变量。

创建事务提交前必须确认 Team 仍为 active；decommissioning/decommissioned Team 一律拒绝创建 Workspace。Team Decommission Workflow 只在没有非 deleted Workspace 时提交终态，从而避免部门停用后遗留可运行 Workspace。

### 接口契约

- `POST /api/v1/workspaces` 必须携带 `organization_id`、`team_id`、`name` 和 Agent 配置；服务端从认证主体取得 `created_by`，并以 `create_workspace` 权限回查 Team，禁止信任客户端提交 owner。
- `GET /api/v1/workspaces` 只返回调用者当前可见 Team 下的 Workspace；平台管理员也不能用普通用户接口绕过 Organization/Team 范围。
- `GET/PUT /api/v1/workspaces/{workspace_id}` 先从 Workspace 读取不可变 Team，再分别检查 `view`/`manage`，禁止用请求中的 Team ID 替代真实归属。
- 内部 `POST /internal/workspaces:check` 按 Workspace 真实归属执行相同判定，供资源服务验证 Workspace 边界；必须使用内部服务凭证。

启用元数据时，Workspace 创建 Workflow 在同一事务内发布 none/空资源初始 Release；配置版本从1推进至2并返回当前版本。初始配置不读取库最新版本，已有配置和会话不受此初始化行为影响。

## 应用Agent绑定
ApplicationAgentBinding由(application_id,user_id,team_id,name)唯一确定Workspace，绑定不可转移；第一次ensure固定configuration_digest，重放不同参数409。application_agent_bindings保存application_id/user_id/team_id/name/workspace_id/digest，Workspace只绑定一项；application/user/team为跨服务逻辑引用，无跨库外键。读取还要通过当前User对Workspace的授权并匹配组织/部门/owner；应用凭证不能读取runtime secrets。

## Agent 调用授权（目标扩展）

读取配置、公开可见、使用 Agent、管理 Workspace 是不同权限。既有 owner-only 用例保持；不能凭公开 slug 把调用方变成目标所有者。

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| WorkspaceInvocationGrant | 调用主体范围、允许执行/工具/结果范围、版本、撤销 | 一项目标拥有者明确授予的调用权限 | 权限不可超过授予人的管理权；结果读取和资源工具访问分别受限 |

目标 `workspace_invocation_grants`：

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 授权 ID |
| target_workspace_id | text | 被调用资源 |
| organization_id | text | 租户边界 |
| subject_ref | jsonb | caller User/Workspace/Project 范围 |
| execution_principal_ref | jsonb | 目标批准的受限执行主体，非调用方可任填的 User ID |
| capability_limits | jsonb | invoke、结果读取、工具/资源使用上限 |
| version | bigint | 变更版本 |
| status | text | active/revoked |

同一用户调用复用现有 acting-user 与目标授权。跨用户调用必须经过显式 Grant，分别记录 initiator 与 execution principal；不把调用者 Token 换成目标所有者的全权身份。当前尚无此入口，待 IDL/授权策略实现；首个落地切片可限定同用户同企业，但这不表示跨用户能力已开发完成。

授予/撤销是单聚合用例；影响运行准入/挂载/结果交付时发布版本化变更，由对应 Workflow 重新授权，不在 Workspace 仓储中调用 Gateway。

## 调用授权与退出生命周期

WorkspaceInvocationGrant 属于 Workspace 的资源授权，显式授予 user、workspace 或 organization 的 invoke；公开可读不等于可调用。organization Grant 对应组织内明确公开调用，不扩大至跨组织。最终授权检查发起 Workspace 的当前 owner/组织、目标的当前 owner/组织及运行状态；不根据提示词授权。

跨用户调用保留原始 initiator_user_id 和 root_caller_workspace_id，执行主体为目标 Agent 的 owner，调用授权引用绑定 grant_id/revision。调用方仅获取 Call 结果，不获取目标会话/运行凭据。嵌套调用继续使用最初发起人的授权，不能借目标 owner 的私有权限扩大范围。

删除先提交 deleting；owner 失去团队访问许可时进入 access_suspended。二者均禁止新增调用和挂载。清理流程先撤销授权、共享和接收挂载，协调 Gateway 取消涉及的 Call，确认实际卸载及执行结清后才完成删除标记。保留 Workspace 墓碑和资源引用，不物理删除文件；外部失败保持可重试状态。临时鉴权服务不可用不被解释成权限撤销。

删除状态为 `running/stopped -> deleting -> retiring -> deleted`。retiring 持久记录 Call/AFS 清理已经完成，随后独立恢复计算退出，不回到前置卸载等待。工作空间 owner 明确失去访问许可则进入 access_suspended，暂无自动恢复；已有冻结 target 的 AFS 配置升级不属于该流程。
