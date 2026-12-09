# Memory Store 变更记录

## 2026-08-22：Memory Store 首个垂直切片

- 新增 Workspace-owned Memory Store 配置与 active/disabled 状态切换。
- `configuration` 以 JSONB 保存；可选 Credential Reference 必须属于同一 Workspace 和调用者。
- Memory Store 不读取凭据明文，写操作使用 `expected_version`。

## 2026-12-06 核心机制迁移目标（待 review）

Memory Store 从 Catalog 的连接配置描述中抽出完整业务领域；目录只保存引用。已有 external 连接的 ID/Workspace/凭据引用语义保持兼容，新增 platform_text 显式承载文本条目、历史、挂接与整理，不自动扩大权限。 本次仅更新设计，未执行代码或数据迁移。
