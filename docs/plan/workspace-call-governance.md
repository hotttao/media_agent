# Workspace 调用治理落地计划

依据 [规格](../spec/workspace-call-governance.md) 与 [工作流](../ddd/workflow/0016-workspace-access-lifecycle/workspace_access_lifecycle.md)。

- [x] P1：InvocationGrant、生命周期、委派身份与 fence/提交意图迁移及仓储。
- [x] P2：IDL、生成客户端与管理/私有接口；Control 生命周期扫描、AFS 清理与计算退出屏障。
- [x] P3：Gateway 跨用户执行身份、原始来源持续授权、Call 取消及防旧受理；Docker/Kubernetes 原生退出墓碑。
- [x] P4：权限、嵌套防扩权、撤销、生命周期失败恢复组合验证与全量检查。

不开发已有 workload target 的 AFS 升级。Project Grant、跨组织调用、自动恢复/解封、前台 consumed 回执不属于此计划。

## 验收范围

使用隔离 PostgreSQL 验证生成 HTTP 客户端/真实 Hertz 路由、Grant CAS/撤销、委派 Task/Session 隔离、原父结果交付、旧授权受理屏障，以及未跨 SubmitTurn 的确定取消。生命周期验证独立副作用重试、鉴权故障不当作撤权、AFS 卸载与计算退出的顺序屏障。

实际 Docker/FUSE 已验证卸载后回收、重复回收、拒绝旧 Ensure 与物理共享字节保留。Kubernetes 使用原生客户端模拟验证墓碑和 Pod 退出等待；未进行真实集群或真实模型联合推理验收。

## 检查结果

- Control/Gateway/runtime controller 全量 Go 测试、go vet 和三服务 archcheck 通过；gofmt 与 git diff --check 通过。
- Call/Task dispatcher/治理 Workflow 的 race 测试通过。
- TestGovernanceGeneratedHTTPGrantsCASAndLifecycle：隔离 schema 的真实 Hertz 路由/生成 client，管理权限、私有系统身份、Grant CAS/撤销/重新授权、删除状态与墓碑读取通过。
- TestPostgresCrossUserPrincipalsAndRevocation：子 Session/Task 归属、原父交付、撤销后的凭据拒绝、未跨提交边界的取消、原用户私有权限防借用，以及旧决策受理 fence 通过。
- AFS Control 组合测试追加 Workspace deleting 清理；Gateway AFS membership 在 owner 失权后仍可清理，只有已完成的权威 retirement 才返回空实例集合。
- 实际 Docker/FUSE 测试追加幂等回收和拒绝旧 Ensure；另验证从未启动的 Workspace 也留下退出墓碑。Kubernetes 模拟验证 Pod 等待及拒绝旧 Save。

未在现有服务栈启用。真实集群及真实模型联合推理仍为部署验收范围。
