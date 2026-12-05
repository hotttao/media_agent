# 0008 · 平台与应用共用会话运行模型

状态：采纳，2026-12-05。依据用户批准的 UI 对齐计划执行。

先在 ui_platform 的 Chat 中收敛状态与交互，再把平台实际使用的同一实现提取为 `packages/platform-ui-sdk`。平台与应用不维护两套状态机。

会话核心通过 API/SSE、effects 和草稿端口协作，不依赖路由、Slot、Auth Provider、业务 Job 或具体 UI 宿主。平台 L2 负责 API 适配，L3 负责 Workspace/身份边界和导航；SDK 不反向依赖 ui_platform。退出和 Workspace/身份切换销毁旧实例。

消息历史、运行与请求状态仍归后端；核心持有内存投影和 durable cursor。切换时取消旧显示流并用递增代次拒绝旧响应；A→B→A 也视为不同代次。断流不触发 interrupt。持续 Session Event 用于发现外部 Turn；显式 syncRemoteTurn 用于宿主刷新，不重复默认轮询。

输入是受控草稿，按 Session 隔离，只在提交确认成功且仍对应同一草稿时清空。失败保留草稿，不自动重试写命令。暂停恢复仅在 API adapter 明确支持时启用，沿用 expected_epoch 与稳定 operation_id。Go Relay 没有的 resume、排队消息、文件和删除能力不提供伪实现。

共享 Transcript 支持正文、结构化工具信息及未知项的安全文本回退；共享 Composer 只处理受控输入和显式提交/中断，Agent Request 通过统一组件处理。Markdown、工具 renderer、文案及业务刷新由宿主注入，不执行模型提供的 HTML，也不从聊天内容推导业务事实。
