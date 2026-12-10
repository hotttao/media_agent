# AFS Binding 变更记录

## 2026-12-10：Project Grant 与别名安全释放

接入权威 Project/roster 查询端口，成员移除/项目删除/owner 失权拒绝新计划，并持久卸载。增加 AliasSlot 单调 epoch、released 墓碑、自有 managed FUSE 原子 fencing journal 与原生 resource UID/boot ID 验证；只有逐实例卸载确认后才释放别名。旧 Mount ID 请求不影响同名新 Mount。见全局 Workflow 0017 与 afs-call-completion 规格。
