# Project Grant、别名释放与前台消费回执

本轮完整范围为以下三项；不能以只增加状态枚举或关闭自动交付代替完成。

## 能力映射

| 参考能力 | 目标上下文/Domain/聚合 | Workflow | 状态 |
|:---|:---|:---|:---|
| Teamwork roster/shared share | Control/teamwork/Project+Roster；afs_binding/Grant | Project 成员治理与共享挂载对账 | covered |
| mount/unmount 后重新选用同名挂载 | Control/afs_binding/AliasSlot；Runtime managed FUSE | 版本化卸载屏障与别名释放 | covered |
| consumeAgentCall 前台结果消费 | Gateway/agent_call/ForegroundClaim+Delivery；Runtime/tool result receipt | 确定结果前台交付与自动回退仲裁 | covered |

## Project Grant

保留既有 Topology，不将其成员改成跨 Workspace。新增权威 Project 与稳定 Workspace roster，管理权基于协调员 Workspace 所属组织/团队和 Project owner。跨用户成员先由管理者提议，再由接收 Workspace owner 确认；同 owner 可直接确认。成员加入不自动挂载。

Grant(project) 要求资源 owner 与 Project manager 权限、同组织。Available/Mount/Plan 每次检查 active Project、当前 active roster、接收 Workspace 管理许可、双方当前 owner 授权和后端环境。成员移除、退出、项目删除与 owner 失权立即拒绝新计划，再由已有扫描持久卸载。保留 Project 墓碑与稳定 member ID；不伪造字符串 project_id 或静态允许列表。完整 Teamwork Run/协调会话不是本项的替代实现或先决排期。

## 别名释放

Control 为 Workspace/name 保留单调 AliasSlot epoch；挂载旧 revision 与 alias epoch 分离。释放先将旧挂载置为 revoked/releasing，向所有可信当前实例发送更高 epoch 的 unmount，确认卸载及运行端 fencing 后才解除唯一占用。新挂载取得下一 epoch，旧挂载/共享记录保留审计；已撤销的 owner share 名称也可在挂载释放收敛后重新创建新资源。

原 AFS 协议没有原子 epoch 校验，不能仅在 Gateway 调用前检查版本。新增自有 managed FUSE gRPC 适配层，使用每别名串行处理和持久 high-water journal，先写 epoch/revision，再调用原提供方；迟到低版本命令直接拒绝。请求绑定原生 resource UID，重建实例不能接收旧 UID 的命令。状态目录仅 sidecar 可见，重启保留 journal；共享字节与原提供方代码不改。失败保持 releasing，不能靠删除数据库索引绕过。

## 前台持久回执

有可信 parent Turn 的前台调用使用 foreground_with_receipt；同一调用仍可超时后自动交付。Call 受理事务持久建立 ForegroundClaim，在等待期间阻止自动派发。返回确定结果前提供固定 receipt token、Call/revision 与父 Session/Turn；返回本身不记 consumed。

Runtime 只从真实 tool_result 事件提取该 token，将其与 Message/Event 在同一事务持久保存。提取发生在输出截断前，不从普通 assistant 文本或 GET 构造回执。Gateway 用只读内部协议查询证据：recorded 才 consumed；parent Turn 仍运行则等待；同一受锁查询确认 Turn 已终态且无回执才允许自动回退。Runtime 拒绝终态后的迟到工具事件，ACP 响应前排空先前通知；因此回退不能和晚到前台接收同时成立。

已有 automatic Task 一旦提交，不再将同一结果作为新的前台消费结果返回；普通 get_agent_result 保持 peek。扫描/崩溃恢复复用 claim、token、result revision 和父 Task ID。needs_input 与 final 分别有不可变通知，不互相消费。

## 分层与验证

业务模型在现有 teamwork、afs_binding、agent_call 与 runtime_session；跨域及外部副作用由 workflow 协调。先 IDL 后生成 Go client/server model；HTTP DTO 不进入 workflow；原生 FUSE 适配属于 runtime controller。数据库事务不包外部 Auth/gRPC 调用。

必须证明：真实项目跨 owner 授权与移除/删除收敛；成员未同意/跨组织/无接收管理权拒绝；同名安全复用与旧 unmount/new mount 并发、运行端重启后 fencing、实例代次变化；前台 consumed 后无自动输入、丢响应后自动回退、running 无凭证不误消费、长输出截断不丢回执、进程重启与迟到事件不能双交付。运行各变更服务全量测试、必要 race、架构与类型检查，并通过实际 FUSE 适配器组合验证。

### 内核卸载屏障

managed FUSE 同时验证提供方 inventory 与 `/proc/self/mountinfo`。提供方已移除记录但内核仍挂载时，不确认 released、不向残留挂载叠加新 mount；持续不收敛或原生变更结果未知会封锁后续变更并要求 sidecar/provider 一起重启。运行端自动重启保留 journal、清理所有残留挂载层后，再用原 epoch/revision 重试确认，旧提供方先退出，避免异步旧操作越过新代次。其他仍有效的挂载由持续对账恢复。
