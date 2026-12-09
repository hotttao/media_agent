# 核心协作机制沿事实所有权迁移

状态：2026-12-06 提出；2026-12-09 按授权实施 AFS 与 Agent Call 的边界，其余机制仍为 proposed。具体实施与验证范围见各 Domain/Workflow 和落地计划。

AFS、call_agent、Teamwork、Memory Store 和 Builder Mode 沿现有限界上下文落地：Control 拥有共享资源授权、记忆内容、协作项目与配置变更提议；Gateway 拥有 Agent Call、协作会话关联及结果交付；Agent 继续独占 Turn、执行交互请求、消息与事件。AFS/FUSE 是文件系统提供方或协议适配器，不因此新增五个业务服务。

否决把参考平台整个 control-plane 移入 Gateway：这会让 Gateway 同时成为内容、配置、Turn 和授权的事实源，推翻已有服务分工。也不把 Agent Call 当成 Conductor Job：Agent Task 已提供可靠执行接入，Agent Call 只增加委派关系与结果交付；媒体工作流仍归 media_workflow。

现有同 Workspace 的 Teamwork Topology 与新跨 Workspace 的 Teamwork Project 并存，各有独立版本。Builder 的 Change Proposal 属于受控业务命令，不复用执行期 Agent Request；批准事实与成功应用事实分开持久化，执行不能靠聊天标签或浏览器再次在线保证。

边界一旦写入数据和公开协议，迁移成本很高。后续实现按 capability matrix 与领域/Workflow 文档逐项推进；现有部署、资源 ID 与权限事实不因本设计自动改变。
