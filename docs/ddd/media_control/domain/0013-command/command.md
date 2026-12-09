---
name: command
description: Workspace 指令定义与模板指令本地覆盖
dependencies:
  - workspace
  - agent_catalog
related_workflow:
  - approved_change_application
  - agent_metadata_update
---

## 一句话职责

Command 拥有 Workspace 本地可复用指令及模板指令的本地启停选择，不是任意 Shell 执行入口。

## 边界

### 做什么
- 管理本地名称、类型、Prompt 来源、启停和版本。
- 提供本地优先、模板后备的有效指令投影；模板仅允许禁用或 fork。
- 为用户明确确认的 Metadata Selection 提供版本。

### 不做什么
- 不拥有模板和 Prompt 库原始内容；不执行 Runtime 命令，不绕过工具权限。

## 能力清单

| 能力 | 说明 | 对外接口/函数 |
|:---|:---|:---|
| 本地定义 | create/get/list/update/delete | 待 IDL 定义，当前尚无业务实现 |
| 启停 | 本地行或模板覆盖选择 | 待 IDL 定义 |
| fork | 固定模板版本复制为本地定义并记来源 | 待 IDL 定义 |
| 有效投影 | 按明确选定的模板版本合并 | 待内部查询契约定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 核心不变量 |
|:---|:---|:---|:---|
| WorkspaceCommand | 定义、PromptSource、版本 | 一项本地指令 | Workspace 内规范名称唯一；inline/固定库版本引用互斥 |
| TemplateCommandOverride | 模板/名称、disabled、revision | 一项本地选择 | 不得修改模板正文或跨 Workspace |

同名 local 遮蔽 template；删除 local 后恢复模板投影。按名启停先确定来源；批准中固定来源和版本，不能执行时换成后来出现的同名定义。模板升级不等于用户确认了新正文；显式选版本再发布 Metadata Release。

## 领域事件

| 事件 | 产生条件 | 关键载荷 | 消费方 |
|:---|:---|:---|:---|
| WorkspaceCommandChanged | 定义/覆盖提交 | id、workspace_id、version | 资源目录投影 |

定义编辑不自动修改已有 Session；明确选择才触发现有 Metadata Update。

## 数据模型

目标新增模型，尚未实施。

### `workspace_commands`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| id | uuid | 稳定 ID |
| workspace_id | text | 归属 |
| name | text | 规范 slash 名，不含路径或控制字符 |
| command_type | text | 受控类型 |
| prompt_source | jsonb | inline 或 prompt_id/version |
| disabled | boolean | 本地启停 |
| version | bigint | 并发版本 |
| origin_ref | jsonb nullable | fork 的模板/指令/版本 |

UNIQUE(workspace_id,name)；定义、历史和 operation receipt 同事务。

### `template_command_overrides`

| 字段 | 类型 | 含义 |
|:---|:---|:---|
| workspace_id | text | 归属 |
| template_id | text | 选定模板 |
| command_name | text | 模板指令名 |
| disabled | boolean | 本地选择 |
| revision | bigint | 选择版本 |

联合主键(workspace_id,template_id,command_name)。模板版本正文归 Agent Template，不复制为另一份可变真源。

## 能力详细说明

更新/删除只允许 local 来源，模板操作明确返回冲突，提示 fork/disable。Catalog 编辑、引用检查、选择组合与发布通过应用 Workflow 协调，不允许 service/command import 同层其他 service。Builder 和普通配置入口共用这些用例。

## 关联关系

依赖现有 Agent Template、Prompt 的版本查询端口；参与批准应用与元数据更新；UI 只展示已授权的有效投影。
