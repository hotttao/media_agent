# Teamwork 项目完整实现规格

依据 agent-platform HEAD `21a74767b29e61eec7f430d1ac76b4b4ffdad9e8` 的 routes/teamwork、services/teamwork、services/db/teamwork 及 call_agent 的 roster fallback；遵循全局 Workflow 0012 和 harness/contributing/architecture.md。保留已有同 Workspace Topology，扩展现有 Project/Roster。

## 能力映射与完成条件

| 源能力 | 目标归属 | 契约 |
|:---|:---|:---|
| Project CRUD/brief | Control/teamwork Project | 名称/说明 CAS 更新，稳定 coordinator；创建键同载荷幂等、异载荷 409 |
| roster-candidates/participants | Control/teamwork Roster | 同组织、当前 owner 权限、显式 invoke 资格；跨 owner 接收确认；分页游标不能漏扫描；候选不等于已加入 |
| 自动项目 share、member mount、teardown | Control/teamwork + afs_binding Workflow | 持久资源意图、稳定 team-{project ID} alias；成员挂载同意独立于名单确认；失败保留 degraded/unknown 并重试，不删资源事实 |
| sessions/register/chat | Gateway/teamwork_runtime Run/SessionLink | 创建键幂等绑定 coordinator Session；历史 Session 注册必须验证 owner、Workspace、唯一 Run 归属；成员 Link 随 Call/Task 事务自动落库 |
| task scoped call_agent | Gateway/agent_call + teamwork_runtime | 从当前父 Session 查可信 Run；当前 Project/roster 约束项目内调用；普通授权目标仍可按独立权限调用；提示词不提供授权；不隐式授予 foreign invoke |
| project changes | Control Outbox → Gateway Inbox/projection | 独立 project ID/version，不占 topology_id；单调、幂等、归属不可变；阻止未提交到 Agent 的新项目输入，保留已接受 Turn/Call 及结果 |
| timeline/shared files | Gateway Run/Call 投影、Control AFS 读模型 | 原始 initiator 与执行 owner 权限分别保留；只读子会话只返回所属 Call 结果/授权事件，不借项目读取目标私有完整历史 |
| 管理与接入 | ui_platform、platform-go-sdk | 项目/成员/挂载同意/资源状态、协调聊天与时间线；SDK 复用生成 client；UI 复用平台会话组件 |

上述八项全部属于本目标，不能把 Project 元数据 API 完成视为完整 Teamwork。实际模型推理与适配器组合分别记录证据。

## Control 模型与 API

Project 沿用 000031 的身份与逻辑状态，资源状态独立表示 none/pending/ready/degraded/unknown/releasing/released。请求共享的 Project 删除先 deleting，资源撤销屏障后 deleted；不请求共享的元数据项目可直接 deleted。旧 Project Grant 项目保持有效。

增加创建 request_key/request_hash（owner/key 唯一，可空兼容旧调用）、shared_enabled/shared_binding_id/resource_state/resource_version/error_code；成员保存 mount_consent 及 mount_id。稳定 member ID 不复用，退出/重入重新确认和同意。Project 与名单变更同事务写独立 teamwork_project_outbox；资源观测更新使用独立 CAS，不伪造新的名单版本。

公开 API 在现有 TeamworkProjectService 增加 UpdateProject、ListRosterCandidates；候选响应含 Workspace ID/名称、owner、运行状态、own、当前 callable。内部 GetProjectContext 仅内部 acting-user；返回经当前权限过滤的 Project、成员与资源引用，不返回模型或目录密钥。后续 Run 创建要求协调员 owner 当前具有项目管理权；普通参与者查看项目不能创建协调员 Run。

所有跨服务协议先改 IDL，生成 model/client/router，handler 绑定→Command→Workflow→响应。SQL 仅 repository，外部授权/副作用不在本地事务内。

## 共享资源 Saga

Create(shared=true,request_key) 原子写 Project/协调员名单/资源意图/Outbox。后台扫描先用固定 alias 与请求键创建/找回 AFS share，再授予 Project Grant；仅对 coordinator 与已明确同意的 active member 建立挂载。其他成员保留 needs_consent，不冒充 mounted。成员移除即时使 Plan 失效；对账释放原 mount，拒绝旧 ID 影响新代次。Project 删除撤销专属 share 并等待目录 revoked/挂载 released 后完成删除，保留字节和会话历史。

AFS 无配置/后端不兼容/目标离线显示可恢复错误。unknown 创建结果沿 AFS 既有显式恢复；不能自动再分配物理目录。多个项目/普通共享的挂载不可互相卸载。

## Gateway 运行与准入

Run 保存 Project/组织/owner/coordinator/创建名单版本/创建键及协调员 Session。SessionLink 唯一绑定 Session 到 Run；coordinator/member、稳定 member ID、来源 Call、父 Session 由服务端校验，禁止任意客户端伪造 member Link。

创建 Run 事务写 Run/预备 Session/Link；聊天事务写稳定 AgentTask/Outbox，启动与事件订阅复用既有流程。call_agent 事务写 Call/子 Session/Task/Execution/member Link；授权使用当前 Control invoke 决策，保持原始 initiator/root/execution 身份。当前 Run/project/roster 查询与 Outbox projection 协作，身份或投影不明时拒绝新项目工作，不把断线当删除。

项目事件通过独立 Inbox 单调应用。删除/移除阻止未受理的新项目工作，不取消已提交 Turn；显式取消仍走 AgentCall。Run close 不删除 Project；项目删除仍能在原 owner 权限内查询保留的 Run/Call 历史。

## 验证

隔离 PostgreSQL 下证明同键并发创建/异载荷冲突、CAS 编辑、候选组织/授权过滤、跨 owner 确认与挂载同意分离、专属共享 Saga 部分失败/unknown/重启/退出。生成 HTTP client 覆盖 Run/Session 注册/聊天、伪造 scope/Link 拒绝、当前名单与 invoke 撤销、嵌套调用与自动 Link 原子性、Inbox 乱序/重复和暂停恢复。实际 Runtime/FUSE 组合证明资源实际就绪和调用结果；UI/SDK 执行各自架构、类型与交互检查。完成时逐项核对本表，未完成项保留在 plan。
