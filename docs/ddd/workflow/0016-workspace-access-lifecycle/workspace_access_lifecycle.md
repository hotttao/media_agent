---
name: workspace_access_lifecycle
description: 显式跨用户委派授权与 Workspace 退出清理
participants:
  - media_control
  - media_agent_gateway
  - media_runtime_controller
  - AFS Provider
domains:
  - workspace
  - afs_binding
  - agent_call
  - agent_session
  - agent_task
---

## 一句话说明

Control 管理调用授权和退出状态，Gateway 保留调用链身份并持续检查许可；删除先关闭受理，确认 Call/AFS 清理，再回收计算实例，最后保留 deleted 墓碑。

## 显式授权与委派

```mermaid
sequenceDiagram
    participant U as 目标管理者
    participant C as Control
    participant G as Gateway Call Workflow
    participant D as Gateway DB
    participant A as 目标 Agent
    U->>C: PutInvocationGrant(subject, expected_revision)
    C->>C: 管理权/组织/目标状态校验；TX 更新 Grant revision
    G->>C: ResolveInvocation(initiator,root Workspace,target)
    C-->>G: allowed, execution_user_id, grant_id/revision
    G->>C: 事务外准备目标运行配置
    G->>D: TX 锁 Workspace fences + Session/Call/Task/Outbox/Execution
    G->>C: 派发前/凭据读取/MCP 重新核验原授权
    G->>A: 目标执行身份下的幂等 Task
    A-->>G: 确定结果
    G->>D: 固定结果与原父 Session 交付意图
```

InvocationGrant 支持 user、workspace、organization。organization 是组织内显式公开调用，对应参考平台 public Agent 的调用能力；原有 public/read 元数据不会自动成为 invoke。双方当前 owner 必须仍获组织/团队访问许可，且 root/target 同组织、running；查询错误不当作明确撤权。相同 owner 使用稳定 owner 决策。

原始 initiator/root Workspace 从可信父 Session 推导，不能由工具参数指定。子 Session/Task 归目标 execution principal，Call 保存父 Session owner、原始发起人及 grant/revision；调用方只经 Call 读结果，不获得目标私有 Session 或凭据。嵌套调用继续用原始 initiator/root 授权，防止借中间 owner 的私有许可扩权。复用子 Session 要匹配委派来源和原授权版本；授权撤销/版本更新后不发新运行凭据，并将活动调用送入既有取消链。已持久且已交给调用方的结果不能追溯收回。

## 生命周期时序

```mermaid
sequenceDiagram
    participant U as Workspace 管理者
    participant C as Control Lifecycle
    participant D as Control DB
    participant G as Gateway
    participant R as Native Runtime / FUSE
    U->>C: DELETE Workspace(expected_version)
    C->>D: TX1 CAS deleting + revoke InvocationGrants
    C-->>U: 202 deleting
    C->>G: QuiesceWorkspaceCalls
    G->>G: TX 持久 Workspace fence，关闭旧授权请求受理
    G->>G: 持久取消涉及该 Workspace/root 的 Call 与后代
    C->>D: TX2 撤销 owned shares 与 receiving mounts 的期望
    G->>R: 中断确定 Turn；未知提交只查询，不重放
    C->>G: 按 revision/incarnation 对账卸载
    G->>R: 验证实例，执行/确认卸载
    G-->>C: Call 结清与全实例 unmounted
    C->>D: TX3 CAS retiring（清理屏障已完成）
    C->>G: RetireWorkspaceRuntime(frozen Spec)
    G->>R: 持久退出标记，停止计算实例
    R-->>G: 实例/Pod 退出确认
    G-->>C: complete
    C->>D: TX4 CAS deleted；保留墓碑和数据
```

清理扫描也检测 owner 的权威团队访问许可：明确 denied 时进入 access_suspended，撤销调用许可并清理 Call/AFS，保留 Workspace；鉴权网络错误只重试，不错误删除或暂停。暂无自动恢复/解封流程，重新加入团队不会自动重开旧授权或旧调用受理。

Call 与 AFS 是独立副作用，一方出错仍尝试另一方。Gateway fence 与 Call 受理共用本地事务锁，阻止已拿旧远程决策但尚未提交的请求跨过退出屏障。AFS 新建/授权/挂载事务锁定 involved Workspace，和 deleting CAS 串行，避免清理结束后又产生新共享。

retiring 是持久屏障：此后不再因运行实例消失重新等待 AFS 旧实例观测，只恢复 native 退出。Docker 写 retired state 后禁止 Ensure，删除自有 Agent/FUSE 容器但保留卷/文件。Kubernetes 保留 retired CR/零副本 StatefulSet，CAS 拒绝旧 Save，等待所有匹配 Pod 消失。它们是防旧请求重建的墓碑，不能被普通 Ensure 清除。

deleted 只在上述屏障均完成后提交。AFS 当前实例查询可使用该权威退出完成事实返回空集合，不能把普通 API 404 或暂时失联当作实例已停止。删除不物理删除共享字节、Workspace 卷、Call 结果或 Session 历史。

## 幂等、失败与可观测状态

| 边界 | 机制 | 失败语义 |
|:---|:---|:---|
| Grant 更新 | subject 唯一键与 expected_revision | 异步旧决策不能发放新运行凭据 |
| 删除受理 | Workspace version CAS | 重复请求返回当前生命周期，版本冲突 409 |
| Call 受理/退出 | Workspace fence + 排序事务锁 | 旧授权不能在清理屏障后产生新 Call |
| 取消未知提交 | 持久 submission_started 与幂等键查询 | 未跨提交边界可确认取消；未知仍 settling |
| AFS 清理 | 目录/挂载 revision 与实例 incarnation | 未卸载或创建 unknown 保持 deleting，不伪造完成 |
| 计算退出 | 持久 retired 墓碑、UID/Spec 核验 | 失败保持 retiring，扫描恢复，不重复创建 |

Task 的 attempt 不是发生远程提交的证据。派发器在 SubmitTurn 前持久标记 submission_started，状态 CAS 与取消竞争；模型凭据读取失败、未触及提交边界的 Task 可以确定取消。历史尝试以保守标记迁移，避免误判已经发生的未知提交。

## 架构映射

Control：workspace Domain/仓储持有 Grant 与生命周期，workspace_governance Workflow 编排 AFS 和 Gateway；Gateway：agent_call Workflow 保留委派关系及 Workspace fence，agent_session service 通过窄端口验证委派；原生回收在 shared/client 和 runtime controller。生成 HTTP DTO 不进入业务 Workflow，远程调用不持有数据库事务。
