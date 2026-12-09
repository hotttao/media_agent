# Shared Mount Workflow 变更记录

## 2026-12-09：AFS / call_agent 实现对齐

用户授权先实现 AFS 与 call_agent。调用采用每项结果一份持久交付、固定父 Task ID 和 Turn 接收回执；前台 poll、后台 automatic，不宣称已实现 consumed。AFS 保留旧绑定，在扩展表记录共享、授权、挂载和逐实例观测；恢复采用持久扫描，不增加空的 Outbox 事件。外部副作用始终在事务外。

嵌套调用以可信 Turn 关联；取消未知提交只查询不重放。目录创建未知需显式恢复，撤销不删除字节；别名暂不释放。Project、Teamwork、Memory Store 与 Builder 仍为后续设计。
