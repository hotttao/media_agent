# Teamwork 项目管理与协作

Teamwork 是跨 Workspace 的平台级页面，入口 `/teamwork` 与 Workspace 切换菜单并列，不保存 Workspace Profile、不占某个 Workspace Slot。`?project=&run=` 只保存选择身份；切换 principal/project/run 销毁旧运行状态与请求，草稿只在当前运行的内存中。

L2 `domains/teamwork` 拥有公开协议适配、项目表单、名单与资源查询。L3 `pages/teamwork` 组合 Auth、Workspace 候选、项目管理、协调会话及 Call 时间线；L2 不导入其他业务域。协调会话复用 platform-ui-sdk 的 Session Runtime/Transcript/Composer/Request Card，通过 L3 注入既有 Chat API 并覆盖提交端口。发送先写 Project Chat Task，等待该 Task 的真实 Turn 或终态；等待期间可取消 Task，重试沿用原输入键。不能直接调用普通会话发送接口绕过项目准入。

创建表单包含自有协调员 Workspace、名称、任务说明、专属共享目录选项；创建请求键对同一提交保持稳定。项目选择后读取当前版本，编辑和成员操作携带 CAS；409 刷新事实并保留可见错误，禁止自动覆盖他人修改。删除前显式确认，deleting/releasing 显示资源退出中，保留历史。

名单候选分页消费服务端已授权结果，own/can_invoke 与状态仅作展示。添加、接收确认、移除与挂载许可是独立命令。只有实际接收 owner 可签挂载同意；界面不把名单确认视为挂载授权。资源状态持续刷新，未 ready 不提供新 Run/发送入口，失败保持原因与刷新入口。查看到项目不代表可以协调，非 coordinator owner 仅显示参与名单与接收许可。

Run 列表可创建新协调会话、选择已有 Run、显式关闭；关闭不删除会话或取消已提交工作。时间线以 Call ID 展示成员、执行状态、版本及当前委派结果，不读取成员私有完整历史；不将跨 owner 的 Session ID 变为普通 Chat 跳转。

桌面使用项目列表、详情/名单、运行会话与时间线的弹性网格；窄屏改为单列并允许各区独立展开。空、加载、失败、无权限均有明确文案与重试；刷新不丢弃当前输入。秘密不进入 URL、本地存储或日志。

验证：协议适配测试覆盖项目 Chat 只走 Task、幂等键与终态、取消/Abort；组件场景覆盖独立许可与 stale CAS；Playwright 覆盖创建/成员/运行/时间线与窄屏。

2026-12-10 实际浏览器验证创建/成员/Run/委派/关闭/删除、历史保留和 390/1440px 布局；SDK 与当前权限边界的证据见 [验收记录](../../review/teamwork-projects.md)。时间线展示助手文本结果及截断标记，不把内部传输 JSON 当作用户结果正文。
