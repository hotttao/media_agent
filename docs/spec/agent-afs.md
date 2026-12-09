# AFS 实现规格

依据 Control afs_binding 与全局 shared_mount_reconciliation。Control 保存共享目录的业务授权、挂载期望和逐实例观测；外部 AFS 持有物理目录/FUSE，Gateway 提供可信实例绑定。复用现有服务，不把外部文件系统新建为业务服务。

## 对外能力

保留已有 Binding/Member API 的旧记录读取兼容，增加原生共享目录 create/list/revoke、业务 Grant、可用目录、Workspace Mount、观测查询及内部计划/实例执行契约。MCP share_folder/grant_access/unshare_from_all 经 Gateway 适配 Control 用例。所有普通 API 从 IDL 生成 handler/router/client；不手写生成代码。

## 资源与授权

新增目录显式名称、企业及共享环境、加密提供方凭据、创建操作 ID；旧 external_ref 不是成功创建证明。Grant 支持 user/team/workspace/project 上限；WorkspaceMount 独立校验接收方 manage 与当前 Grant，并验证同企业、相同共享后端和实际只读能力。成员加入不自动授予目标 Workspace 管理权。Team 当前成员事实从 Auth 查询，Project 授权以后复用项目查询端口，不允许任填项目 ID 绕过授权。

## 持久与副作用

期望先提交，再事务外调用提供方 CreateDir/Mount/Unmount。目录创建超时且提供方无法按操作键发现时进入 unknown，不自动重复创建；允许资源管理者以提供方确切引用恢复关联。凭据加密保存、不在用户响应/事件/日志中出现。RevokeDir 只用于协助卸载，不宣称永久删除密钥或文件。

MountObservation 绑定 mount_id、desired_revision、instance_id、incarnation；只有由 Gateway 核验的当前实例接受计划/上报观测。所有当前实例对账，不凭单个实例报告整体 ready。实际 sidecar/volume 配置通过现有 Kubernetes/Docker runtime controller 适配；源 AFS gRPC 协议作为提供方 IDL 生成客户端，业务核心不依赖 gRPC。

撤销立即拒绝新 bootstrap/内容授权，随后反复卸载至当前实例确认；失败保持 revoking/degraded。实例离线不抹除期望，实例重建按当前授权恢复。普通路径不物理删除文件。已有调用方传 observed_state 的入口不作为真实观测来源。

## 验证

名称/路径/权限规则、并发 create/mount、版本 CAS、旧世代观测拒绝、创建结果未知恢复、撤销部分失败、凭据脱敏；受权共享读写与只读阻止写入、重建挂载、多实例观测；IDL/生成客户端一致、服务及运行时架构检查。

## 当前数据与适配约束

迁移 000029 新增 afs_shared_directories、afs_directory_grants、afs_workspace_mounts、afs_mount_observations，保留旧 afs_bindings/member 表。当前以持久期望分页扫描恢复，无独立领域事件发布器。owner/name 和 workspace/mount alias 均无条件唯一，撤销后保留，未提供别名释放接口。

Project 授权预留类型但用例明确拒绝；user Grant 当前仅允许 owner 自己；team 使用 Auth 权威查询。当前不新增 Web 文件浏览或物理删除接口。Docker 已通过真实 FUSE 组合验证，Kubernetes 已验证资源装配契约，尚未在真实集群验收。

部署、配置、镜像和验收步骤见 [运行说明](../human/wiki/agent-afs-call-agent.md)。
