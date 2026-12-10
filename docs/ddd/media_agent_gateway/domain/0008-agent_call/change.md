# Agent Call 变更记录

## 2026-12-09：AFS / call_agent 实现对齐

用户授权先实现 AFS 与 call_agent。调用采用每项结果一份持久交付、固定父 Task ID 和 Turn 接收回执；前台 poll、后台 automatic，不宣称已实现 consumed。AFS 保留旧绑定，在扩展表记录共享、授权、挂载和逐实例观测；恢复采用持久扫描，不增加空的 Outbox 事件。外部副作用始终在事务外。

嵌套调用以可信 Turn 关联；取消未知提交只查询不重放。目录创建未知需显式恢复，撤销不删除字节；别名暂不释放。Project、Teamwork、Memory Store 与 Builder 仍为后续设计。

## 2026-12-09：跨用户委派与生命周期清理

参照 agent-platform 的公开可调用 Agent、目标工作空间子会话身份及删除前撤销共享，增加显式 invoke Grant、原始发起人与执行主体分离、持久受理 fence 和可恢复 deleting/retiring/deleted 流程。Task 区分领取尝试与实际远程提交意图，取消前者不误报未知。运行资源保留退出墓碑与物理数据，防止旧请求重建。

## 2026-12-10：前台持久消费

增加 ForegroundClaim 与 foreground_with_receipt，采用 Runtime 持久工具事件作为 consumed 证据。waiting/offered 阻止自动任务；无结果响应可关闭 waiting，丢响应用父 Turn 终态且无回执的受锁证据自动回退。长输出截断前提取 marker，普通 GET 仍只读。覆盖 PostgreSQL 恢复、MCP/HTTP 与真实 Python Runtime 组合。
