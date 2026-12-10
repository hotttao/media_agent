# 项目生命周期变更

## 2026-12-10：完整 Teamwork 实施

保留已有 Project Grant、AliasSlot 与前台回执，按 source routes/services/teamwork 补 CAS 编辑、候选、专属资源 Saga、Run/SessionLink、协调聊天和调用登记。挂载同意独立于成员确认；跨用户仍须显式 invoke。完整范围及验收见 teamwork-projects spec/plan，阶段完成不代表整体完成。

资源实现使用独立 resource_version 与 Project 行受理 fence，专属 AFS 目录保存 managed_project_id，防止别名碰撞或晚到创建越过删除。共享创建前持久意图，unknown 不重复分配；名单确认不自动授予挂载。删除等待真实资源释放，并保留原目录和挂载墓碑。
