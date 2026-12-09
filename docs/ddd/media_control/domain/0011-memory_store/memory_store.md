---
name: memory_store
description: 长期文本记忆、修订历史、挂接与整理进度
dependencies:
  - workspace
related_workflow:
  - shared_mount_reconciliation
  - memory_reflection
---

## 一句话职责

Memory Store 拥有记忆库、按路径定位的文本条目及版本、Workspace 挂接和整理窗口；文件视图只是这些事实的适配。

## 边界

### 做什么
- 保留已有配置能力，显式增加原生文本库、内容 CRUD/移动/回滚和不可变历史。
- 维护同企业内明确授权的 Attachment，提供元数据快照和受权内容读写。
- 记录 Reflection Run 的固定活动窗口与处理进度。

### 不做什么
- 不保存媒体二进制、Session 历史或另一份 AFS 数据。
- 不把向量数据库、FUSE 缓存或 Pod 生命周期作为记忆事实源。
- 不把整理 Turn 完成、变更获批和内容应用合并成一个状态。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 库配置 | 现有创建/查询/更新、active/disabled | 现有 MemoryStoreService |
| 原生库管理 | 归档、删除、Attachment 反查 | 待 IDL 定义 |
| 内容与快照 | 元数据列表、正文读取、CAS put/delete | 待 IDL 定义 |
| 移动/回滚 | 路径条件更新；回滚生成新修订 | 待 IDL 定义 |
| 挂接/撤销 | access、instructions 与运行投影 | 待 IDL 定义 |
| 整理 | 固定窗口、Task 引用、成功检查点 | 待内部契约定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| MemoryStore | 配置、归属、生命周期 | 单个库的治理变更 | 禁用/归档阻止新写；不自动升级旧连接或扩大共享范围 |
| MemoryEntry | 稳定 ID、路径、正文、MemoryRevision | 内容变化与其历史 | store/path 唯一；内容和历史同事务，不静默覆盖 |
| MemoryAttachment | Workspace/store、access、instructions | 一项访问选择 | 权限不超过当前库授权；选择与实际挂载状态分离 |
| ReflectionRun | 时间窗、执行引用、结果 | 一次固定窗口 | 失败不推进窗口；同库最多一个活动自动整理 |

- 新建为 create-only；更新/删除携带当前 SHA 或 expected_revision。412 表示条件冲突，409 表示目标路径占用。SHA 是内容条件，不排除内容 ABA；严格版本语义使用 expected_revision。
- rename 保留 entry_id，校验源条件且目标不存在；回滚写新修订，不改写历史。
- 路径统一规范，拒绝越界、NUL、反斜杠和歧义编码；目录是路径投影，不创建空目录实体。
- 普通原生记忆文件校验 frontmatter name、metadata.type（user/feedback/project/reference），MEMORY.md 为索引特例。所有入口共用规则，不能仅 FUSE 校验；旧格式需显式 migrate。
- 删除库要求无有效 Attachment；deleting 阻止新挂接/写入。Entry 写与库生命周期使用明确的本地事务和锁/fencing，防止校验有效后库已被删除。并发 create 靠唯一约束，不能只锁不存在的行。
- Metadata Release 固定 store/配置/指引选择，不把动态记忆正文冻结为 Session Prompt。原生库只保存受配额限制的小型文本，不改变媒体大对象的服务归属。

## 领域事件

| 事件 | 产生条件 | 关键载荷 | 消费方 |
|:---|:---|:---|:---|
| MemoryEntryChanged | 内容、修订和 Outbox 同事务提交 | store/entry/revision、旧新 path、operation | 缓存失效 Workflow |
| MemoryAttachmentChanged | 访问选择改变提交 | attachment/revision、Workspace、status | 挂载对账 |
| ReflectionWindowProcessed | 权威执行结果验证后推进窗口 | run/store、since/until、proposal_refs | 整理投影 |

目标事件不携带全文。广播失败不回滚内容提交，广播成功不证明所有已打开节点立即刷新。

## 数据模型

目标增量，当前仅有连接配置。新 ID 沿用当前 UUID 惯例，已有不透明 ID 原样保留。

### `memory_stores`（既有表增量）

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | text | 既有稳定 ID |
| workspace_id | text | 原创建 Workspace，保持兼容归属 |
| organization_id | text | 从 Workspace 权威归属回填 |
| owner_user_id | text | 库所有者 |
| store_type | text | 旧 external 类型保留；原生显式为 platform_text |
| configuration | jsonb | 配置，不含正文或秘密 |
| credential_reference_id | text nullable | external 的受控引用 |
| status | text | active/disabled/archived/deleting/deleted |
| version | bigint | 治理并发版本 |
| last_reflected_at | timestamptz nullable | 已结清窗口上界；review 拒绝也需明确记录，不能称已写入 |

