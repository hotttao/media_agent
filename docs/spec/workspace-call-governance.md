# Workspace 调用治理与退出规格

范围：Workspace 生命周期与 AFS/Call 联动、跨用户 invoke。已有冻结 target 的 AFS 升级不在范围。

Control 在 workspace Domain 增加 InvocationGrant、生命周期期望/观测；生成管理与私有决策 API，使用 workspace_governance Workflow 协调 AFS 和 Gateway。Gateway 保存原始发起人/root Workspace、执行主体及 grant/revision；Session 的所有运行凭据读取验证委派，MCP 保留原始来源。子 Task 以执行身份持有，父 Delivery 仍以父身份受理，不能混淆。

Control 的退出扫描按页读 Workspace：显式删除进入 deleting；权威 owner membership denied 进入 access_suspended，鉴权错误只重试。清理在事务外，AFS 持久撤销 owned shares 和 receiving mounts；Gateway 内部命令持久取消涉及 Workspace 的 Call。全部确认前不将 Workspace 标 deleted，旧目录/挂载/会话引用保留。确认 AFS/Call 清理后通过 Gateway 回收计算实例，再置 deleted。Docker 保留退出 state 墓碑以拒绝旧 Ensure；Kubernetes 保留 retired CR/零副本 StatefulSet 并等待 Pod 消失。数据卷及共享字节不物理删除。

参考：agent-platform services/workspace-lifecycle.ts、services/afs-shares.ts、services/db/workspaces.ts 的 resolveWorkspaceBySlug 及 mcp/tools/agent.ts。保留公开调用语义，改用显式组织内 invoke Grant，不用泛化 read 权限。

## 实际代码与持久契约

- Control 迁移 000030：workspace_invocation_grants；Workspace lifecycle 状态与内部错误标记。领域/仓储在 workspace，跨域协调在 biz/workflow/workspace_governance。
- Gateway 迁移 000019：Call 与 Session 保存 initiator、root caller、execution user、grant/revision；000020：workspace_call_fences；000021：Task.submission_started，历史有尝试的任务保守回填。
- 管理/私有决策 IDL：idl/media_control/workspace_governance.proto；内部清理/回收：idl/media_agent_gateway/workspace_lifecycle.proto；Docker 原生回收扩展 idl/media_runtime_controller/container_workload.proto。生成客户端只在 shared/client 使用。
- deleting 等待 Call/AFS；retiring 持久标记前置清理已完成，随后只恢复计算退出；deleted 是完成墓碑。access_suspended 只清理授权/Call/AFS，暂无自动恢复。
- AFS 新建、授权与挂载事务锁定 Workspace；Gateway 受理与 quiesce 通过排序 Workspace fence 锁串行。外部凭据/实例查询均在数据库事务之外。

调用者不能直接访问执行主体拥有的 Session/Task；父交付归父身份。外部 delegate 不能借原发起人的隐式 owner 权限调用其私有 Agent，进一步委派要求显式 grant。已交付结果不追溯收回。资源密钥、个人模型凭据不返回给发起用户。

参照源实现，但不复制其 best-effort 清理后删行行为；未知取消/未知 AFS 创建仍阻止完成，计算退出保留防重建墓碑和物理数据。

AFS 未启用时，若存在原生目录/挂载记录，退出流程保持待清理而不跳过；只有确认没有 AFS 资源的 Workspace 才可通过该屏障。
