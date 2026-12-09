# Agent Call 实现规格

依据 DDD agent_call 与全局 agent_call_execution。Gateway 持有调用关系和交付，复用 AgentTask，Agent 保持 Turn FIFO。实现入口为平台内置 MCP call_agent/get_agent_result，不新增一套执行 HTTP API。

## 契约

call_agent 接收 target_workspace_id、prompt、request_key、可选 child_session_id、background、delivery_policy。目标与父 Session 同组织并具备实际 invoke 权限；Control 的 owner 或显式 InvocationGrant 决策是最终边界，跨用户执行保留原发起人与执行主体，见 workspace-call-governance 规格。request_key 在父 Session 内稳定，异载荷冲突。默认新建子 Session，显式复用校验归属、目标和活动调用槽。父上下文来自 MCP 验证，不从参数取身份。拒绝祖先 Session 环，预算限制递归。

get_agent_result 按 call_id 查固定结果。查询不消费。前台最多有界等待；后台立即返回稳定 Call ID，断线不取消。未具备持久工具结果回执的运行适配器使用 automatic/poll，不声明 consumed。

## 事务与恢复

1. 外部权限和配置读取在事务外，准备子 Session。
2. 本地事务原子创建 Call、预留 Session、Task、Task Outbox 及执行关联；重复请求不创建多余 Session。
3. Task 的既有 relay/dispatcher 派发和查询 Turn，Call 对账固定 Task/Turn 的结果。needs_input 从权威请求查询取得，不当成 Task 终态。
4. 自动交付在本地事务创建稳定 Delivery、父 Task/Outbox。以 Agent 持久接受的 Turn ID 确认 delivered，任务最终推理成功不是交付成功条件。轮询读取不影响它。
5. 嵌套调用挂在所属 Call，等待后代和关联总结执行结清；普通后续聊天不混入结果。
6. 扫描分批、按更新时间公平轮转；进程崩溃后恢复同一稳定 Task ID。暂停保持 pending，取消与晚到结果 CAS 仲裁。

## 分层

领域和值对象/状态规则在 biz/domain/agent_call；只有编排时不创建空的 service；跨会话、Task、外部查询放 biz/workflow/agent_call。DAL 行模型/SQL 仅在 dal/model、dal/repo，迁移 000017 起。MCP 入口只解析和呈现。消费侧声明 TxRunner 与窄端口，不导入生成 DTO/具体 DAL。新增普通服务协议时先 IDL 再生成 client。

## 验证

领域边界和幂等；PostgreSQL 事务回滚、并发唯一槽/请求键；真实适配器组合的前后台调用、确定 Turn 结果、重复交付/重启、nested/needs_input/权限拒绝与取消；Go 全量测试和 arch-check。测试不以“能编译”替代端到端结果。

## 当前持久契约

迁移 000017/000018 保存 Call、Execution、不可变 Result、每通知一份 Delivery 与取消意图。没有独立的动态批次表、消息总线 Call 事件或 consumed 状态。执行使用现有 Task Outbox，Call/Delivery 使用持久扫描与 CAS 恢复。

取消接受后，运行 Turn、后代或未知提交未结清时返回 settling；运行时提供只读 submissions/{task_id} 查询，不靠重放已取消命令确认结果。可信 MCP Turn 与 Execution 匹配后才关联嵌套 Call；普通无关聊天不附着旧调用。
