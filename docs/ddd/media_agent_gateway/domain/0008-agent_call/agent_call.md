---
name: agent_call
description: Agent 跨会话委派、确定结果与结果交付
dependencies:
  - agent_session
  - agent_task
related_workflow:
  - project_share_and_result_consumption
  - agent_call_execution
---

## 一句话职责

Agent Call 拥有父 Session 到子执行的委派关系、不可变结果版本和交付状态；复用 AgentTask，不接管 Agent 的 Turn FIFO。

## 边界与能力

| 能力 | 入口与规则 |
|:---|:---|
| 创建委派 | MCP `platform__call_agent`；稳定 request_key，默认新建子 Session，显式复用须校验活动槽 |
| 查询结果 | `platform__get_agent_result`；按 call_id 查询，兼容 child_session_id 仅在唯一定位时允许；读取不消费 |
| 取消 | `platform__cancel_agent_call`；持久取消意图，向后代传播，等待确定执行结局 |
| 结算 | 后台扫描固定 Task/Turn；needs_input 通知与 final 结果分版本保存 |
| 交付 | automatic 创建父 AgentTask；foreground_with_receipt 根据持久工具回执仲裁；poll 仅保存结果 |

调用来源只取已验证的 Workspace、用户、Session 和 Turn。目标与调用方同组织；跨用户使用 Control 的显式 InvocationGrant，并保留发起人与目标执行主体。Project 准入仍属于后续能力，公开可读不能代替 invoke。不复制 Turn、Message 或 Event Store，不把子 Session 最新消息当作本次结果。

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界与不变量 |
|:---|:---|:---|
| AgentCall | Execution、Result 通知 | 父 Session/request_key 同载荷幂等、异载荷冲突；结果 revision 单调，final 后不重开 |
| ResultDelivery | 一项固定结果、预留父 Task ID、接收凭证 | UNIQUE(call_id,result_revision,kind)；重试复用相同父 Task ID |

CallResult 是不可变实体，以 call_id/revision 标识；保存固定 Turn、消息引用及有界摘要。交付每次固定一项结果，不引入动态合并批次。有可信父 Turn 的前台默认 foreground_with_receipt；无 Turn 的兼容调用默认 poll，后台默认 automatic。前台等待有界，断线不取消；普通 get_agent_result 保持 peek。ForegroundClaim 与 Call/Task 同事务创建，以 waiting/offered/closed 管理预留；offer 固定 token 和 result revision，只有 Runtime 已提交工具结果的凭据可以将 Delivery 变为 consumed。

执行状态为 `reserved -> running -> waiting_input / waiting_descendants / settling -> completed / failed / cancelled`。waiting_input 在原执行得到授权回答后继续；waiting_descendants 要等待后代及其结果触发的总结 Task 结清。取消是 cancel_requested 意图；已提交 Turn 尚在运行、提交结果未知或后代未结清时保持 settling，不能仅因 Task 被标 cancelled 就宣布执行停止。已提交 final 不被晚到消息覆盖。

交付状态为 `pending -> submitted -> delivered | dropped`，或 `pending -> consumed`。consumed 必须匹配指定 token/Call/revision/父 Session/Turn 的 Runtime 事件 ID/sequence，不能由 HTTP 返回、GET 或普通 assistant 文本触发。submitted 表示父 Task 意图已提交；delivered 必须有 Agent 持久接受的 Turn ID，不要求该 Turn 完成。父 Session 删除/失效或所属调用正在取消时可 dropped；暂停不丢弃，恢复后使用原父 Task 重试。

- 同一子 Session 同时至多一个活动 Call，由部分唯一索引和事务受理锁共同保证。
- 拒绝自调用和祖先 Session 环；默认调用深度上限 8、每父 Session 调用数上限 50。
- 嵌套关联由可信来源 Turn 精确匹配所属 Execution；普通用户后续 Turn 不挂到旧 Call。
- 新 Call、子 Session、初始 Task、Task Outbox、Execution 在同库事务内原子提交；远程鉴权及配置准备在事务外。

## 持久化模型

