# AFS 与 call_agent 运行说明

当前实现复用 Control、Gateway、现有 Agent Runtime 和 runtime controller。AFS 管理入口来自 `idl/media_control/afs_sharing.proto`，内部实例执行来自 `idl/media_agent_gateway/afs_runtime.proto`，外部提供方协议来自 `idl/external/afs/afs.proto`。业务后端是 Go；Python 仅扩展既有 Agent Runtime 的确定 Turn 消息与提交查询契约。

## 数据库与发布顺序

1. 按既有迁移机制执行 Control `000029_afs_sharing`、Gateway `000017_agent_calls` 和 `000018_agent_call_cancellation`。旧绑定 ID、配置和已存在 Session 不重编码。
2. 更新 Agent Runtime，提供按 Turn 查询消息、暂停返回 423 和按 Task 幂等键查询已接受提交的接口。
3. 更新 Gateway/Control。AFS 默认关闭；call_agent 复用既有 Task relay、dispatcher 和后台扫描，managed Agent MCP 开启时注册工具。
4. 配置外部 AFS、共享后端及 runtime controller，最后开启 AFS。先在新 Workspace 验证，再受控升级已有 workload target。

已有 workload target 是冻结配置；开启 `agent_afs` 不会自动改写旧 target。当前没有原地升级 AFS profile 的管理入口，启用后应先用新 target 验证；已有 target 需单独受控迁移，不能删除数据库行强制升级。普通重启或扩缩容不会更新冻结的 AFS 配置。

## AFS 配置

Control 与 Gateway 的 local/dev YAML 已提供默认关闭的 `agent_afs` 块；其他环境应添加同样的配置。共享环境只配置一个外部 AFS 提供方：

```yaml
agent_afs:
  enabled: true
  environment_id: local-docker
  controller_address: afs-controller:9100
  runtime_controller_address: afs-controller:9100
  filesystem: media-shared
  base_path: /data/afs
  image: media-afs:core-test
  storage_claim: ""  # Kubernetes 必须填独立 RWX PVC
  gateway_credential: ${AGENT_AFS_GATEWAY_CREDENTIAL}
  key_version: v1
  fuse_port: 9101
```

`controller_address` 是 Control 可达地址，`runtime_controller_address` 是 FUSE sidecar 可达地址；不填后者时使用前者。environment_id 必须与可信 runtime/placement 一致，Gateway 还需开启 agent_runtime、agent_workload。Control 需开启 agent_workload 并设置持久 `CONTROL_SECRET_KEY`；该密钥加密目录凭据，更换密钥需要另行迁移已有密文，key_version 不是自动轮换器。

环境变量对应 `AGENT_AFS_ENABLED`、`AGENT_ENVIRONMENT_ID`、`AGENT_AFS_CONTROLLER_ADDRESS`、`AGENT_AFS_RUNTIME_CONTROLLER_ADDRESS`、`AGENT_AFS_FILESYSTEM`、`AGENT_AFS_IMAGE`、`AGENT_AFS_STORAGE_CLAIM`、`AGENT_AFS_GATEWAY_CREDENTIAL`、`AGENT_AFS_KEY_VERSION` 和 `AGENT_AFS_FUSE_PORT`。仍需现有服务内部凭证及 `MEDIA_CONTROL_URL` / `MEDIA_AGENT_GATEWAY_URL`。

外部 AFS 和 FUSE gRPC 使用当前提供方的私网明文协议，仅部署在受限运行网络，不通过公网入口暴露。`X-AFS-Gateway-Credential` 与内部服务凭证独立；普通管理响应不包含目录密钥。Gateway 从可信 native instance 解析 sidecar 地址，不接受用户提供运行 endpoint。

## 镜像和共享后端

AFS 提供方固定为：

```text
ghcr.io/neutree-ai/afs@sha256:da2c601754469cc3070f52eec5d3bc5e2c0f6abca0ab6690631e1674b2e6844b
```

FUSE 运行镜像需要包含仓库的 `afs-sidecar` 包装器，不能直接把原提供方镜像填入 image。包装器仅清理挂载根中的残留 FUSE，再执行原 afs-fuse。

在仓库根构建：

```bash
docker build -f media_runtime_controller/Dockerfile.afs -t media-afs:core-test .
# 也可用本机 Go 构建同一包装器，省去拉取 Go builder 镜像：
harness/tools/agent_afs_integration/build-sidecar.sh media-afs:core-test
```

