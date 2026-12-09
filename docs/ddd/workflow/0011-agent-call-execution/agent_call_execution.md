---
name: agent_call_execution
description: 可靠委派子执行并将确定结果交回原父 Session
participants:
  - media_agent_gateway
  - media_control
  - media_agents
domains:
  - agent_call
  - agent_task
  - agent_session
  - runtime_session
---

## 一句话说明

Gateway 从已验证的 MCP 来源建立 Call，复用 Task/Outbox 执行子 Turn，固定确定结果，再按交付策略把结果作为可恢复输入交回原父 Session。

## 触发与结果

触发入口是 call_agent、取消、结果查询和后台扫描。前提是可信父 Session/Turn、现有 owner 权限、组织边界和预算；成功受理返回稳定 Call/Session/Task ID。前台最多等待 25 秒，等待结束或断线不影响持久调用。

## 执行时间线

```mermaid
sequenceDiagram
    participant P as 父 Agent/MCP
    participant G as Gateway Call Workflow
    participant C as Control
    participant D as Gateway DB
    participant W as Task Dispatcher
    participant A as 子 Agent
    P->>G: call_agent(target,prompt,request_key)
    G->>C: 事务外查询 owner 授权与运行配置
    C-->>G: 可信目标与执行配置
    G->>D: TX1 Call+子Session+Task+Outbox+Execution
    G-->>P: 稳定调用引用；有界等待或立即返回
    W->>A: 事务外 Register/Submit(task_id 幂等键)
    A->>A: 持久接受并加入自身 FIFO
    A-->>W: Turn ID
    W->>D: TX2 保存 Task 对应 Turn
    A->>A: 持久消息、Request 与 Turn 结局
    G->>A: 查询固定 Turn/Request/消息分页
    G->>D: TX3 CAS Result+Call 状态
    G->>D: TX4 Delivery+固定父Task+Outbox+总结Execution
    W->>P: 事务外 Submit(固定父Task ID)
    P->>P: 持久去重与 FIFO 接受
    P-->>W: 持久 Turn 接收凭证
    G->>D: TX5 Delivery CAS delivered
```

### 事务与执行关联

TX1 以父 Session/request_key 去重，异载荷冲突，不额外创建 Session。复用子 Session 还需要活动调用槽。鉴权、配置读取与 runtime 调用都不在事务中。Task service 的事务必须加入外层事务，避免 Task 先提交但 Call 回滚。

Agent 的 FIFO 是唯一 Turn 执行顺序。Gateway 不持有另一把跨进程 Turn 锁。Task 提交超时后继续用相同幂等键；暂停返回 423，不当作确定失败。后台恢复缺失队列投递、超时提交和已接受但未记录的 Turn。

若子 Agent 继续调用后代，关联来自其可信 Turn 与所属 Execution 的匹配；后代结果触发的父 Task 同事务登记为 descendant_continuation。原始 Turn 完成并不等于整个 Call 完成：还要等待后代、交付以及总结执行终态。无关的普通后续聊天不参与 Call 结算。

### 结果与交付

结果按所属 Task 的固定 Turn 查询，消息分页只能包含该 Turn；摘要最大 16 KiB，截断保持 UTF-8。needs_input 从当前 Request 查询，按 request_id 生成独立不可变通知，Call 保持 waiting_input；授权用户在原运行时回答后继续。不由父工具冒充回答者。

poll 只保存和查询结果。automatic 每项通知预留唯一父 Task ID；TX4 原子保存父 Task/Outbox 与所属调用的续接关联，重试不新增输入。读取结果不消费。当前没有持久 tool_result 回执，因此没有 consumed 或前台读取抢占自动交付的语义。

Agent 持久接受输入即 delivered；后续推理失败不倒退交付。父暂停保持 pending/submitted，恢复后提交同一 Task。父 Session 删除/失效、或其调用已进入取消，交付可 dropped，不再启动总结 Turn。

### 取消、超时与晚到结果

取消先持久 cancel_requested，并向后代传播；取消未提交 Task，运行中 Turn 使用既有 interrupt。已有 Turn 若仍 queued/running，或 Task 曾尝试提交但查不到确定接受结果，保持 settling。使用只读 submissions/{task_id} 查询找回未知 Turn，不重放已取消命令。Task 标记 cancelled 不是执行已停止的证据。

扫描读取权威结局后才生成 cancelled final；已提交 final 不被取消覆盖。Call/Delivery 使用 CAS，旧扫描或重复回执不能重开终态。同库事务与稳定来源键保证恢复，不依赖进程内等待对象或 SSE 连接。

## 幂等与故障处理

| 边界 | 稳定键/证据 | 故障处理 |
|:---|:---|:---|
| Call 受理 | parent_session/request_key + payload hash | 同载荷返回原调用，异载荷冲突 |
| Task 提交 | Task ID | 超时查询/同键恢复；取消未知时只查询 |
| needs_input | call/kind/request_id | 重复扫描不重复通知 |
| 结果交付 | call/revision/kind 与固定 parent_task_id | 崩溃后复用原输入；Turn ID 为接收凭证 |
| 嵌套总结 | call/role/cause_key | 同一结果只关联一次总结 |
| 扫描 | 持久状态、更新时间公平轮转、有界调用超时 | 单项故障不阻塞所有调用 |

## 授权与代码映射

MCP caller 的 User/Workspace/Session/Turn 由已验证凭证取得，参数不携带执行身份。Control 对目标资源执行最终授权；本阶段同 owner、同组织，不提前实现 Project/Teamwork 的跨用户权限。Gateway workflow 协调 Call、Session、Task，领域核心不导入 HTTP DTO/具体 DAL，生成 client 只在 shared/client 转换。
