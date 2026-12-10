# 三项补全审查

2026-12-10，分支 `platform`。范围为 Project Grant、别名释放/复用、前台持久消费回执。

| 项目 | 关键实现 | 完成证据 |
|:---|:---|:---|
| Project Grant | Control teamwork Project/Roster；接收 owner 确认；授权/当前计划持续查询 | 实际 PostgreSQL、Hertz route 和生成 client：未同意/跨组织/缺接收管理权拒绝，移除/删除/owner 失权卸载；停止资源可治理，退出资源可撤销 |
| 别名释放 | AliasSlot epoch、released 墓碑；native UID/boot fencing；持久 journal 与内核屏障 | 实际 Docker/FUSE：共享字节、只读拒绝写、同 alias 新目录、晚到旧卸载/重启后旧命令拒绝；取消中的原生变更不能越过屏障 |
| 前台回执 | Call/Claim 受理原子性、offer/自动派发 CAS、固定 Runtime 工具事件证据 | Gateway/MCP/Task/PostgreSQL 与实际 Python Runtime HTTP/service/DAL：consumed 无父 Task、丢响应自动回退、running 不误判；needs_input 与 final 分开；长输出、原子回滚、连接池重建、终态并发/迟到拒绝 |

数据库变更是 Control 000031/000032 与 Gateway 000022。Runtime 使用既有不可变 Event 的 marker，不另建可先于 Message 提交的回执表。IDL 重新生成 model/client/router 与 OpenAPI；业务规则和 SQL 分别在 Workflow/Domain 与 repository。第三方 AFS 协议及文件存储实现不改。

测试修正了 HTTP 测试夹具代次切换的并发读写。真实运行发现提供方 inventory 为空时仍可能残留内核挂载，已补实际内核确认及 supervisor 重启屏障，不能靠清理唯一索引或忽略测试失败绕过。

验证边界：未做真实模型推理 E2E；Kubernetes 装配由原生客户端测试覆盖，实际 FUSE 在 Docker 执行。完整操作入口见 [计划](../plan/afs-call-completion.md) 和 [测试说明](../../harness/tools/agent_afs_integration/README.md)。
