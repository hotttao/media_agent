# Teamwork 完整落地计划

依据 [规格](../spec/teamwork-projects.md)。目标为完整 Teamwork，不缩减成已有 Project Grant 或元数据 CRUD。

- [x] P1 Control 治理：CAS 编辑、受权候选分页、当前内部项目上下文、Project Outbox 及创建幂等。
- [x] P2 资源生命周期：专属共享意图与后台 Saga、独立成员挂载同意、degraded/unknown 恢复、移除/删除退出屏障。
- [x] P3 Gateway 运行：Run/SessionLink、协调会话/注册/聊天、独立 Project Inbox/准入投影。
- [x] P4 Agent Call 接入：可信 Session→Run 上下文、当前名单与独立 invoke 校验、子 Session Link 原子落库、只读时间线/结果投影。
- [x] P5 产品与 SDK：平台管理页、协调聊天/时间线、Go SDK 生成客户端适配及公共封装。
- [x] P6 完整验收：真实 PostgreSQL/HTTP/Runtime/FUSE 组合、权限和退出/重启/并发、必要真实模型 E2E、Go/Python/UI/SDK 与架构检查、能力逐项审计。

依赖：P1→P2/P3；P3→P4；公开协议稳定后 P5；P2/P4/P5→P6。已有 Topology、普通调用、普通共享和三个已完成机制的回归检查必须保留。未知外部结果保留原资源意图，不能删行重建或省略真实接收证据。

P1 证据：`TestProjectGrantUsesConsentingCurrentRosterAndRevokesOnRemoval/governance_CAS_candidates_context_and_atomic_Outbox` 使用隔离 PostgreSQL、真实 Hertz route 和生成客户端；8 个并发同键创建返回同一 Project，异载荷与旧版本冲突，跨组织/无 invoke 候选过滤、内部上下文鉴权、Outbox 失败整体回滚。已通过 race；Control Go 测试、vet、arch-check 与 OpenAPI 生成通过。Project Outbox 消费端属于 P3，整体目标尚未完成。

P2 证据：同一实际 PostgreSQL/生成 HTTP client 组合覆盖专属 share、名单确认不伪造挂载同意、跨 owner 不能代签、撤销同意即时关闭 Plan、释放后新 Mount、worker 重建恢复、删除前后本地受理 fence；提供方 unknown 不重新分配，显式发现后结清删除。物理 FUSE 联合验证仍在 P6。

P3 证据：Gateway `TestPostgresRunSessionsChatAndProjectEvents` 通过 race，验证并发 Run 创建无 orphan Session、来源/Workspace 拒绝、协调输入与 Task/Outbox 原子回滚、重复/乱序事件、相同 event ID 不可篡改、未提交输入取消而已提交输入保留。Control→生成客户端→Gateway→Inbox 的真实双数据库组合模拟丢失投递确认并收敛到最新版本。Project Call Scope/派发前检查属于 P4，UI/SDK 属于 P5，整体目标仍未完成。

P4 证据：`TestPostgresTrustedProjectCallsAndSubmissionFence` 用真实 Gateway PostgreSQL/Task Dispatcher 验证原生 Task 来源、普通 Turn 不继承项目、独立 invoke 拒绝、Call/子会话 Link 原子回滚、资源未 ready 可恢复、成员移除终止未提交调用、删除保留已提交 Call 与结果 continuation。远程准入读取与 Run 关闭并发时，关闭不受 RPC 事务锁阻塞，最终 fence 取消旧快照任务；MCP 工具测试拒绝调用方传入 project_id 与跨 Turn 来源。Gateway 全包 race/PG 回归和 arch-check 通过。

P5 开发中：平台页面、共享会话 Runtime 适配、委派结果与 Go SDK 已实现；UI 5 项适配/组件测试、类型、依赖检查、构建和 SDK HTTP/race 通过，真实浏览器验收仍在执行。不得据此关闭 P5/P6。

P6 进行中：实际 Docker/native FUSE 与 Project Saga/PostgreSQL 联合证明缺许可不可读、双方 RW 字节交换、撤销许可与删除退出屏障、worker 重建、其他目录保留；原有 alias epoch/sidecar 重启回归通过。Control/Gateway 新镜像已本地部署并完成迁移，数据库与旧配置私有备份。真实模型/浏览器及最终全量检查仍待完成。

最终验收见 [审查记录](../review/teamwork-projects.md)。真实个人 Codex 完成可信项目上下文、成员委派、自动 Session Link、原 Call 恢复与结果自动回投；公开 SDK/浏览器验证关闭与删除后的历史保留。UI 58 测试、Python PostgreSQL 140 + RabbitMQ 2、相关 Go/race/vet/arch-check 均通过。历史记录中的“开发中/进行中”描述保留为过程证据，当前 P1—P6 已完成；Memory/Builder、Web 文件浏览与真实 Kubernetes 集群验收不在本次完成声明内。