发布时把包装镜像推到运行环境可达的镜像仓库，并在 Control 配置和 runtime controller 私有允许列表中使用相同的固定版本。

外部 afs-controller 持久保存自己的数据库；它的最小配置如下，进程命令为 `afs-controller /etc/afs/controller.toml`：

```toml
[server]
listen = "0.0.0.0:9100"
[storage]
db_path = "/var/lib/afs/controller.db"
```

Control 会注册/校验名为 filesystem 的 local 后端，其 base_path 必须为 `/data/afs`。所有 FUSE sidecar 的 `/data/afs` 必须指向同一共享存储，不能以各容器独立目录替代。

### Docker

Linux 宿主需 `/dev/fuse` 和共享 mount propagation。runtime controller 私有 policy 在现有字段上增加：

```json
{
  "AFSImage": "media-afs:core-test",
  "AFSBackendRoot": "/var/lib/media-agent/afs-backend",
  "AFSControllerAddress": "afs-controller:9100"
}
```

示例是增量字段，不替代已有环境、网络、镜像、数据库等 policy。若 controller 本身运行在容器内，AFSBackendRoot 和 Runtime Root 需以同一宿主绝对路径挂入，mount propagation 必须支持向宿主与 Agent 传播。生产环境先验证挂载传播，不用扩大 Agent 权限来绕过失败。

controller 为每个 Agent 创建独立 FUSE sidecar，共用 Agent network namespace，监听 9101；Agent 本身保持无特权，仅 rslave 接收 `/mnt/afs`，不接触 `/data/afs` 后端。sidecar 绑定 Agent 容器 ID 和 generation，Agent 重建后重新装配。

### Kubernetes

更新 `media_runtime_controller/deploy/crd.yaml` 与 `rbac.yaml`，controller 需要管理自己的 ConfigMap。设置 controller 的 `RUNTIME_AFS_IMAGE`、`RUNTIME_AFS_STORAGE_CLAIM`、`RUNTIME_AFS_CONTROLLER_ADDRESS`，与目标 Spec 一致。

AFSStorageClaim 必须是独立的 RWX PVC，不能复用 Agent 私有 workspace PVC；所有 Pod 必须访问同一后端。集群需允许 FUSE sidecar 的 `/dev/fuse`、特权及 Bidirectional mount propagation；Agent 只接收 HostToContainer 挂载传播。当前已验证 Kubernetes 资源与权限装配测试，尚未在真实集群做 FUSE 验收。

## Agent 工具

工具只提供给已验证的 managed Agent。示例参数对象：

| 工具 | 参数示例 | 完成证据 |
|:---|:---|:---|
| platform__share_folder | `{"name":"requirements"}` | 查询目标挂载 observed_state=mounted |
| platform__grant_access | `{"name":"requirements","target_workspace_id":"<id>","access":"read_only"}` | 接收方挂载 mounted 后读取 `/mnt/afs/requirements` |
| platform__unshare_from_all | `{"name":"requirements"}` | 所有当前实例卸载，目录进入 revoked |
| platform__call_agent | `{"target_workspace_id":"<id>","prompt":"读取需求并总结","request_key":"review-1","background":true}` | 保存 call_id，再查询确定结果 |
| platform__get_agent_result | `{"call_id":"<id>"}` | final 的固定 Turn 结果；waiting_input 不是终态 |
| platform__cancel_agent_call | `{"call_id":"<id>"}` | 取消可能先返回 settling，最终结局以查询为准 |

AFS 工具只操作当前 Workspace 拥有的共享；接收挂载仍验证目标管理权，不能因为获得 Grant 就修改别人的 Workspace。当前支持同组织、经显式 InvocationGrant 授权的跨用户调用；子执行身份与原始发起人独立记录。前台默认 poll、最多等 25 秒；后台默认 automatic，结果作为持久输入交回原父 Session。get_agent_result 不消费结果；没有 consumed 或持久 tool_result 回执能力。

`request_key` 在父 Session 内稳定，同键不同参数冲突。嵌套调用结果等待总结 Turn 完成；无关后续聊天不覆盖结果。父暂停保留交付，恢复后使用原 Task ID 重试；取消未知提交只查询原幂等键，不重新执行。

## 状态与恢复

