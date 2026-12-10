# Teamwork 完整计划验收

2026-12-10，`platform` 分支。按 [规格](../spec/teamwork-projects.md) 与 [计划](../plan/teamwork-projects.md) 验收；对照 agent-platform 的 `routes/teamwork.ts`、`services/teamwork.ts`、`services/db/teamwork.ts` 和 `mcp/tools/agent.ts`。这是跨 Workspace Project/Run，不替换已有 Topology。

## 设计 → 实现 → 证据

| 能力 | 实现位置 | 主要证据 | 状态 |
|:---|:---|:---|:---|
| 项目创建/编辑/删除、CAS、创建幂等 | Control `workflow/teamwork_project`、迁移 000033/000034 | 8 路同键创建、异载荷/旧版本拒绝、Outbox 失败回滚、实际浏览器创建/删除 | aligned |
| 当前受权候选、成员确认、独立接收许可 | Control `teamwork_project/governance.go`、AFS Plan fence | 当前 owner/组织/invoke 过滤、不能替其他 owner 签许可、移除/撤销即时无密钥 | aligned |
| 专属共享 Saga 与退出 | Control `workflow/teamwork_resources`、既有 AFS Workflow | PostgreSQL/HTTP unknown/重启/并发；实际原生 FUSE 双向字节、撤销许可和删除释放、其他目录不受影响 | aligned |
| Run、协调会话注册、项目聊天 Task | Gateway `workflow/teamwork_project`、迁移 000023 | 生成 HTTP client + PostgreSQL：并发无 orphan、跨 owner/Workspace 拒绝、Input/Task/Outbox 原子性 | aligned |
| 可信项目 Call 与自动子会话关联 | Gateway `teamwork_project/calls.go`、`agent_call`、迁移 000024 | 原生 active Turn 的 Task key；普通 Turn 不继承、独立 invoke 拒绝、Link 失败整体回滚；真实 Codex 自动关联 member Session | aligned |
| 项目事件与派发前准入 | Control Outbox → Gateway Inbox、`teamwork_project/admission.go` | 真实双库丢 ack 恢复、乱序/重放、Run 关闭与事务外 RPC 并发；取消未提交而保留 submission intent 与结果 continuation | aligned |
| 只读委派结果 | Gateway timeline + UI 文本投影 | 实际 Call revision=1、成员结果与自动回投；不读取成员完整私有消息 | aligned |
| 平台 UI 与 Go SDK | `ui_platform` Teamwork domain/page；`packages/platform-go-sdk` | 390/1440px 无横向溢出；创建/成员/Run/发送/关闭/删除；公开网关个人 API Token SDK 读取及删除后保留、撤销后 401 | aligned |

## 实际模型与恢复

使用已有个人 Codex OAuth，经公开平台接口创建两个独立验收 Workspace 与独立模型连接。未要求新的供应商 API Key，未修改原有 Workspace/模型连接。

- Project：`704764bf-8d26-4814-a0e2-d1f6fedfa874`。
- Run：`81e01bfd-af5f-47fb-8f51-e982f20eb33e`。
- 可信协调输入 Task：`23debbaf-cbc6-4e7b-ae92-e074fdc3bcb5`，Turn：`f66ffdd7-36e0-4b04-9082-adc49a690077`。
- Call：`842a8e92-d675-4b9f-9a52-386883c6d06e`，member Task：`0c9539f7-189e-40bb-b436-e8be7bf35768`，Turn：`c23e51a9-a7a6-45b0-ab71-b135230b7de3`。
- 原生工具结果证明 `teamwork_context.active=true` 且 Project ID 正确；`call_agent` 返回同一持久 Call ID。成员返回固定验收标记，Call 最终 completed/revision=1。
- 成员首次工作负载启动经历 3 次派发，仍是一个 Task/一个 Turn。自动回投 Task：`3920cd97-d477-4734-8ec9-bd35a465c9e4`，最终 completed；独立查询确认 Delivery 为 delivered，协调员后续真实模型回复包含成员结果。
- 浏览器关闭 Run、删除 Project 后，公开接口仍返回两条 Session Link、一个 Call 和 7 条协调会话消息；新 Run/发送入口禁用。Go SDK 对删除后保留的同一组身份读取通过。

验收发现并修复：新建 Run 尚未注册 Runtime 时读取历史错误返回 500；现在 starting Registration 返回授权后的空读模型，active Runtime 故障仍报错。动态 Runtime 首次启动未就绪原被派发器误判终态失败；现在保持同 Task/key 的 retry_wait。早期失败样本 `ceaf8d36-edb6-4552-b606-76346057a85f` 无 Turn，保留作诊断，没有复活该终态任务。

本地旧 Codex 镜像忽略精确 Turn 的分页过滤，原 Call 安全停在 settling。更新闲置验收 member 的 Runtime 代码后，沿原 Call/Turn 的已保存消息恢复，未重发推理。上游违反身份/序列契约现在报告明确错误，区别于本地 CAS 竞争。

## 检查

- Control 全包与 `agent_afs_integration` 的真实 PostgreSQL/生成 HTTP/race 通过。
- Gateway、Go SDK 全包 race 与 PostgreSQL 检查通过；Runtime Controller 全包测试通过。
- 实际 Docker/原生 FUSE 的 Project 联合测试，以及 alias epoch、sidecar 重启与安全复用回归通过。
- Python PostgreSQL 组合 140 项通过；两个 RabbitMQ 集成单独启用实际 broker 后通过，合计 142 项。
- UI 全量 20 文件/58 测试通过；TypeScript、Biome、新增依赖边界、i18n key 与生产构建通过。
- Control/Gateway/Go SDK arch-check 与相关 Go vet 通过；`git diff --check` 通过。
- 本次 Go 文件 gofmt 均干净。仓库全量 `gofmt -l .` 仍列出 20 个未改动的历史文件（基础设施、旧 CLI 测试及生成的 Google 注解），没有为本任务改写它们。

## 部署与边界

已本地部署 Control/Gateway/UI 与当前原生 Controller；配置/数据库备份位于本机私有 `~/.local/state/media-teamwork-deploy/`，不进仓库。Controller 配置迁移时曾漏带 Docker socket 补充用户组，已按原配置恢复，历史读取复验成功。

完整 Codex Dockerfile 拉取 Docker Hub 基础镜像遇到网络 EOF；本地验收采用既有依赖层叠加当前 adapter/codex/alembic 源码。已逐项确认 `uv.lock`、根及 adapter/codex `pyproject.toml` 与该层一致，并验证导入、数据库迁移及同 Call 的真实恢复。当前 `media-agent-codex:local` 指向更新后的本地验收镜像，旧镜像保留独立 tag。标准完整 Dockerfile 未改动。

本次基线不包含 AFS 物理字节删除、Web 文件浏览、原生 Memory 或 Builder。没有执行真实 Kubernetes 集群验收；本次物理挂载和实际模型证据来自 Docker 驱动，不能推称 Kubernetes 环境已验收。

验收新建的 Project 已删除、Run 已关闭；两个验收 Workspace 均已通过正式生命周期进入 deleted、测试容器已退出；临时模型连接与 API Token 已撤销，Token 再访问返回 401。仅清理了验收容器内的 Codex 凭证副本，物理 Workspace 文件按平台退出契约保留。原有用户资源和原个人 Codex 登录文件保持原状。提交状态以 Git 历史和远端分支为准。
