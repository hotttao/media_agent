---
name: afs_binding
description: 共享目录的业务授权、Workspace 挂载选择与外部状态投影
dependencies:
  - workspace
related_workflow:
  - project_share_and_result_consumption
  - shared_mount_reconciliation
  - teamwork_project_lifecycle
---

## 一句话职责

AFS Binding 拥有共享目录的业务归属、授权和挂载期望；外部 AFS 拥有目录凭据校验、文件字节与 FUSE I/O。

## 边界

### 做什么
- 管理 Workspace-owned 共享目录、名称、权限上限、显式 Workspace 挂载和状态观测。
- 通过应用 Workflow 创建/复用外部目录、调度挂载/卸载并恢复漂移。
- 区分共享撤销、成员访问撤销、运行挂载卸载和物理文件删除。

### 不做什么
- 不复制 AFS 内部文件/目录树或修改第三方 AFS 代码。
- 不把调用成功、发送 Unmount 或删除平台行解释成字节已删除/凭据已永久失效。
- 不把共享目录、Workspace 的 /workspace 私有运行目录、Memory Store 混为一物。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 既有绑定 | 配置/列表/删除/成员/对账入口 | 现有 AfsBindingService；仅兼容旧外部绑定，不作为原生观测来源 |
| 分享 | 按 owner Workspace/name 幂等创建或恢复外部目录 | AfsSharingService.ShareDirectory；platform__share_folder |
| 授权 | 管理 user/team/workspace/project 的范围上限；Project 查询当前权威 roster | AfsSharingService.PutGrant |
| 挂载 | 明确目标 Workspace、别名、有效读写权限 | AfsSharingService.MountDirectory；platform__grant_access |
| 可用列表 | 按当前身份、团队和 Workspace 计算可挂载资源 | AfsSharingService.ListAvailable |
| 撤销/恢复 | 标记访问失效、卸载、创建未知恢复与后台对账 | RevokeDirectory / ResolveDirectory；内部 Plan / Gateway Apply |
| 文件浏览 | Agent 在 /mnt/afs/{name} 读写 | 外部 FUSE；本阶段不新增 Web 文件浏览 API |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| AFSBinding / SharedDirectory | 业务名称、外部目录引用、DirectoryGrant | 一份共享的治理 | 未撤销的 owner/name 唯一；外部凭据不作为用户授权 |
| WorkspaceMount | Binding/目标 Workspace、alias、access、revision | 一项挂载期望 | 权限不超当前 Grant；未 released 的 Workspace/alias 唯一；AliasSlot epoch 单调，不可越界 |

DirectoryGrant 是授权，WorkspaceMount 是资源使用选择，MountObservation 是读模型，不能互相替代。旧 afs_binding_members 的 user/team 不等于 target_workspace_id，不能直接当作 Mount。

- 同一共享目录只能在确认具有共享后端/环境兼容性的 Workspace 间挂载；同样的本地路径字符串不证明是同一存储。
- 有效写权限为外部目录能力、业务 Grant、WorkspaceMount、当前用户/Actor 授权的交集。public/invoke 权限不能授权把目录挂进他人的 Workspace。
- 同名重试恢复同一个外部资源；创建意图先入库，外部操作事务外执行。若提供方无幂等创建/查询标签，结果不明确进入 provisioning_unknown，先发现/核对，不能每次重试再创建目录。
- 业务生命周期 active/revoking/revoked 与实际 mounted/unmount_pending/unknown 分开。先拒绝新授权/启动清单，再卸载；记录各实例结果。
- 原 AFS RevokeDir 路径用于会话卸载，不能由此承诺密钥永久失效或文件物理删除。强撤销必须由提供方能力与实际验收证明；能力不足时显示未收敛，不返回“所有访问已撤回”。

## 数据模型

迁移 `000029_afs_sharing` 保留既有 `afs_bindings` 和 `afs_binding_members`。原生扩展放在独立表，不推断旧 external_ref 是外部创建成功证据，也不重编码旧记录 ID。各 ID 使用 text 保存 UUID 字符串。

