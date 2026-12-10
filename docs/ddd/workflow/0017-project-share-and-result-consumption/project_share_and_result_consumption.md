---
name: project_share_and_result_consumption
description: 项目目录授权、别名释放和前台持久消费
participants:
  - media_control
  - media_agent_gateway
  - media_runtime_controller
  - media_agents
domains:
  - teamwork
  - afs_binding
  - agent_call
  - runtime_session
---

## 项目授权

```mermaid
sequenceDiagram
    participant M as 项目管理者
    participant C as Control Workflow
    participant D as Control DB
    participant O as 接收 Workspace owner
    participant G as Gateway/FUSE
    M->>C: 创建 Project/提议 Workspace 成员
    C->>C: 事务外查询当前组织/管理权/调用资格
    C->>D: TX Project/Roster CAS pending_consent
    O->>C: 确认加入(expected_roster_version)
    C->>D: TX 成员 active + roster version
    M->>C: Grant(shared directory, project)
    C->>D: TX 目录授权与权限上限
    O->>C: 接收 Workspace 显式 Mount
    C->>C: 当前 Project/Roster + owner 权 + 环境校验
    C->>D: TX 挂载选择与版本
    C->>G: 事务外应用当前计划
    M->>C: 移除成员/删除 Project
    C->>D: TX 名单/项目失效
    C->>G: 当前计划返回 unmount，扫描至逐实例确认
```

Roster 不安装挂载；接收 owner 的确认与最终 Mount 是不同许可。Grant 更新、成员移除与接收变更依靠 project/directory/mount CAS 及持续读取当前事实收敛，远程 Auth 查询不在事务内。Auth 错误不等于成员被移除。项目删除保留墓碑，拒绝新计划，仍能读取撤销意图进行卸载。

## 别名生命周期

```mermaid
sequenceDiagram
    participant U as 资源管理者
    participant C as Control
    participant D as Control DB
    participant G as Gateway
    participant F as Managed FUSE
    U->>C: release mount(expected_revision)
    C->>D: TX releasing + 单调 alias epoch
    C->>G: Apply unmount(epoch,resource UID,incarnation)
    G->>F: 可信实例上的版本化命令
    F->>F: 每别名串行，先 fsync high-water journal
    F->>F: 调原 FUSE，核实 inventory 与内核挂载表
    F-->>C: 版本/世代观测（经 Gateway）
    C->>D: TX 全实例屏障后 released
    U->>C: 同名新 mount
    C->>D: TX 新 mount ID + 更高 epoch
    G->>F: Mount(new epoch)
    G->>F: 迟到 Unmount(old epoch)
    F-->>G: 拒绝低 epoch，不触及新挂载
```

不能用旧实例离线或普通 404 代替退出事实；未知实例阻止释放。journal 与 Agent 可写挂载目录物理隔离。sidecar 重启保留 high-water，Pod/容器重建以 resource UID 拒绝旧请求。inventory 已清除但内核仍挂载时拒绝确认，并由 supervisor 终止旧提供方、重启清理后再对账。已释放记录仍保留，不再拥有当前 alias 槽。

## 前台与自动交付

```mermaid
sequenceDiagram
    participant P as 父 Agent
    participant G as Gateway
    participant D as Gateway DB
    participant R as 父 Runtime
    P->>G: 前台 call_agent(可信 parent Turn)
    G->>D: TX Call/Task + ForegroundClaim
    G->>D: 固定不可变结果 revision
    G->>D: TX offered token，阻止自动派发
    G-->>P: result + opaque receipt token
    P->>R: 原生 tool_result 通知
    R->>R: TX Message/Event + 消费回执（截断前提取）
    G->>R: 查询 token 对应持久证据
    alt recorded
        G->>D: TX consumed，不创建父输入 Task
    else parent Turn 仍运行
        G->>D: 保持 pending，不冒充丢失
    else 受锁确认 Turn 终态且没有回执
        G->>D: TX 自动交付 Task/Outbox
        G->>P: 原 Task ID 幂等接收
    end
```

运行时的终态提交与工具结果持久化通过 Session 锁串行；终态后拒绝迟到事件。ACP response 结束前必须排空已到通知。GET 和 HTTP 返回不构成 consumed；只有指定 token/Call/revision/父 Session/Turn 的持久工具结果可以确认。前台超时返回 running 时关闭未提供结果的 claim，后续结果走自动交付；崩溃中的 offered/waiting claim 用运行时证据恢复。

具体 IDL、迁移、代码位置和验证边界见 [规格](../../../spec/afs-call-completion.md)。
