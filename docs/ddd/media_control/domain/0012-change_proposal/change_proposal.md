---
name: change_proposal
description: 不可变业务变更、人工决定与幂等执行凭证
dependencies:
  - workspace
related_workflow:
  - approved_change_application
---

## 一句话职责

Change Proposal 拥有“谁批准了哪个确定命令”及其应用结果；业务资源仍归对应 Domain。

## 边界

### 做什么
- 保存规范命令、action/schema 版本、摘要、目标并发版本和引用版本。
- 记录批准/拒绝/过期/撤销、原子领取执行、持久结果和可恢复失败。
- UI/Agent 按 proposal_id 引用同一原文，不能在 apply 中另传新 payload。

### 不做什么
- 不拥有 Schedule、Prompt、Skill、Command 或 Agent Configuration。
- 不复用 Agent 的 permission/input Agent Request，不把聊天提示当批准。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| propose/get | 固定 schema 和命令、受权读取 | 待 IDL 定义 |
| approve/reject | 用户对确定内容作决定 | 待 IDL 定义 |
| apply | 按已批准命令幂等执行 | 待 IDL 定义；MCP apply 只接受 ID |
| expire/revoke | 收回未生效决定 | 待 IDL 定义 |
| recover | 查目标执行凭证并分类恢复 | 待后台契约定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| ChangeProposal | CommandSnapshot、Decision、ApplicationAttempt、Receipt | 单个确定变更及其执行领取 | payload/hash/action/schema/引用版本受理后不可修改；改内容须新提议 |

`pending -> approved | rejected | expired | revoked`；`approved -> applying -> applied | retry_wait | conflicted | failed`。retry_wait 回 applying 必须重新授权，只对可幂等重试的错误开放。approved 可在应用领取前撤回为 revoked；终态不可倒退；applying 租约过期要先查询执行凭证，不能直接当作未执行。

- 审批人必须是当前具备目标 manage 权限的已认证用户，并满足企业功能上限；Agent 不能自行批准。
- apply 核对租户、来源 Workspace/Agent/Session 授权、kind 和批准事实。工具启用不是资源授权，用户可见也不等于可批准。
- 重新校验审批人权限、期限、目标 expected_version、引用版本和可读性；漂移进入 conflicted，重新提议，不自动迁移审批内容。
- proposal_id 是目标用例 operation_id。目标 mutation 与 receipt 同事务，同键不同 command_hash 拒绝。
- 配置批准只形成新的 Metadata Selection/Release，旧 Session 不被原地修改。

## 领域事件

| 事件 | 产生条件 | 关键载荷 | 消费方 |
|:---|:---|:---|:---|
| ChangeProposalDecided | pending CAS 提交 | proposal/decision_version、origin_session_id | 续接/应用 Workflow |
| ChangeProposalApplied | 目标命令与回执提交 | proposal_id、result_ref、affected_resources | UI 刷新投影 |
| ChangeProposalApplicationFailed | 失败分类提交 | proposal_id、error_code、retryability | 查询/运维 |

上述是目标事件，当前尚无对应实现。面板刷新不承担可靠事务提交。

## 数据模型

目标模型，不能复用 Agent 数据库的 agent_requests。

### `change_proposals`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 提议 ID |
| organization_id | text | 资源租户边界 |
| workspace_id | text | 来源 Workspace；企业库目标另有归属 |
| origin_session_id | text | 来源会话引用 |
| proposer_user_id | text | 被代表用户 |
| proposer_agent_id | text | 经核验的委托 Actor |
| action_kind | text | 白名单操作 |
| action_version | integer | 固定执行语义 |
| schema_version | integer | 命令 schema 版本 |
| payload | jsonb | 不含秘密的规范命令 |
| command_hash | text | 命令/目标/引用/版本摘要 |
| resource_versions | jsonb | 目标及引用版本 |
| status | text | 决定与应用状态 |
| decided_by | text nullable | 真实审批用户 |
| decided_at | timestamptz nullable | 决定时间 |
| reject_reason | text nullable | 拒绝原因 |
| decision_version | bigint | 并发决定版本 |
| expires_at | timestamptz | 有效期限 |
| request_key | text | propose 幂等键 |
| result_ref | jsonb nullable | 业务回执，无秘密 |

UNIQUE(origin_session_id,proposer_agent_id,request_key)。同键异载荷冲突，不能依赖 JSON 字段推测授权主体。

### `proposal_application_attempts`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 尝试 ID |
| proposal_id | uuid | 提议引用 |
| lease_epoch | bigint | 领取 fencing |
| lease_until | timestamptz | 期限 |
| operation_id | text | 固定为 proposal_id |
| status | text | running/succeeded/retryable/failed/uncertain |
| receipt_ref | jsonb nullable | 目标 Domain 回执 |
| error_code | text nullable | 可判定的脱敏错误 |

目标 Domain 的业务 mutation 与 operation receipt 同事务；Proposal 仓储不直接修改其他 Domain 表。

## 能力详细说明

动作逐项见迁移矩阵：Schedule 三类、本地 Command 四类、Skill 两类、配置和 Prompt 来源两类、Prompt 库三类。REST 与 Builder 协议绑定后共用同一 Command 规范化器与用例，不复制 cron、Prompt 互斥等校验。

Schema/action 描述是有版本的白名单，不是任意 URL/函数执行器。公开 JSON Schema 可由 IDL/受控描述生成；Go 业务校验仍是最终规则。UI 不识别 kind/schema、无法读引用内容时不显示可批准操作。大 payload 可省略工具返回副本，由授权查询取得原文。

Prompt ID 绑定确切版本；Secret 只用 Credential/Model Connection 引用，不进入提议、输出或卡片。[受控变更 Workflow](../../../workflow/0013-approved-change-application/approved_change_application.md) 提供持久唤醒；浏览器断开不能丢决定。原会话不可用时保留 approved，允许具备权限的用户显式应用，不伪造聊天成功。

## 关联关系

Ory 提供身份与权限事实/投影，不拥有提议状态。执行以审批记录授予的确切命令为依据，不把调用方 Agent 冒充成审批人，审计保留两者。
