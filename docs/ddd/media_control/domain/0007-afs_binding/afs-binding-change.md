# AFS Binding 变更记录

## 2026-08-22：绑定与成员投影

- 新增 Workspace-owned AFS Binding 和成员状态投影。
- Reconcile 只更新 observed state；真实 AFS API 调用由外部 adapter 负责，本切片不修改 AFS controller/sidecar。

## 2026-12-06 核心机制迁移目标（待 review）

AFS Binding 的目标模型从配置/成员列表扩展为共享目录、业务授权、Workspace 挂载期望和逐实例观测。成员不直接等于挂载；外部创建、撤销和卸载通过 Outbox/对账恢复，数据库更新不再被解释成物理完成。提供方 RevokeDir 不保证密钥永久失效，删除不默认删除物理文件。 本次仅更新设计，未执行代码或数据迁移。

## 2026-12-09：原生共享与实际运行对账

新增原生共享扩展、Grant、WorkspaceMount 和世代观测表；保留旧 CRUD 兼容，不采信其调用方状态作为原生运行证据。Control Workflow 协调外部 AFS 与 Gateway 当前实例；Kubernetes/Docker 装配独立 FUSE sidecar。创建 unknown 不重试创建，支持确切提供方引用恢复。名称和别名继续保留，Project 授权明确拒绝，等待权威项目准入能力。

## 2026-12-09：跨用户授权与 Workspace 退出联动

委派会话保留原始来源与授权版本，运行凭据持续复核；AFS 新期望与 Workspace 生命周期串行，退出时撤销 owned/receiving 挂载，保留墓碑供内部清理读取。权威计算退出完成后才排除旧实例，临时失联不作为删除证据。
