
### 前台回执跨运行端验证

`receipt_runtime_fixture.py` 仅在本机测试进程暴露 ACP 边界替身，使用实际 Runtime Session service、DAL 和 HTTP 回执路由，不发起模型推理。准备隔离 PostgreSQL 后：

```bash
PYTHONPATH="$PWD/media_agents" \
MEDIA_AGENTS_TEST_DB_URL='postgresql+asyncpg://postgres@127.0.0.1:32768/postgres' \
media_agents/.venv/bin/python harness/tools/agent_afs_integration/receipt_runtime_fixture.py
# 另一终端：
MEDIA_AGENT_RECEIPT_RUNTIME_URL=http://127.0.0.1:32871 \
MEDIA_GATEWAY_CALL_TEST_DSN='postgres://postgres@127.0.0.1:32768/postgres?sslmode=disable' \
go test ./media_agent_gateway/biz/workflow/agent_call -run TestForeground -count=1
```

未设置 Runtime URL 时使用可控 HTTP 提供方覆盖错误回执和 404；设置后以实际 Runtime/PostgreSQL 覆盖 recorded 不创建父 Task、丢响应/无 offer 的终态回退和无结果超时关闭。测试 fixture 不进入产品运行镜像。AFS live 测试同时覆盖释放后新目录复用同 alias、迟到旧 epoch 拒绝和 sidecar 重启后拒绝旧命令。
