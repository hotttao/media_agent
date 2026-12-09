---
name: memory_reflection
description: 固定活动窗口、调度反思任务并按真实执行结果推进检查点
participants:
  - media_control
  - media_agent_gateway
  - media_agents
domains:
  - memory_store
  - schedule
  - agent_task
---

## 一句话说明

Control 为 MemoryStore 保留有界活动窗口，复用 Schedule/AgentTask 发起反思，依据 Agent 的确定执行结局推进检查点，重试不遗漏窗口。

## 触发与结果

| 项目 | 内容 |
|:---|:---|
| 触发 | 定时计划；启用/关闭反思；失败恢复 |
| 前置条件 | 原生记忆库可写、授权有效、有可访问的 Workspace 活动范围 |
| 成功结果 | 记忆写入得到持久回执且反思任务成功，检查点推进到固定 window_end |
| 失败结果 | failed/cancelled/blocked，检查点不前进，窗口可显式重试 |

## 执行时间线

```mermaid
sequenceDiagram
    participant S as Control Schedule
    participant M as Control Memory Workflow
    participant D as Control DB
    participant G as Gateway
    participant A as Agent
    S->>M: 定时触发(trigger_id, store_id)
    M->>D: TX1 固定 window + ReflectionRun + Outbox
    D-->>G: 创建反思 Task(run_id)
    G->>G: TXG Inbox + Task + 派发意图
    G->>A: 注册/接受 Turn，复用既有 FIFO
    A->>G: 查询指定窗口的活动列表和摘要
    G->>G: 按真实 Session/Workspace 权限查询活动
    G-->>A: 有界活动，不含本次及其他调度反思会话
    A->>M: REST/FUSE 原生记忆写入(expected_revision/hash)
    M->>D: TX2 Entry + Revision + 变更 Outbox
    M-->>A: 确定写入回执
    A-->>G: Task 关联 Turn 的确定终态
    G->>G: TX3 Task settled + Outbox
    G-->>M: AgentTaskSettled(run_id, task_id, turn_id)
    M->>G: 必要时查询权威结局及写入凭证
    M->>D: TX4 Inbox + Run 结局 + 成功时推进 checkpoint
```

### 步骤说明

TX1 固定开始、结束、来源 Scope 和查询策略版本，不能每次重试用“现在”扩张窗口。启动时可创建缺省 Store/Attachment 和反思计划，但必须用 Workspace 关联的稳定键幂等补齐，不能只靠创建 Workspace 当时的 best-effort 调用。

记忆内容由 Agent 显式写入；不能把 Task 成功误认为任何声称的文件都已保存。成功无新增记忆也可有效，但必须明确结果为无变更，不能用“未发现写入回执”推测无变更。活动摘要只读取被授权的确定范围；工具名兼容 list_recent_activity/get_activity_digest，不允许模型提交任意 session_id 绕过范围。

直接写入是基线。review_mode 是可选目标扩展，参考代码只证明字段存在，未证明审批执行链路：若启用，反思产出固定 ChangeProposal，Run 进入 awaiting_review，批准后复用审批 Workflow。检查点仅在所有提案已明确 applied/rejected（拒绝代表窗口已审阅）时完成；过期、未知结果、应用失败保留 blocked，不静默跳过。该模式需要独立评审，不能当作源平台已完整实现。

## 状态与不变量

reserved → dispatching → running → succeeded/failed/cancelled；可选 awaiting_review/blocked。每库最多一个开放窗口；成功的 checkpoint 单调推进且不能越过未结清窗口。保留 Store/Run 版本与 task_id/turn_id 的绑定，旧尝试的晚到结果不能完成新的重试尝试。

失败重试保留原窗口，若原 Task 仍结果未知则查询而不是新建。只有原尝试已经确认终结，显式 retry 才能创建新 attempt 和 Task；同一 attempt 永远复用同一 Task ID。并发 Store 编辑依赖 Entry CAS，不因反思身份而覆盖人工更新。

## 关键参数

| 参数 | 产生方 | 使用方 | 语义 |
|:---|:---|:---|:---|
| trigger_id | Schedule | ReflectionRun | 同次定时触发去重 |
| run_id / attempt | Control | Gateway/恢复者 | 稳定窗口与明确执行尝试 |
| window_start/end | Control | 活动查询、checkpoint | 固定有界区间 |
| activity_scope | 授权查询 | Gateway | 来源 Workspace/Session 限制 |
| task_id / turn_id | Gateway/Agent | Control | 权威完成证据 |
| expected_revision/hash | Entry 读结果 | Memory 写用例 | 并发保护 |

## 一致性边界

| 事务 | 原子事实 | 事务外行为 |
|:---|:---|:---|
| TX1 | Run、固定窗口与 Outbox | Gateway 派发 |
| TXG/TX3 | Gateway Inbox/Task/Outbox | Agent 接收、执行 |
| TX2 | 当前条目、不可变版本、变更 Outbox | FUSE 缓存失效通知 |
| TX4 | Inbox、Run 终态、checkpoint | 后续计划调度 |

多条记忆写入不自动成为一个跨 Agent 事务。失败前已确认写入保留，重试读取当前版本再判断，不回滚并发人工修改。

## 幂等、重试与补偿

| 步骤 | 幂等键 | 重试策略 | 补偿/恢复 |
|:---|:---|:---|:---|
| 窗口预留 | store/trigger_id，开放窗口唯一约束 | 返回原 Run | 不重复覆盖活动区间 |
| Task 派发 | run/attempt 固定 Task ID | 接受端幂等、GetTurn 查询 | 超时不判失败 |
| 内容写入 | 写请求键 + Entry revision | 同内容回执或冲突 | 冲突重新读取，不盲覆写 |
| 完成通知 | task/event_id + run version | Inbox + 权威查询 | 旧结果仅作审计 |
| 停用/删除 | store/version | Outbox 关闭计划并对账 | 保留审计/检查点，不物理抹除历史 |

## 权限与失败

反思使用绑定 Workspace 的受限 Actor，通过 Gateway 进入内部服务；读活动与写 Store 分别授权。Attachment 必须仍可写且 Store 未归档/停用，不能以 Schedule 仍存在继续写。完成入口不信任调用方的 success=true，必须验证 Task/Turn 关系与结局。

| 情况 | 处理 |
|:---|:---|
| CAS 冲突 | 读取当前内容，受控重试或 failed，不推进 checkpoint |
| Agent 暂停 | 保持待处理，不自动解除暂停 |
| 通知丢失/Task 超时未知 | 按确定 Task/Turn 查询恢复 |
| 权限撤销/Store 关闭 | 禁止后续写入；关闭调度，未开始任务取消，已接受执行走显式取消规则 |
| 任务取消/永久失败 | 保留窗口和已发生写入，检查点不前进 |

## 结果事件

MemoryEntryChanged 驱动缓存对账；ReflectionWindowProcessed 仅在窗口结清并推进检查点时产生，失败通过 Run 查询显示；检查点是 MemoryStore 的业务事实，不归 Schedule 或浏览器维护。
