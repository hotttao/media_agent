# workspace domain 变更记录

## 2026-09-17：Workspace 归属企业部门

- Organization 定义企业客户与功能授权上限，Team 定义企业内部门，Team 与 Workspace 为一对多。
- Workspace 从用户 owner 模型调整为 Team 组织所有权，新增不可变 `organization_id`、`team_id`；`created_by` 仅保留创建审计。
- Workspace action 同时受 Organization 状态、Team Membership、Team 有效功能和 Workspace 状态约束。
- Workspace 仍是业务资源与运行数据的隔离边界；资源分享继续使用资源服务自己的 Resource Grant。
- Workspace.Create 必须拒绝 decommissioning/decommissioned Team，并参与跨服务 Team Decommission Workflow 的引用检查。

## 2026-09-20：固定 Workspace 授权接口边界

- 创建请求显式携带 Organization/Team，`created_by` 只从认证主体取得。
- 普通列表按调用者可访问的 Team 收敛；详情和更新从持久化 Workspace 归属反查权限。
- 增加受内部凭证保护的 Workspace access check，资源服务不得信任客户端自报 Workspace/Team。

### 能力覆盖矩阵

| 原能力 | 目标限界上下文 | Domain | 聚合/读模型 | Workflow | 状态 |
|:---|:---|:---|:---|:---|:---|
| 个人 owner 创建/列出/修改 Workspace | media_control | workspace | Workspace | workspace_lifecycle | deprecated-with-reason：公开 Workspace API 已切 Team 授权；owner 字段仅供历史数据迁移 |
| Team 下创建 Workspace | media_control | workspace | Workspace | workspace_lifecycle | covered |
| 按 Team/Organization 查询 Workspace | media_control | workspace | Workspace Read Model | 无：纯查询 | covered |
| 资源服务检查 Workspace action | media_control | workspace | Workspace Access Decision | authorization_projection（上游 Team 判定） | covered |
| Team 停用前检查活动 Workspace | media_control | workspace | Workspace Reference Query | team_decommission | missing |

## 2026-10-16 · 新建即具备默认运行配置

创建授权在事务外校验，Workspace、稳定 Agent 配置和初始 none/空选择 Release 在同一事务提交，失败整体回滚；用户不需要先保存空配置。资源升级仍要求显式确认。

## 2026-12-06 核心机制迁移目标（待 review）

增加 WorkspaceInvocationGrant 目标模型，明确跨用户委派的发起人与受限执行主体。读取公开资源不产生 invoke/manage 权限，项目名单不授予任意资源操作权；既有 owner 授权不自动放宽。 本次仅更新设计，未执行代码或数据迁移。

## 2026-12-09：跨用户委派与生命周期清理

参照 agent-platform 的公开可调用 Agent、目标工作空间子会话身份及删除前撤销共享，增加显式 invoke Grant、原始发起人与执行主体分离、持久受理 fence 和可恢复 deleting/retiring/deleted 流程。Task 区分领取尝试与实际远程提交意图，取消前者不误报未知。运行资源保留退出墓碑与物理数据，防止旧请求重建。
