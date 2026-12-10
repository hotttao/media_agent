# AFS 落地计划

依据 [规格](../spec/agent-afs.md)。

- [x] P1：增量领域模型、目录/授权/挂载/实例观测表；保留旧记录 ID 和配置语义。
- [x] P2：Control 用例、IDL 与生成客户端、管理 API 和 managed Agent MCP。
- [x] P3：外部 AFS 生成 gRPC 适配、凭据加密、创建 unknown 显式恢复、持续挂载/卸载对账。
- [x] P4：Gateway 核验实例 UID/generation/incarnation，Docker/Kubernetes 独立共享后端与 FUSE 装配。
- [x] P5：真实 Docker/FUSE 共享读写、只读、重启、卸载；Control HTTP/生成客户端组合、多实例收敛、服务与架构检查。

P1 → P2 → P3/P4 → P5。本阶段的实现和本地适配器验收完成；不等同生产发布或全部 core 机制迁移完成。

## 验收证据（2026-12-09）

- 专用 PostgreSQL 执行迁移 000029，验证 CAS、旧观测拒绝和撤销别名保留。
- TestControlHTTPAuthorizationProvisioningAndAllIncarnations：真实 Hertz 路由/生成 HTTP client，内部凭证、外部 owner 拒绝、公开响应无 key、多副本部分失败、世代变化和 unknown 恢复；每轮独立 schema，连续两次通过。
- TestLiveSharedBytesReadonlyRestartAndUnmount：固定外部 AFS 镜像、Docker controller 与两个真实 FUSE sidecar，通过共享字节、只读拒写、包装器重启恢复与卸载后读失败；重新构建包装镜像后复测通过。
- Gateway 原生身份测试拒绝跨环境、旧 incarnation、错误 UID/generation 和 draining 挂载；执行中重启不会确认 mounted。
- Control/Gateway/runtime controller 全量 Go 测试、go vet、gofmt 与架构检查通过。IDL/OpenAPI 已生成。

## 发布边界

[运行说明](../human/wiki/agent-afs-call-agent.md)记录配置与部署步骤。默认关闭，尚未在用户现有服务栈启用。Kubernetes 装配测试通过，但真实集群 FUSE 验收未执行；真实模型联合推理未执行。已有冻结 target 没有原地 AFS profile 升级入口，本阶段以启用后的新 target 为运行范围，旧 target 升级需要单独受控迁移，不能删除数据库行绕过。

Project Grant、物理删除、别名释放、Web 文件浏览及 Memory Store 不在本阶段。

## 后续补全（2026-12-10）

Project Grant 与别名安全释放/复用已由 [三项补全计划](afs-call-completion.md) 实现并验证。以上“不在本阶段”描述的是原实施批次，不代表这两项当前仍未开发。物理文件删除与 Web 文件浏览仍未实现。