| 表 | 核心字段 | 约束与语义 |
|:---|:---|:---|
| afs_shared_directories | binding_id、owner_workspace_id、organization_id、environment_id、name、provider_directory_id、permission、operation_id、state、credential_ciphertext、key_version、version、error_code | binding_id 引用旧绑定且 RESTRICT 删除；未 revoked 的 owner/name 唯一；operation_id 唯一 |
| afs_directory_grants | id、binding_id、subject_type/subject_id、access、status、revision | binding/subject_type/subject_id 唯一 |
| afs_workspace_mounts | id、binding_id、workspace_id、name、grant_id、access、state、revision | 迁移 000032 改为 state!=released 时 workspace/name 唯一；含 alias_epoch |
| afs_mount_observations | mount_id、instance_id、incarnation_id、desired_revision、sequence、state、error_code、observed_at | mount/instance/incarnation 主键；拒绝旧 alias_epoch/revision/sequence |

原生目录 state 为 pending/creating/unknown/active/revoking/revoked/error。挂载 state 为 active/revoked/released；观测为 mounted/unmounted/error/unknown，管理读模型另有 pending。共享名和挂载别名仅允许 ASCII 字母、数字、下划线、短横线，首位必须字母或数字，最长 64。

迁移 000032 增加 afs_alias_slots(workspace_id,name,epoch,mount_id)。撤销升高 epoch，所有当前可信实例确认该 epoch 的实际卸载后进入 released 并清空槽内 mount_id；新 Mount 使用新 ID 和更高 epoch。审计行保留。目录在全部卸载后 revoked，同名 Share 可创建新资源，稳定 request_key 的 operation_id 加入上一代 binding ID。

运行端使用自有 `idl/runtime/afs_managed.proto`，不改第三方协议。managed adapter 在独立 journal 先 fsync epoch/revision，再串行执行原 RPC；旧命令在原子屏障内拒绝。命令绑定 resource UID 与 boot ID。调用方取消不解除尚在执行的原生操作；结果未知会封锁后续变更，直到 sidecar/provider 一起重启。journal 只挂入 sidecar，Agent 文件目录不可改 alias；重启保留 journal，原生实例重建依赖新 UID 隔离旧请求。

Grant(project) 经 teamwork_project Workflow 验证项目管理权、同组织、active Project/roster 和接收 owner 许可；不直接从 AFS domain 导入 teamwork domain。user 授权当前仅接受 owner 自己；team 的当前成员与组织由 Auth 查询。Workspace 挂载仍要求目标管理权，同组织、同共享环境，不因团队成员身份自动获得目标管理权。

## 事件与恢复机制

SharedDirectoryDesiredChanged、WorkspaceMountDesiredChanged 描述授权/期望的业务事实；当前以持久期望表和后台分页扫描恢复，不发布独立消息总线 Outbox 事件。事务先提交期望，再在事务外执行创建、挂载、卸载。观测不能授予权限，用户不能直接提交原生 observed_state。

## 能力详细说明

share/grant/mount/revoke 涉及外部副作用，见 [共享挂载对账](../../../workflow/0015-shared-mount-reconciliation/shared_mount_reconciliation.md)。查询列表无需新 Workflow。AFS 文件读写、缓存一致性、卷访问模式归外部提供方；平台先验证环境能力，不用数据库授权替代 FUSE 的实际只读限制。

## 关联关系

依赖 Workspace/Runtime Environment 的可信引用与 resource_access；Teamwork 只通过应用 Workflow 请求目录和挂载，不直接写 AFS 表。第三方 AFS/runner 是外部上下文。

## Workspace 生命周期联动

新 Share/Grant/Mount 在事务内锁定 involved Workspace，并要求 running；删除/暂停关闭新计划凭据。内部 CleanupWorkspace 撤销 owned shares 和 receiving mounts，保留逐实例卸载证据，墓碑读端口仅用于清理。已确认的 Workspace deleted 表示计算退出屏障完成，可用于排除旧运行集合；临时失联不等于删除。

### 内核卸载屏障

managed FUSE 同时验证提供方 inventory 与 `/proc/self/mountinfo`。提供方已移除记录但内核仍挂载时，不确认 released、不向残留挂载叠加新 mount；持续不收敛或原生变更结果未知会封锁后续变更并要求 sidecar/provider 一起重启。运行端自动重启保留 journal、清理所有残留挂载层后，再用原 epoch/revision 重试确认，旧提供方先退出，避免异步旧操作越过新代次。其他仍有效的挂载由持续对账恢复。
