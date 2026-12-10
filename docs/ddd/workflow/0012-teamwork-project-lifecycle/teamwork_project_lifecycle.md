---
name: teamwork_project_lifecycle
description: 跨 Workspace 项目配置、共享资源与协作会话的建立和退出
participants:
  - media_control
  - media_agent_gateway
  - media_auth
  - AFS / Runtime Adapter
domains:
  - teamwork
  - afs_binding
  - teamwork_runtime
  - agent_call
---

## 一句话说明

用户创建跨 Workspace 协作范围并明确共享许可；Control 保存项目和名单，Gateway 关联协调员/成员 Session，AFS 通过独立对账建立共享访问。

## 触发与结果

| 项目 | 内容 |
|:---|:---|
| 触发 | 创建/修改项目、增删成员、开启协作聊天、删除项目 |
| 前置条件 | 用户可管理项目；协调员及成员属于同企业，调用与挂载许可独立成立 |
| 成功 | 持久项目/名单版本，资源访问就绪，Run/Session 可查询 |
| 失败 | provisioning/degraded/deleting 可恢复，不丢外部副作用关联 |

## 执行时间线

```mermaid
sequenceDiagram
    participant U as 用户
    participant C as Control Project Workflow
    participant D as Control DB
    participant F as 共享挂载 Workflow
    participant G as Gateway
    participant GD as Gateway DB
    U->>C: 创建项目/名单(operation_id, expected_version)
    C->>C: 查 Auth 成员事实、目标 invoke 及接收挂载许可
    C->>D: TX1 Project/Roster + 资源意图 + Outbox
    C-->>U: provisioning / resource status
    F->>D: 读取同一操作的资源意图
    F->>F: 事务外创建/恢复目录并应用挂载
    F->>D: TX2 资源观测、Project active 或 degraded
    C->>G: ProjectChanged(event_id, roster_version)
    G->>GD: TX3 Inbox + 单调准入投影
    U->>G: 创建/继续项目协调员 Session
    G->>C: 查询当前 Project/权限/Coordinator
    G->>GD: TX4 幂等 Run + coordinator Session 关联
    G->>G: 调用现有 Session Startup / Turn 接入
    G->>C: 后续 call_agent 私有成员准入查询
    G->>GD: Call 与成员 Session Link
    U->>C: 移除成员/删除项目(expected_version)
    C->>D: TX5 新名单版本或 deleting + 撤销资源意图 + Outbox
    F->>F: 对账卸载，不删除底层文件
    C->>G: 新版本准入事件
    G->>GD: TX6 停止未派发的新项目调用；保留已接受的执行与历史
```

### 步骤说明

TX1 不依赖 AFS 在线；副作用失败不靠删除项目行“回滚”。相同 operation_id 重试恢复原目录与成员意图。要求共享目录的项目在必要资源 ready 前不报告完全就绪；候选成员、名单、实际挂载分别显示，不把“已加入”说成“已挂好”。

Coordinator/成员会话登记由服务端可靠流程执行；task_context 只用于向模型解释成员和路径，缺失或伪造文本不改变授权。私有名单查询只对当前 coordinator 的可信 Run 开放；普通公开/个人资源按独立正常权限解析，不把名单误当全局禁止列表。

删除默认保留 Session、Call 及审计，撤销名单准入和共享访问。已交给 Agent 的 queued/running Turn 不因项目配置删除而隐式取消；显式 Cancel 另走执行命令。已经受理的结果交付按 Call 生命周期继续，后续资源 I/O 始终使用当前权限。物理文件清理是有独立保留策略的显式操作。

## 状态与不变量

Project：provisioning → active/degraded → deleting → deleted；degraded 可在对账后恢复。Roster 每次变更递增版本；Gateway 只接受更高版本，不复活已删除配置。既有 Topology 与其 AllowedTopologyVersion 不变；Project admission 使用独立键与事件。

Run 固定创建时名单版本作审计，但新的调用仍受当前准入约束。完成一个或所有子 Turn 不自动结束 Project 或卸载目录。

## 关键参数

| 参数 | 产生方 | 使用方 | 语义 |
|:---|:---|:---|:---|
| operation_id | 用户入口 | Control | 一次配置变更的恢复关联 |
| roster_version | Project | Gateway | 项目准入版本，不是 topology_version |
| member_id | Project | Run/Call | 不复用的成员身份 |
| run_id | Gateway | Session/Call | 一次协调会话关联 |
| mount_consent_ref | 目标 Workspace 管理方 | Control | 挂载接收许可，不能由 public 推导 |

## 一致性边界

TX1/TX5 只提交 Control 本地事实和交付意图；TX2 保存提供方观测；TX3/TX6 为 Gateway Inbox/准入本地事务；TX4 不与 Control/Agent 跨库事务。外部创建结果不明确时 Project 保留 provisioning_unknown 资源原因并等待发现，不无限新建目录。

## 幂等、重试与补偿

| 步骤 | 幂等键 | 重试策略 | 补偿/恢复 |
|:---|:---|:---|:---|
| 配置 | project/operation_id、expected_version | 原命令查询 | 旧版本 409 |
| 目录/挂载 | binding/mount/revision | 共享对账 | 记录未收敛，不删已发生事实 |
| 准入事件 | event_id、project/version | Inbox + 单调更新 | 乱序不恢复旧版本 |
| 会话建立 | run 创建键/member/来源 Call | 已有 Session Startup 幂等 | 实例重启恢复关联，不重跑模型 |

## 权限与失败

项目所有权不等于成员 Workspace 管理权，目标公开也不等于可以安装目录。Auth 提供成员与功能上限，Control 做 Project/资源授权，Gateway 做 Session/Call 授权。跨存储环境、缺共享卷、目标离线分别记录可观察错误；离线可保存期望，直到实际 ready 前不宣称完成挂载。

## 结果事件

TeamworkProjectChanged 供 Gateway 准入；Run/Call 查询供时间线。不能从 agent-sys 文本推导项目成功或媒体 Job 状态。

## 实施契约补充

现有 Project Grant 项目兼容保留；显式请求专属共享的项目持久化共享意图和独立资源状态，不把 metadata active 等同于 FUSE ready。共享创建使用 Project 身份作为本地受理 fence：AFS 共享意图提交事务核实当前 Project 仍 active，项目删除先关闭该受理许可，再查询/撤销同一稳定 alias 的共享，避免删除扫描结束后旧创建才提交。外部物理创建仍在事务外，由已有 AFS unknown 恢复处理。

成员加入确认与共享挂载同意分别记录；对 foreign owner 只有实际接收 owner 能同意自动挂接。Project Context 从内部 acting-user 获取，Gateway 以自己的 SessionLink 确认 Run，不从浏览器或提示词接收可信 project_id。项目 Outbox 独立于 Topology，在本地变更事务落库；Gateway Inbox 和当前内部查询共同阻止新工作使用旧名单。