- 共享创建返回 pending，后台实际创建与挂载后才有 mounted；不能拿 HTTP 成功当作文件可读证明。
- 创建响应丢失时进入 unknown，不自动再次 CreateDir。管理者使用 ResolveDirectory 提交确切 provider directory_id/access_key，经校验后加密关联；普通响应不会返回 key。
- 实例缺失、世代不匹配或多副本部分失败时保持 pending/error；旧实例的 ready 不用于当前实例。
- 撤销拒绝新计划发放凭据，继续卸载，未确认时保持 revoking。`revoked` 不表示文件删除或旧 key 永久失效，也不能撤回已读到进程内存的字节。
- 共享名和挂载别名在撤销后仍保留，当前没有释放/复用接口。Project Grant、Web 文件浏览、物理删除、Memory Store 和 Teamwork 不属于本阶段。

## 可重复验收

在专用 PostgreSQL 测试库运行，DSN 不应指向生产数据：

```bash
MEDIA_GATEWAY_CALL_TEST_DSN='<gateway-test-dsn>' \
MEDIA_CONTROL_AFS_TEST_DSN='<control-test-dsn>' \
go test ./media_agent_gateway/... ./media_control/... ./media_runtime_controller/...

MEDIA_CONTROL_AFS_TEST_DSN='<control-test-dsn>' \
go test ./harness/tools/agent_afs_integration -run TestControl -count=1

MEDIA_AFS_DOCKER_TEST=1 MEDIA_AFS_SIDECAR_IMAGE=media-afs:core-test \
go test ./harness/tools/agent_afs_integration -run TestLive -count=1 -timeout=3m
```

TestControl 使用独立临时 schema，验证真实 Hertz 路由、生成 HTTP client、权限、密钥隔离、创建 unknown 恢复与多实例收敛；运行端口受控。TestLive 使用实际外部 Rust AFS、Docker runtime controller 和两个真实 FUSE sidecar，验证共享字节、只读拒写、重启恢复和卸载；Agent 容器使用文件操作 fixture，不代表真实模型推理验收。call_agent 的 HTTP/MCP 组合测试使用实际 HTTPRuntime 适配器与受控运行端，验证暂停竞争、needs_input、自动交付和取消；尚未以真实模型进行 AFS + call_agent 联合推理验收。

## 跨用户调用授权与 Workspace 退出

本次补充迁移：Control 000030；Gateway 000019、000020、000021。先部署支持新私有协议的 Control/Gateway/runtime controller，再开放跨用户调用管理；无需修改已有 AFS profile。

目标 Workspace 管理者通过 `POST /api/v1/workspaces/{id}/invocation-grants` 授权。例如 `{"subject_type":"user","subject_id":"<initiator-user-id>","expected_revision":0}`；也支持 workspace 或同 organization 类型。organization 授权表示组织内显式公开可调用，不把已有公开阅读设置自动扩大为执行权限。查询使用同路径 GET；撤销提交同 subject、`revoke:true` 与当前 expected_revision。重新授权会更新 revision，旧委派会话不会复活。

调用工具参数不变，目标仍使用稳定 Workspace ID。原始调用人仅能经 Call 取结果，不能直接查询目标 owner 的子 Session/Task。嵌套调用保留原始 initiator/root Workspace，并要求有效显式授权，不借中间 Agent 的 owner 权限或原调用者的隐式私有权限扩权。

删除先 `GET /api/v1/workspaces/{id}/lifecycle` 获取 Workspace version，再 `DELETE /api/v1/workspaces/{id}?expected_version=<version>`。返回 202；轮询 lifecycle：deleting 表示等待调用与挂载清理，retiring 表示清理已完成、等待计算实例退出，deleted 表示完成并保留墓碑。Workspace 的配置版本不是 lifecycle 使用的 Workspace version。

owner 明确失去团队访问许可时自动 access_suspended，撤销调用与共享挂载；Auth 临时错误只重试。当前没有自动恢复或 fence 解封入口，重新加入团队不会恢复旧授权。

计算回收保留 Workspace 文件、共享后端和数据卷。Docker 持久 retired state 拒绝旧 Ensure；Kubernetes 保留 retired CR/零副本 StatefulSet，等待 Pod 消失，防旧写入重新拉起。AFS 创建 unknown 或取消 outcome unknown 需要先恢复原操作事实，不提供强制跳过屏障的删除。
