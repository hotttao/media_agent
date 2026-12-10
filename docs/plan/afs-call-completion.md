# AFS / Call 三项补全计划

依据 [规格](../spec/afs-call-completion.md)。

- [x] P1：权威 Project/roster 模型、迁移、生成 API；接入 AFS Project Grant 的 available/mount/plan 与撤销对账。
- [x] P2：持久 AliasSlot epoch 与释放状态；运行端 managed FUSE journal/fencing、生成协议与运行装配；同名安全复用。
- [x] P3：ForegroundClaim、Runtime 工具结果持久回执、只读证据查询；前台/自动回退仲裁及恢复。
- [x] P4：三项跨适配器组合验证、真实 FUSE 并发/重启验证，服务全量、架构、race 与 Python 检查；逐项完成审计。

保留所有三项范围。P1/P2 分别推进后与 P3 合并验证，不用接口存在或单测通过替代真实的授权、运行 fencing 或持久消费语义。

## 验证入口

- Project/alias：`harness/tools/agent_afs_integration/project_test.go`、`control_test.go`（隔离 PostgreSQL schema，实际 Hertz route/生成 client）。
- 运行隔离：`media_runtime_controller/afsmanaged/server_test.go`（race、取消中的旧 RPC、持久 epoch、UID/boot 拒绝、内核屏障）；`afs_test.go`（实际 Docker/FUSE、共享字节/只读、同名复用、重启与迟到命令）。
- 消费：`media_agent_gateway/biz/workflow/agent_call/foreground_integration_test.go`（MCP、Task Outbox、恢复、错误/丢响应、needs_input/final 分版）；可接 `receipt_runtime_fixture.py` 使用实际 Python Runtime HTTP/service/DAL。
- Runtime：`media_agents/adapter/biz/dal/repos/runtime_session/test_repository.py`（PostgreSQL Message/Event/回执原子回滚、独立连接池恢复、终态与工具事件并发）；service 测试覆盖截断前提取与伪造/错误/嵌套结果拒绝。

真实模型推理 E2E 不属于这三项机制的组合测试；本轮未把 ACP 提供方替身当成真实推理验收。Kubernetes 运行装配通过原生客户端测试，本轮真实 FUSE 运行验证使用 Docker。

## 本轮结果（2026-12-10）

- Control、Gateway、Runtime Controller 全量 Go 测试与 PostgreSQL 组合通过；Go vet、gofmt、三服务 arch-check 通过。
- managed FUSE 与取消/内核屏障 race 通过；Project/Control/Gateway PostgreSQL 组合 race 通过。实际 Docker/FUSE 修正内核屏障后连续两次通过。
- Gateway/MCP 与真实 Python Runtime HTTP/service/PostgreSQL 组合通过，含 needs_input consumed 与 final 自动投递互不抵消。
- Python 全量 140 passed、2 skipped；ruff check/format、mypy、14 项 import contracts、check_layers、vulture 通过。跳过项为独立环境门控测试，不替代前述真实 PostgreSQL/FUSE 组合。
- wrapper 镜像已构建；Runtime Controller 在 GOWORK=off、CGO_ENABLED=0、-mod=readonly 下单独构建通过。
- 审查记录：[afs-call-completion](../review/afs-call-completion.md)。
