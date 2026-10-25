# HeyRoute GPT 搜源真实验证 · 2026-10-25

本记录对应 **0.88.3**。0.88.4 的并发与等待优化另做本地调度回归，没有重复调用真实 API；此处的 22.10 秒不是 0.88.4 的速度基准。

用户明确授权使用临时 Key 测通后自行销毁。Key 仅进入本机测试进程内存；Go 集成测试从 stdin 接收，不写源码、命令行参数、配置或验证记录。测试结束后清空持有 Key 的会话。普通测试和打包不会调用真实 API。

## 协议定位

模型 `gpt-6.1-sol`，服务 `https://heyroute.ai/v1/responses`，用户日志对应分组 `codex-pro20x`。仅使用合成蓝色 JPEG 和公开商品封面，没有发送 NAS 文件、Cookie 或压缩包。

| 请求 | 实际结果 |
|---|---|
| 最小文本 Responses，stream=true/store=false | HTTP 200，完整返回 OK |
| 图片 + 严格 JSON schema + web_search + 搜索来源 include | HTTP 200，蓝色图片识别为 blue |
| 上述请求增加两个限制字段 | HTTP 400，服务端只给通用 invalid_request |
| 仅增加 max_tool_calls:3 | HTTP 400 |
| 仅增加 max_output_tokens:6000 | HTTP 200，完整 JSON 答案 |

确认当前 Key/分组不接受 max_tool_calls；不能据此断言所有 HeyRoute 分组或官方 API 都不支持该参数。

另外观察到部分 SSE：答案和搜索记录在 `response.output_item.done`，`response.completed` 的 status=completed、output=[]。修复前会丢掉有效输出。修复后只使用完整输出项，并仍要求完整结束事件。

## 完整流程

- 公开参考商品：[オリジナル3Dモデル「桔梗」](https://booth.pm/ja/items/3681787)，封面从公开 BOOTH 图片地址读取，缩成 720px JPEG。
- 给模型的名称线索：`Kikyo VRChat`；测试没有在提示里提供商品号或目标商品链接。
- 使用应用的 `searchSourceGPT`，真实联网查找商品、核验实际来源/打开记录、独立读取商品资料和图、第二阶段比较图片。
- 修复后的本轮执行约 **22.10 秒**，返回同一商品 `https://booth.pm/ja/items/3681787`，候选图确实参与比较；证据指出 KIKYO 字样、人物与服饰、店铺标识相符，仍标为需要人工核对版本。
- 本轮没有自动确认来源、绑定素材、部署 NAS 或修改 NAS 配置。

这是一个封面含可辨识文字的公开样本，验证了实际代码的连接、来源证据和图片比较流程，不是盲测准确率、全库覆盖率或速度基准。其他商店与复杂封面仍需逐项验证。

`native/source_gpt_live_test.go` 提供显式启用的集成测试；默认跳过。需要公开 JPEG 路径及 stdin Key，不在普通 build.ps1 中启用。