迁移 `000017_agent_calls`、`000018_agent_call_cancellation` 位于 Gateway schema。ID 使用 text 保存现有 UUID 字符串，不跨服务建外键。

| 表 | 核心字段 | 约束 |
|:---|:---|:---|
| agent_calls | owner/organization/caller_workspace、parent_session/parent_call、target_workspace/child_session、initial_task、request_key/hash、delivery_policy、phase、cancel_requested、result_revision、version、result_json/error_code | UNIQUE(parent_session_id,request_key)；initial_task 唯一；活动 child_session 唯一 |
| agent_call_executions | call_id、sequence、task_id、role、cause_key、turn_id | 主键 call/sequence；task 唯一；call/role/cause_key 唯一 |
| agent_call_results | call_id、revision、kind、turn_id、request_id、content_json | 主键 call/revision；call/kind/request_id 唯一；final 不可变 |
| agent_call_deliveries | id、call_id、parent_session、parent_task、kind、result_revision、status、receipt_json、version、error_code | parent_task 唯一；call/revision/kind 唯一；关联已持久结果 |

role 为 initial、descendant_continuation、user_reply；cause_key 是稳定来源，防重复总结。仓储必须加入消费侧已有事务，更新使用期望 version/CAS。无远程操作持有数据库事务。

## 领域事实与恢复

CallRequested、ResultReady、DeliverySettled 是调用状态对应的业务事实；当前通过持久表扫描与 CAS 协调，不宣称已实现额外消息总线事件。执行派发仍使用既有 AgentTask Outbox。扫描失败可重做：稳定 Task ID、Agent 的提交幂等键及确定 Turn 查询共同防止重复父输入。

结果获取只读取所属执行的消息分页；needs_input 来自权威 Request 查询并以 request_id 去重。取消后对结果未知的提交只按幂等键查询；不能靠重放已取消命令来发现结果。

## 关联关系

跨域事务、取消、结算与交付见 [调用工作流](../../../workflow/0011-agent-call-execution/agent_call_execution.md)。领域模型位于 `biz/domain/agent_call`，仓储位于 `biz/dal/repo/agent_call`，跨域与外部查询位于 `biz/workflow/agent_call`。不为只有编排的能力创建空 service。AFS 与本领域独立；调用成功不证明共享挂载成功。

## 委派身份

调用保存原始 initiator 与 root caller Workspace、目标 execution_user_id 和 invocation grant/revision。父结果归父 Session 的 owner；子 Task/Session 归目标执行身份。Session 记录委派来源，运行凭据及 MCP 调用前重新验证原 grant；撤销后不发新凭据、不允许新的嵌套调用。原始发起人不能通过普通 Session API 读取目标私有历史；复用子 Session 必须匹配原委派来源。

Workspace 退出或调用授权被撤销时持久取消涉及 Call，沿既有取消链等待确定结局，父 Workspace 不再有效时丢弃自动交付。

外部 Agent 不能借原始发起人的隐式 owner 决策调用其其他私有 Agent，进一步跨主体委派需要显式授权。Workspace 退出的本地 fence 与 Call 受理共用排序事务锁，阻止旧远程授权在删除屏障之后提交新 Call。

## 前台恢复与自动回退

迁移 000022 增加 agent_call_foreground_claims(call_id 主键、parent_turn_id、receipt_id 唯一、state、result_revision、version)，并扩展 policy/status CHECK。waiting/offered 不按时钟自动过期：Runtime 查询 pending 时保留；查询错误/404 不构成未消费证据；受锁确认 parent Turn 终态且无回执才转自动 Task。返回 running 且没有提供结果时可关闭 waiting claim，让后续结果自动交付。offer 与 fallback 共用父 Session admission 锁和 claim/Delivery CAS，避免查询与落库间隙产生双交付。后续 final 与已消费的 needs_input 使用不同结果 revision。

回执记录在 Runtime 已有 UniversalEvent 内，与对应 Message 同事务提交，Gateway 仅保存其证明，不复制 Event Store。组合时序见 [Workflow 0017](../../../workflow/0017-project-share-and-result-consumption/project_share_and_result_consumption.md)。
