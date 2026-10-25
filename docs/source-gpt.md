# GPT 搜源（HeyRoute，0.88.4）

在「以图搜源 → 自动搜图」选 **GPT 搜源（HeyRoute）**，展开设置填写自己的 HeyRoute API Key。模型默认 `gpt-6.1-sol`，推荐「标准 Responses」，Key 已保存时留空表示保留。地址固定为 `https://heyroute.ai/v1/responses`，配置只允许管理员读写，不把已有密钥发送到任意输入的地址。

选一个没有来源的素材，点「图搜这个素材」。不需要 Docker 或 Google 验证窗口；先单项检查效果和服务商用量，目前没有恢复全库批量入口。最终仍需人工核对图片、作者和适配版本后确认来源，不自动绑定或改名。

## 搜索与核对

1. 本地封面生成 720px 缩略图，发送缩略图、素材名、最多五个文件名和相对分类线索。GPT 读取完整封面的文字、水印与设计，优先用日文原名和目标域名检索 BOOTH、Gumroad、Jinxxy、itch.io、Payhip。
2. 要求返回前实际打开商品详情页；链接须出现在 API 的实际搜索来源、引用或完整 `open_page` 记录里，并符合既有来源链接规则。仅模型输出的链接不采信，最多六个候选。
3. 素材库独立读取真实商品资料和图片，沿用公网访问及图床限制，不接受模型指定的任意图片 URL。取得的候选图与本地封面一起交给 GPT 比较；明显不同的候选不加入本轮结果，同款、可能同款、无法判断分别写明理由，没有图则说明未完成图片核对。已有的排除状态保留。
4. 勾选「我已核对商品图、作者和适配版本」，再点「确认来源」。

每项最多两次模型请求；没有候选或没有可比较图片时不发第二次。联网次数通过提示词要求最多三次，但没有参数级硬上限，服务商实际调用次数可能更多；按实际模型、图片和工具用量计费，不承诺单项价格。客户端不自动重发付费请求。

## 0.88.4 等待与并发优化

候选商品资料和封面最多三路并行读取，仍等待所有读取结束后再比较图片。汇总按原候选顺序，商品、图片和比较编号对应关系不变；保留全部候选、原 HTTP 超时、图片尺寸与质量、BOOTH 请求节奏、图片解码并发限制、来源校验和二次模型判断。没有换模型、修改提示词或跳过核对。

最后一项完成后直接生成结束状态，去掉原先额外 5 秒的收尾等待；两项之间的请求间隔保留。面板显示「识图并联网搜索 / 读取候选商品及封面 / 核对候选图片」及本轮用时，复用已有轮询，不因显示进度多发 API 请求。

多候选和慢图片场景可减少串行等待；单候选或模型联网占主要耗时的场景，收益可能较小。此次仅验证本地调度与结果一致性，没有再使用已结束授权的临时 Key，没有新的真实准确率或端到端速度对比，不能承诺固定秒数或全库准确率。

## 0.88.3 真实修复

已使用用户授权的临时 Key 实测当前 `codex-pro20x` 分组：模型名正确，图片、JSON 输出和联网工具可用；单独添加 `max_tool_calls` 即返回 HTTP 400，单独添加 `max_output_tokens` 则正常。0.88.3 所有模式均不发送 `max_tool_calls`，默认标准模式保留 `max_output_tokens:6000`；「Codex 兼容（无输出限制）」仅额外省略输出长度限制，可能增加输出费用。旧配置和模型名保留，不自动切换模式。

HeyRoute 部分流式响应在 `response.output_item.done` 给出完整输出，在 `response.completed` 里给 `output:[]`。现在缓存完整输出项，仅在收到完整结束事件且结束包缺少输出时还原答案和搜索记录；完整结束包本身有输出时优先使用它。不会把 delta、断流、失败或拒答当作成功。

公开「桔梗 / KIKYO」封面完整跑通搜索、真实商品资料读取、候选图比较，正确返回 BOOTH 3681787；这是本机线路单样本，不能外推全库命中率或 NAS 网络情况。详见 [真实验证记录](source-gpt-live-verification.md)。

## 凭据与错误

- 应用 Key 存 NAS 私有数据目录 `source-gpt.json`，原子写入、权限 0600，不回显、不进普通备份；模型或模式更改时 Key 留空保留，清除按钮才删除。任务运行时不能改配置。
- 不发送压缩包、解压内容、NAS 绝对路径或 BOOTH Cookie。点击搜图会把封面及上述线索交给 HeyRoute，由它转发给模型；联网查询也会使用这些线索。
- 错误提示包含失败阶段、HTTP 状态和可识别的固定错误分类/参数名。非 200 最多读取 64KiB，不回显原始错误、任意代码、密钥、图片或路径；未知原因只显示状态。
- 断流、不完整输出、拒答、缺少实际来源、商品资料全都无法读取等均记为失败，不伪装成无结果。认证、额度、限流或请求不兼容会停止任务，不悄悄替换模型。
- 0.88.0 未保存 HTTP 400 原因；0.88.1 补诊断，0.88.2 的兼容模式曾同时省略两个限制字段。0.88.3 已用真实请求分别确认拒绝字段，并修复流式输出和打开页面证据。升级前的旧失败信息不会自动重算，需再搜一次。

接口：管理员 `GET /api/source-gpt` 返回 `baseURL / model / mode / hasKey`；`POST {model?,mode?,key?,clear?}` 保存，mode 只接受 standard / codex。搜索复用 `/api/source-search` 的 `engine:"gpt"`，候选缓存和人工确认接口不变。

参考：[HeyRoute 客户端](https://heyroute.ai/help?collection=connect-clients&page=openai-compatible-client)、[协议兼容](https://heyroute.ai/help?collection=developers&page=protocol-compatibility)、[工具与 JSON](https://heyroute.ai/help?collection=developers&page=tool-calling-structured-output)、[图片输入](https://heyroute.ai/help?collection=developers&page=image-file-input)、[流式返回](https://heyroute.ai/help?collection=developers&page=streaming-timeouts)。
