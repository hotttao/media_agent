---
name: agent_task
description: 异步 Agent 执行请求及其可重试状态
dependencies:
    - agent_session
related_workflow:
    - agent_schedule_execution
    - agent_task_dispatch
    - batch_run_dispatch
---

## 一句话职责

Agent Task 负责一次异步 Agent 执行请求的持久化、调度、取消和最终结果。

## 边界

### 做什么
- 按幂等键创建 Agent Task。
- 通过 Outbox/River 分发和重试任务。
- 记录取消、完成与失败结果。

### 不做什么
- 不拥有 Schedule 时间规则。
- River Job 不是 Agent Task 的事实源。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 创建任务 | 持久化异步 Agent 请求 | `AgentTaskService.Create` |
| 查询任务 | 返回任务状态与结果引用 | `Get/List` |
| 取消任务 | 阻止未开始任务或请求运行时停止 | `Cancel` |
| 执行任务 | Worker 领取并推进状态 | `DispatchAgentTask` |

## 数据模型

### `agent_tasks`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text PK | Agent Task ID |
| workspace_id | text | 执行所在 Workspace |
| requested_by | text | 被代表的用户 ID |
| session_id | text nullable | 关联 Agent Session |
| source | text | schedule/batch/manual 等任务来源 |
| source_resource_id | text | 来源业务记录 ID |
| idempotency_key | text | 来源内幂等键 |
| input | jsonb | 不含凭据的执行输入快照 |
| status | text | queued/running/waiting_turn/retry_wait/completed/failed/cancelled |
| attempt | integer | 当前执行次数 |
| turn_id | text nullable | Agent 接受任务后关联的唯一 Turn |
| result_ref | jsonb nullable | 结果资源引用 |
| error_code | text nullable | 稳定错误码 |
| error_message | text nullable | 脱敏错误说明 |
| created_at | timestamptz | 创建时间 |
| started_at | timestamptz nullable | 首次开始时间 |
| finished_at | timestamptz nullable | 终态时间 |
| updated_at | timestamptz | 最近状态更新时间 |

状态机：`queued -> running -> waiting_turn -> completed | failed | cancelled`；瞬时投递失败可由 `running -> retry_wait -> running`。终态不可互相覆盖，晚到 Turn 结果不得改写终态。

### UUID 生成规则

`agent_task_id = UUID v4`；River payload 只保存 action 与 task ID。

## 能力详细说明

### DispatchAgentTask

1. 原子领取 queued/retry_wait Task，递增 attempt；重复领取返回当前状态。
2. 事务外使用 `task_id` 作为幂等键向 Agent 提交 Turn；Agent 决定立即执行或进入持久化 FIFO。
3. Agent 接受后保存唯一 `turn_id` 并进入 waiting_turn，不占用数据库事务等待执行。
4. 有界 Reconciler 通过 Agent GetTurn 权威查询按 task ID 与 turn ID 幂等收敛；重复查询和晚到结果不覆盖终态。

## 核心机制的任务接入（目标扩展）

Agent Call 的子执行、父结果输入、Builder 决定续接及 Reflection 复用本 Domain，不另建业务执行队列。AgentTaskSettled 目标事件与 Task 终态及结果引用同事务进入 Outbox，由 Call/Reflection Workflow 幂等消费；Session Event Bus 仅作提示。

Task 的 source/source_resource_id 关联业务来源，不能接受普通调用方伪造可信结果来源。call dispatch、result batch、proposal decision、reflection window 各使用稳定来源键；超时先查该键的 Task/Agent 接收凭证，不生成新任务重跑模型。

支持带 provenance 的接收协议后，已作为 tool_result 接受的 Call Result 可使交付 Task 以对应 receipt 结束，不再要求另起 Turn。该协议尚未实现；不能把现有 dispatcher 只接受 turn_id 的行为描述成已经支持上述回执。

## 远程提交意图

submission_started 记录派发是否跨过 SubmitTurn 边界，在发送前以 running 状态 CAS 持久写入；attempt 仅表示 worker 领取尝试。未跨提交边界的取消无需查询不存在的 Turn；已跨边界但结果未知时只按原幂等键查询。历史已有 attempt 的任务保守迁移为 started，不能推断其从未提交。
