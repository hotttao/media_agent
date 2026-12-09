---
name: approved_change_application
description: 固定配置变更提案、用户授权与可恢复应用
participants:
  - media_control
  - media_agent_gateway
  - media_agents
domains:
  - change_proposal
  - agent_configuration
  - schedule
  - command
---

## 一句话说明

Agent 提出不可变的配置变更，用户针对该具体变更授权，Control 调用目标领域能力并保存执行凭证，Gateway 可靠通知来源 Session。

## 触发与结果

| 项目 | 内容 |
|:---|:---|
| 触发 | Builder propose、用户 resolve、Agent apply 或后台恢复 |
| 前置条件 | 来源 Actor/Workspace 可验证；动作属于已登记的版本化契约 |
| 成功结果 | 目标资源变更和 application receipt 已提交，提案 applied |
| 失败结果 | rejected/expired/conflicted/failed，或 applying 中的可恢复 unknown outcome |

## 执行时间线

```mermaid
sequenceDiagram
    participant A as Agent
    participant G as Gateway MCP/Task
    participant C as Control Proposal Workflow
    participant D as Control DB
    participant U as 已登录用户
    participant T as 目标领域能力
    A->>G: propose(action, payload)
    G->>C: 已验证 Actor、Workspace、来源 Session
    C->>C: 规范化及校验版本化动作、引用和权限
    C->>D: TX1 pending Proposal + payload hash + 资源版本
    C-->>A: proposal_id
    U->>C: resolve(proposal_id, expected_version, approve/reject)
    C->>C: 重新验证用户当前管理权、固定动作及资源版本
    C->>D: TX2 Decision + CAS 状态 + Outbox
    D-->>G: 至少一次 DecisionReady
    G->>G: TXG Inbox + 稳定来源 Session Task + Outbox
    G->>A: 现有 FIFO 接受决策输入
    A->>G: apply(proposal_id)
    G->>C: 来源 Scope + 已登记 apply operation
    C->>D: TX3 claim approved 为 applying / lease
    C->>C: 读取固定载荷、重新验证授权及版本
    C->>T: 事务外准备外部资源（如需）
    C->>T: 调用共享应用用例(operation_id, expected_version)
    T->>D: TX4 目标变更 + 去重 receipt + 必要 Outbox
    C->>D: TX5 根据 receipt CAS applied + 结果 Outbox
    D-->>G: ChangeProposalApplied / Conflict / Failure
    G->>G: Inbox + 幂等刷新/来源通知
```

### 步骤说明

TX4 是目标领域拥有的写能力，REST 与 Builder 共用校验和用例。Proposal 不能直接操作配置、Schedule、Command 等领域的表。若目标和提案都在 Control 同库，Workflow 应将 TX4/TX5 纳入同一显式本地事务；确有独立事务时，receipt 是恢复依据，不能以提案状态推测资源是否写入。跨服务不扩展该事务。

批准固定 action/schema_version、规范化载荷摘要、目标和引用版本。apply 只接收 proposal_id 与恢复关联，不接收第二份可替换 payload。资源或权限变化产生 conflicted，修改内容必须创建新提案。批准不是让 Agent 任意冒充批准者；它仅产生针对这一个动作的有限授权，执行时仍验证该授权与当前资源策略。

通知不依赖浏览器再发送一次聊天。来源 Session 暂停时保留待处理通知，不自动解除暂停；来源已关闭或不再可达时保留审批和应用状态，用户可通过管理入口显式应用或查看结果。拒绝/过期不产生 apply Task；同一决策事件重放不会重复新增输入。

## 状态与不变量

pending → approved/rejected/expired/revoked；approved 可在应用领取前撤回为 revoked；approved → applying；applying → applied/retry_wait/conflicted/failed。retry_wait 仅允许已确认无未知副作用且可幂等的临时失败，重新授权后回 applying。结果不明确时仍保持 applying 并记录 unknown outcome，直到按稳定 operation_id 查得 receipt 或确认无副作用。不能在副作用前写 applied，也不能在未知结果时退回 approved 重新生成操作键。租约只控制恢复者，不代表用户批准失效或业务失败。

用户批准与撤回通过版本 CAS 串行化；未开始应用的 approved 可按规则撤回，已进入 applying 时返回当前状态，不能宣称副作用已撤销。晚到通知不得复活 rejected/expired；晚到 receipt 先验证 operation_id 与当前应用尝试，确定已发生的事实必须保留并审计。

## 关键参数

| 参数 | 产生方 | 使用方 | 语义 |
|:---|:---|:---|:---|
| proposal_id / payload_hash | Control | UI、Agent | 唯一固定提案及被批准内容 |
| action / schema_version | 动作契约 | UI、用例 | 未知动作或版本禁止批准和执行 |
| expected_resource_version | 目标领域快照 | 目标写用例 | 乐观并发，包含引用资源版本 |
| operation_id | Control 首次应用 | 目标用例、恢复者 | 跨重试不变的副作用去重键 |
| decision_event_id | Control Outbox | Gateway Inbox | 一次用户决策的可靠交付 |
| source_session_id | 已验证 Gateway 来源 | Gateway | 通知关联，不能作为管理权限凭证 |

## 一致性边界

| 事务 | 原子事实 | 事务外行为 |
|:---|:---|:---|
| TX1 | 提案及固定快照 | 无外部修改 |
| TX2 | 决策、状态与 Outbox | 模型接收通知 |
| TXG | Inbox、Task 与派发 Outbox | Agent 接收 |
| TX3 | 应用领取、稳定 operation_id/lease | 外部准备 |
| TX4/TX5 | 目标变更、receipt、提案结算及 Outbox；同库优先合并 | 对象上传、实际调度执行 |

配置写入成功不等于新 Agent 已发布或 Schedule 已触发。保留现有配置发布隔离；后续发布/调度有独立状态，不能用 applied 混称运行成功。

## 幂等、重试与补偿

| 步骤 | 幂等键 | 重试策略 | 补偿/恢复 |
|:---|:---|:---|:---|
| propose | 来源请求键 + payload hash | 同键同内容复用 | 同键异内容冲突 |
| resolve | proposal/version | 决策查询后重试 | CAS 冲突返回已发生决策 |
| apply | proposal/operation_id | 查 receipt 后恢复 | 未知结果不新建副作用 |
| 外部准备 | 资源操作键 | 可查询才自动重试 | 不可确认进入人工恢复；孤立资源记录清理意图 |
| Session 通知 | decision_event_id / 固定 Task ID | Outbox/Inbox | 不恢复已关闭 Session |

## 权限与失败

用户身份来自现有 Ory/内部身份链路，Actor 来自 Gateway 验证。UI 不提交可信 approved_by，Workspace 从目标及来源绑定推导。秘密只引用受控凭据，不进入 Proposal JSON、预览或日志。UI 遇未知 kind/schema 必须禁用批准并显示升级要求。

| 情况 | 处理 |
|:---|:---|
| 无权、跨组织、非法动作 | 拒绝且不创建副作用 |
| 配置/模板版本漂移、批准者权限被撤销 | conflicted，重新提案 |
| 网络超时/worker 崩溃 | 保留 applying；按 receipt 恢复 |
| 永久业务失败 | failed，保存脱敏原因；不伪装 applied |
| 连接断开、来源 Agent 繁忙 | 不取消批准或已应用变更；通知继续排队 |

## 结果事件

ChangeProposalDecided 驱动来源 Session 通知；ChangeProposalApplied/ChangeProposalApplicationFailed 驱动结果与查询刷新。事件在本地事实提交后由 Outbox 发出，不能以模型输出文字作为成功凭证。
