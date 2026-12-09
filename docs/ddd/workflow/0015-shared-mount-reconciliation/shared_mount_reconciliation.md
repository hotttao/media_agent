---
name: shared_mount_reconciliation
description: 将共享目录和原生记忆挂载意图收敛到实际运行实例
participants:
  - media_control
  - media_agent_gateway
  - Runtime Adapter
  - AFS Provider
domains:
  - afs_binding
  - memory_store
  - agent_instance
---

## 一句话说明

Control 保存业务授权与期望，Gateway 提供可信实例事实，外部适配器执行挂载，按资源版本和实例世代持续对账实际状态。

## 触发与结果

| 项目 | 内容 |
|:---|:---|
| 触发 | 授权/挂载变更、实例启动/重建、观测超时、内容版本变更 |
| 前置条件 | Workspace 与当前实例绑定可信，提供方具备所需能力 |
| 成功结果 | 当前有效实例均回报目标 revision 的就绪状态 |
| 失败结果 | pending/degraded/unknown/revoking 可查询；不把数据库写入等同实际挂载 |

AFS Binding/Grant/Mount 与 MemoryStore/Attachment 分别拥有自己的事实。此 Workflow 共享恢复方式，不新增混合两种资源的 Mount 业务领域。

## 执行时间线

```mermaid
sequenceDiagram
    participant U as 资源管理者
    participant C as Control Workflow
    participant D as Control DB
    participant G as Gateway 实例注册
    participant P as AFS Provider
    participant R as Runtime Adapter/Sidecar
    U->>C: 共享/挂载变更(expected_version, operation_id)
    C->>C: 校验资源权、接收许可与环境能力
    C->>D: TX1 目录/Grant/Mount 期望与 revision
    C->>G: 查询当前实例集合及 incarnation
    C->>P: 事务外创建/发现目录（AFS 如需）
    C->>D: TX2 保存确定提供方引用或 unknown outcome
    C->>G: Apply(mount, revision, instance, incarnation)
    G->>G: 核验本地实例与原生 UID/generation/running
    G->>C: 私有 MountPlan 查询
    C-->>G: 当前授权计划及运行密钥
    G->>R: 事务外 FUSE Mount/Unmount
    R->>P: 外部凭据校验及共享 I/O
    G->>G: 再核验实例世代
    G-->>C: 观测(revision, instance, incarnation, status)
    C->>D: TX3 CAS 接受当前世代观测
    U->>C: 撤销访问
    C->>D: TX4 撤销授权 + unmount 期望
    C->>R: 重复发送卸载直到当前实例回执
    R->>C: 实际卸载观测
    C->>D: TX5 结算撤销状态
```

### 步骤说明

TX1 可以先提交而提供方离线，API 返回 pending。目录创建只有确定引用后才进入挂载；提供方缺少幂等创建/按操作发现能力时，创建超时进入 unknown，不能每次重试创建新目录。适配器需提供发现或人工关联入口，未解除前资源不 ready。

AFS 当前通过 Control 主动对账及 Gateway 私有计划拉取实现启动重放。Gateway 核验原生运行 UID/generation、实例 admission 和 incarnation；不接受任意用户传入的 sidecar endpoint，不复用用户 Session Token 作为 sidecar 永久凭据。公开管理查询仅返回脱敏投影；目录密钥加密保存在受控提供方引用中，只给获授权的内部运行端，不进入 UI、事件和日志。

一个 Workspace 可有多个实例。观测按 instance_id + incarnation + desired_revision 存储；旧实例/旧版本的迟到 ready 不覆盖当前 pending。总体 ready 必须满足当前有效实例集合的策略，不能以“找到一个 Pod 成功”替代。离线实例恢复时重新取当前授权，不能缓存旧挂载计划继续使用。

## 原生记忆内容与缓存（后续目标，非本次 AFS 实现）

MemoryStore 内容来自 Control API，FUSE 只是读写适配器。写入事务原子保存 Entry/Revision/Outbox，flush/fsync 成功需要 API 的持久回执；本地 write() 成功不等于持久化成功。Entry CAS 与路径唯一校验在 REST 和 FUSE 共用领域能力中执行。

内容变化 Outbox 驱动受限失效通知及定期版本对账。参考 sidecar 的 Invalidate 仅清磁盘缓存/刷新快照，已加载 fileNode.buf 可能保留旧内容；Direct I/O 也不能自动消除此问题。目标适配器必须处理加载节点的版本/epoch；脏缓冲不能静默丢弃，应在提交时 CAS 冲突。未满足此契约的旧镜像不能承诺即时跨实例新鲜度，须在基础设施适配层修正或替换后验收。外部 AFS 的 FUSE/共享卷缓存能力也不自动提供线性一致读。

## 状态与不变量

