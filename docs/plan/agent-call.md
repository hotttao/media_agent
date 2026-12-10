# Agent Call 落地计划

依据 [规格](../spec/agent-call.md)。

- [x] P1：领域状态、迁移和 DAL；并发幂等、活动子 Session 槽和嵌套事务回滚。
- [x] P2：Call/Session/Task/Outbox 原子受理、现有 owner 权限及 MCP 创建/查询/取消。
- [x] P3：固定 Turn 结果、needs_input、嵌套总结、每通知持久交付及崩溃恢复。
- [x] P4：worker/MCP 装配，真实 HTTPRuntime 适配组合测试，格式、Go 全量测试、race、vet 和架构检查。

P1 → P2 → P3 → P4。本阶段实现和适配器验收完成，尚未在用户现有服务栈做真实模型推理发布验收。

## 验收证据（2026-12-09）

- 专用 PostgreSQL 执行 000017/000018；请求键/活动槽唯一、CAS、外层事务回滚不会残留 Task。
- TestPostgresInvocationAtomicityNestedSummaryAndDeliveryRecovery：嵌套 Call 关联到确定总结 Turn，重启扫描不重复父输入。
- TestHTTPMCPNeedsInputPauseRecoveryAndQueuedCancel：MCP + HTTPRuntime + PostgreSQL；needs_input 分版本、暂停 423 后原 Task 恢复、排队取消、运行取消未确认保持 settling，权威 interrupt 结局后才 cancelled。
- Call/Task dispatcher 的 race 检查通过；Control/Gateway/runtime controller 全量 Go 测试、vet 和架构检查通过。
- Python Runtime 全量测试 127 通过、12 跳过；ruff、mypy（151 文件）、14 项 import 契约与 vulture 通过。跳过项需专用外部依赖，不冒充已执行。

前台默认 poll、后台默认 automatic；读取不声明 consumed，没有持久 tool_result 回执。当前已在后续 [调用治理计划](workspace-call-governance.md)补齐同组织跨用户 invoke 与 Workspace 退出联动；Project/Teamwork 仍不在本阶段。实际模型联合验证与生产部署见 [运行说明](../human/wiki/agent-afs-call-agent.md)。

## 后续补全（2026-12-10）

[三项补全计划](afs-call-completion.md) 已实现 foreground_with_receipt、持久 tool_result 证据和 consumed/自动回退仲裁。有可信父 Turn 的前台默认采用该模式；普通结果查询仍保持 peek。上述前台默认 poll/无回执仅描述原批次实现。完整 Teamwork Run/SessionLink 尚未开发。
