# Workspace 授权与退出 变更记录

## 2026-12-09：跨用户委派与生命周期清理

参照 agent-platform 的公开可调用 Agent、目标工作空间子会话身份及删除前撤销共享，增加显式 invoke Grant、原始发起人与执行主体分离、持久受理 fence 和可恢复 deleting/retiring/deleted 流程。Task 区分领取尝试与实际远程提交意图，取消前者不误报未知。运行资源保留退出墓碑与物理数据，防止旧请求重建。