期望 mounted/unmounted 与观测 pending/ready/error/unknown 分离。授权版本单调前进，观测不能授予权限。撤销后立即禁止新的 bootstrap/API 授权，实际卸载仍可能 pending；不能撤回已被进程读取的字节。参考提供方 RevokeDir 的断开现有挂载行为不证明目录/密钥永久失效，不能用该调用宣称强撤销或物理删除。

取消尚未执行的挂载仍需留下 unmounted 意图；外部已发生的创建/挂载通过显式清理收敛。删除 Workspace、Project 或 Attachment 不隐式删除目录中的文件。物理删除需要独立保留与授权策略。

## 关键参数

| 参数 | 产生方 | 使用方 | 语义 |
|:---|:---|:---|:---|
| resource_id / operation_id | Control | provider/恢复者 | 稳定业务与副作用关联 |
| desired_revision | 资源聚合 | adapter/观测 | 期望版本 |
| instance_id / incarnation | Gateway | Control/adapter | 当前运行实例和世代 |
| provider_ref | 提供方确定响应 | Control | 目录引用，管理查询脱敏 |
| content_revision/hash | Memory Entry | sidecar | 缓存验证与并发保护 |

## 一致性边界

| 事务 | 原子事实 | 外部副作用 |
|:---|:---|:---|
| TX1/TX4 | AFS 资源授权/期望；持久扫描恢复 | 不包含 mount/unmount |
| TX2 | 提供方引用或 unknown 记录 | CreateDir 在事务外 |
| TX3/TX5 | 当前版本/世代的观测及状态 | 实例通知在事务外 |
| Memory 写入 TX | Entry + Revision + Outbox | 失效推送在事务外 |

## 幂等、重试与补偿

| 步骤 | 幂等键 | 重试策略 | 补偿/恢复 |
|:---|:---|:---|:---|
| 期望变更 | resource/operation_id + version | 返回原结果 | 异载荷拒绝 |
| 提供方创建 | 稳定操作引用（能力需验证） | 先发现再重试 | 不可查询则人工恢复 |
| mount/unmount | resource/revision/instance/incarnation | 有界超时、持续扫描；错误可查询 | 以当前期望覆盖旧意图 |
| 观测回传 | 同上 + observation sequence | 重复不改变事实 | 旧世代仅审计 |
| 内容失效 | store/entry/revision | 推送 + 有界轮询 | 不丢弃脏写，落后显式可见 |

## 权限与失败

AFS 授权不等于目标 Workspace 同意接收挂载；企业、目标管理许可、共享存储环境和提供方能力都要校验。Memory Attachment 不借 AFS 团队共享自动获得读写权。凭据轮换通过新版本计划收敛，不能把普通配置 CredentialReference 假定为密钥保险库。

| 情况 | 处理 |
|:---|:---|
| 跨环境/不支持只读/缺共享后端 | 拒绝不支持的语义或保持不可就绪，不虚报能力 |
| 目标离线/sidecar 超时 | pending/degraded，保留当前期望 |
| 创建返回未知 | unknown，发现或人工关联 |
| 授权撤销但卸载失败 | revoking + 告警；管理查询明确残留风险 |
| 旧实例晚到 ready | 不计入当前就绪，不恢复已撤销授权 |

## 结果事件

AFS 的期望变化通过持久表分页扫描恢复，当前没有独立的领域事件发布器。MemoryAttachmentChanged、MemoryEntryChanged 的消息发布属于后续原生记忆目标。运行观测供查询和对账，不额外把观测事件当作授权事实。物理字节、FUSE 实现和卷生命周期归外部运行/存储提供方，Control 不代理所有 AFS 文件字节。

## AFS 当前运行契约

Control 创建外部目录超时，或 creating 领取过期时，标记 unknown，不盲目重建；资源管理者通过 ResolveDirectory 提交确切 directory_id/access_key，经提供方校验后加密保存。若已在撤销中，恢复只用于清理，不重新授权。

Gateway 通过内部服务令牌接受 Apply；调用 Control 私有计划还需要独立 X-AFS-Gateway-Credential。只有 private MountPlan 可以包含密钥，响应禁止缓存。每次 Apply 前后都核验原生实例世代；观测带 revision/sequence，旧实例不能把重建实例置为 ready。当前实例集合不完整时保持 pending；离线的未确认实例不被悄悄排除。

Docker/Kubernetes runtime controller 从私有策略允许的镜像和共享后端装配 FUSE。Agent 只接收 /mnt/afs 的挂载传播，不持有整个 /data/afs 后端；特权只属于 FUSE sidecar。sidecar 重启先清理自己挂载根下残留 FUSE，再按当前计划恢复。现有冻结的 workload target 不会因开启配置自动升级，需显式受控重建。

撤销的同库事务锁定目录并提升版本，撤销 Grant/Mount；新计划立即不含密钥。RevokeDir 只作为外部断开提示，最终必须以所有当前实例的 unmounted 观测收敛；未知创建保持 revoking。名称和别名继续保留，当前不自动复用。
