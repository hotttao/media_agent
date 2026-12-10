# Teamwork Runtime 变更记录

## 2026-08-23：拓扑版本准入与变更 Inbox

- 新增 Allowed Topology Version 与事件 Inbox 聚合。
- Agent Task 可固定引用 `topology_id + topology_version`，创建时必须命中当前 active 允许版本。
- Allowed Topology Version 固定记录不可转移的 Workspace 归属；跨 Workspace 引用和归属变更事件均被拒绝。
- 更高版本事件取消旧版本的 queued/retry_wait Task，running/waiting_turn 保持自然结束。
- 重复或晚到事件不重复取消任务，也不会让允许版本回退。

## 2026-12-06 核心机制迁移目标（待 review）

在现有 Topology 版本投影之外增加 Project 对应的 TeamworkRun/SessionLink。协调员身份以可信登记关系为准，时间线以 Call/Task 的稳定事实构建，不从提示词推断准入或成功。 本次仅更新设计，未执行代码或数据迁移。

## 2026-12-10：跨 Workspace Project 运行

新增 Run/SessionLink/ProjectInput 与 ProjectAdmission/Inbox，复用现有 AgentSession/AgentTask/Outbox。控制端与生成客户端提供当前项目权限；协调员登记要求 owner/Workspace/唯一 Run 校验，成员登记留给 Call 事务。项目事件按独立身份单调收敛，保留已提交 Turn，只取消未提交旧输入。输入 key 与 hash 防止变载荷重放，任务与来源整体回滚。

- 原生 Task 证明的协调员 Project Call Scope、原子子 SessionLink、最后提交 fence 和委派结果分页已落地；保留独立 invoke 与已提交结果协议。