PK(id)。不把已有配置行自动变成原生库，不自动授权其他 Workspace；Catalog 仅保存引用投影。

### `memory_entries`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 稳定条目身份 |
| store_id | text | 原生库引用 |
| path | text | 规范资源路径 |
| content | text | 小型 UTF-8 正文 |
| content_sha256 | text | 正文摘要 |
| size_bytes | bigint | 字节配额 |
| revision | bigint | 单条递增版本 |
| status | text | active/deleted tombstone |

有效条目 UNIQUE(store_id,path)。删除后重建产生新 entry_id。

### `memory_revisions`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 不可变版本 ID |
| entry_id | uuid | 原条目 |
| revision | bigint | 修订号 |
| operation | text | create/update/delete/rename/rollback/migrate |
| path | text | 当时路径 |
| previous_path | text nullable | 重命名前路径 |
| content | text nullable | 该修订正文；删除不伪造空正文 |
| actor_ref | jsonb | 用户、Agent 或整理运行引用 |
| created_at | timestamptz | 提交时间 |

UNIQUE(entry_id,revision)。历史读取仍需当前资源权限。

### `memory_attachments`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 挂接 ID |
| workspace_id | text | 目标 Workspace |
| store_id | text | 引用库 |
| access | text | read_only/read_write |
| instructions | text | 使用指引，不承担授权 |
| revision | bigint | 选择/权限版本 |
| status | text | active/revoked |

UNIQUE(workspace_id,store_id)。同企业、库授权和目标 Workspace manage 分别校验；实例 mounted 状态另存观测。

### `memory_mount_observations`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| attachment_id | uuid | 访问选择引用 |
| instance_id | text | Gateway 实例引用 |
| incarnation | bigint | 当前实例世代 |
| desired_revision | bigint | 挂接目标版本 |
| observed_state | text | mounted/unmounted/error/unknown |
| observed_at | timestamptz | 最近可信观测时间 |

联合主键(attachment_id,instance_id,incarnation)，旧版本观测不恢复已撤销访问。与 AFS 观测分别持久化，不复用 AFS Mount ID。

### `memory_reflection_runs`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 固定活动窗口 |
| store_id | text | 整理库 |
| workspace_id | text | 显式整理执行环境 |
| since_time | timestamptz | 窗口左界 |
| until_time | timestamptz | 窗口右界 |
| mode | text | direct/review；review 为目标扩展 |
| trigger_id | text | Schedule 稳定触发键 |
| attempt | integer | 显式执行尝试序号 |
| task_id | text nullable | 当前尝试 Gateway 执行引用；历史尝试保留关联 |
| status | text | reserved/dispatching/running/awaiting_review/blocked/succeeded/failed/cancelled |
| proposal_refs | jsonb | 已可靠提交的提议引用 |
| row_version | bigint | 结算 CAS |

自动运行对 store/窗口唯一；每库最多一个开放窗口。执行尝试以 run_id/attempt 唯一并保留每次 Task/Turn 关联，不覆盖历史。跨服务引用无数据库外键。

### `memory_reflection_attempts`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| run_id | uuid | 固定窗口 |
| attempt | integer | 确认上次终结后显式递增 |
| task_id | text | 本次固定 Task ID，唯一 |
| turn_id | text nullable | 确定执行引用 |
| status | text | dispatching/running/succeeded/failed/cancelled/unknown |
| outcome_ref | jsonb nullable | 权威结局及写入/无变更凭证 |

联合主键(run_id,attempt)。Run 当前 task_id 仅为查询投影，恢复不能覆盖或遗失历史尝试。

## 能力详细说明

库/内容只读查询不建 Workflow。内容、历史与 Outbox 为一个本地写事务；涉及库生命周期和条目的协调使用本地应用 Workflow。挂接、外部副作用与缓存见 [共享挂载对账](../../../workflow/0015-shared-mount-reconciliation/shared_mount_reconciliation.md)。HTTP 每次内容访问重新校验权限；已缓存字节不因此被证明即时撤回。

整理见 [记忆整理](../../../workflow/0014-memory-reflection/memory_reflection.md)。Review 拒绝不伪装成记忆已写入。原生库保留在 Control，先复用治理和授权边界；将来有独立吞吐需求时通过内容端口拆分，不先复制事实表。

## 关联关系

依赖 workspace/resource_access；Schedule 提供时间触发，Gateway/Agent 提供执行查询。AFS 是独立外部文件系统，MemoryRevision 不是 Prompt Version。
