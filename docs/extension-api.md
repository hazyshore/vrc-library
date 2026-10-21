# RipperStore 扩展接入 · 素材库查询协议 v1

素材库 0.70.0，2026-10-21。**素材库侧已实现；扩展 1.5.2 尚未接入，尚未在真实 NAS 联调。** 本次只改素材库仓库，扩展仓库保持只读。

> **0.71.0 新增（协议版本仍为 1，只加不改）**：批量查询 `POST /api/extension/lookup-batch`；结果新增 `otherProducts`；`info` 新增 `batch_lookup` 能力、`maxBatch`、`nameMatch`；管理员可在「设置 → 浏览器扩展」关掉查询或不给访客用，此时返回 403 且带 `"disabled": true`。见文末「0.71.0 新增」。

## 第一阶段的范围

按商品链接查询当前账号可见的本地素材；没有准确来源匹配时，可以传入商品名称，粗略查找素材标题、压缩包名、已确认来源名称及已有 BOOTH 缓存中的商品名。所有数据来自本地索引，不联网抓商品页、不触发搜图或补资料、不写绑定、贡献分或素材文件。

“未找到可见匹配”不等于确定缺少。素材可能未补来源、名称不同、索引尚未刷新，或当前账号无权查看。名称相同也不等于内容、模型适配或版本相同。对比范围取决于扩展实际收集了哪些商品，不代表整个论坛或商店目录。

## 认证与请求边界

- 沿用素材库已有登录会话。GET 查询允许管理员、成员与访客；访客的成人内容和屏蔽分类仍由服务端过滤。查询本身不要求 BOOTH 绑定、下载、上传权限。
- 未登录、过期或停用返回 HTTP 401；权限拒绝返回 403。不得把这些错误显示成“素材库没有”。
- 本阶段没有新增 token、配对或关闭认证的开关，也不读取/导出 Cookie 值。会话失效后需重新登录素材库。
- 不放开任意 Origin 或新增 CORS 响应头。扩展后续应从自己的后台服务工作线程请求用户配置的素材库基址，单独限定主机权限和允许的 API，不能复用论坛请求代理作为任意 NAS 代理。
- 扩展当前 manifest 没有 NAS 主机权限或连接设置。跨扩展上下文携带会话、SameSite/第三方 Cookie 设置及断线体验，需在客户端接入时实测；**现有 Go 会话测试不代表 Chrome 扩展已连通**。若会话方案在目标浏览器受限，再单独实现可撤销、限权的配对凭据，不能改成传账号密码或放宽全局 Cookie/CORS。
- 素材库基址使用用户信任的 HTTPS，可为 NAS 内网地址。商品 URL 则继续复用 `canonicalSource` 的公开 HTTPS 商品限制。两种地址用途不同。
- 接口仅支持 GET；成功与业务错误响应不缓存。未知扩展路径返回 404。接口认证仍先经过全局权限中间件。

## `GET /api/extension/info`

需登录。响应示例（字段值为真实协议定义）：

```json
{
  "protocolVersion": 1,
  "libraryVersion": "0.70.0",
  "authentication": "session",
  "readOnly": true,
  "capabilities": ["source_lookup", "name_lookup", "item_links"],
  "platforms": ["booth", "gumroad", "jinxxy", "payhip", "itch.io", "other_https"],
  "maxLimit": 50
}
```

`other_https` 表示其他公开 HTTPS 商品页可以规范化并比对已保存的 URL，不表示能自动抓该站、下载文件或识别其所有 URL 别名。

## `GET /api/extension/lookup`

| 参数 | 规则 |
| --- | --- |
| `url` | 可选，完整商品 URL（与 `name` 至少提供一项）；也兼容现有纯 BOOTH 数字号 |
| `name` | 可选，原商品名；最多 256 个 Unicode 字符，规范化后至少 2 个文字或数字 |
| `limit` | 默认 20，范围 1–50 |
| `offset` | 默认 0，范围 0–1000000 |

建议扩展同时提交 `url` 和 `name`，避免链接未收录时无法按名称兜底。无效 URL 即使附带名称也返回 400，不会悄悄忽略链接错误。未提供名称时不从 URL slug 猜商品名。

例如（登录素材库后在同源页面调用；这只是 API 示例，不是已实现的扩展代码）：

```js
const query = new URLSearchParams({
  url: 'https://shop.booth.pm/en/items/1234567',
  name: 'Cute Dress for Maya',
  limit: '20'
});
const response = await fetch('api/extension/lookup?' + query, {
  credentials: 'include'
});
if (!response.ok) throw new Error('查询失败：' + response.status);
const result = await response.json();
```

### 匹配状态与优先级

| `status` | 含义 | `matches` |
| --- | --- | --- |
| `confirmed_match` | BOOTH 号或已确认来源链接匹配 | 返回所有准确来源匹配的本地素材，不混入名称猜测 |
| `candidate_match` | 没有准确匹配，但存在未排除的来源候选 | 先返回来源候选，再返回名称线索；逐条看 `matchKind` |
| `name_match` | 仅名称粗略匹配 | 显示“疑似已有，待核对”，绝不能显示成准确入库 |
| `no_visible_match` | 当前可见索引中无匹配 | `matches: []`，可列入“可能缺少” |

BOOTH 语言路径、店铺子域统一为 `https://booth.pm/ja/items/数字`；Gumroad 按完整店铺域名与 slug 区分。已排除候选不算来源匹配，但素材仍可独立按名称找到。名称匹配保留模型和产品数字，统一大小写、全半角、空格/下划线/标点、假名及常见版本号差异；支持长名称包含、词序差异和少量拼写差异。**名称打分不是内容哈希、图像比对或拥有概率。**

同一商品可以有多个模型/版本，本接口不自动禁止或跳过下载。结果按匹配类型、名称分、名称和 ID 稳定排序；扫描或来源修改后结果可能变化，分页不提供快照隔离。

### 响应示例

下列素材和 ID 仅为示例：

```json
{
  "protocolVersion": 1,
  "source": {"platform": "booth", "url": "https://booth.pm/ja/items/1234567"},
  "name": "Cute Dress",
  "status": "name_match",
  "matches": [{
    "itemId": "example-item",
    "name": "Cute_Dress_Maya_v1.0",
    "kind": "pair",
    "matchKind": "name",
    "matchedName": "Cute_Dress_Maya_v1.0",
    "nameScore": 86,
    "categoryRef": "0/单模型适配 Single/Maya/衣服 Clothes",
    "categoryLabel": "单模型适配 Single/Maya/衣服 Clothes",
    "avatars": ["Maya"],
    "versions": ["1.0"],
    "fileNames": ["Cute_Dress_Maya_v1.0.zip"],
    "fileCount": 1,
    "thumbnailUrl": "thumb?id=example-item&n=Cute_Dress_Maya_v1.0.png&w=320",
    "libraryUrl": "?item=example-item"
  }],
  "total": 1,
  "offset": 0,
  "limit": 20,
  "hasMore": false,
  "scanning": false,
  "indexUpdated": 1792540800
}
```

- `source` 顶层是规范化后的查询商品；每条匹配可选的 `source` 则是该素材现有的已绑定/已确认来源。名称线索可能对应另一个商品，仍需核对。
- `matchKind` 为 `confirmed / candidate / name`；只有 `name` 带 `matchedName` 和 `nameScore`。返回原名称便于检查模型及版本，版本清理只影响搜索。
- `versions` 仅从本地标题、文件名提取显式 `v1.0 / Ver1.0` 等线索，不推断实际包内版本；无法提取时空数组。`avatars` 沿用已有分析结果，可能尚未识别完整。
- 准确来源匹配证明的是库中存在关联记录，不证明文件完整或已购买。客户端仍需看 `kind`、`fileCount` 等信息：`image` 可能只有预览图，`pack` 是图片素材包，`extracted` 是解压文件夹，不能统一当作已有完整压缩包。
- `fileNames` 仅给文件基本名，最多 20 个；`fileCount` 为实际文件条目数。`versions` 最多 20 个；不含说明正文、密码、候选证据或 NAS 绝对根路径。
- `categoryRef` 为现有目录引用（保留根目录编号），`categoryLabel` 是可见分类的相对层级；同名多根目录不能只凭展示文字选择上传目标。
- `thumbnailUrl` 可缺省；有值时仍需素材库登录会话。以用户配置的素材库基址解析相对 URL，不能拿当前论坛地址解析。
- `libraryUrl` 同样相对素材库基址。0.70.0 已实现 `?item=<ID>` 打开详情，独立于首页当前筛选。详情继续检查当前权限；未登录时先登录，再重新打开原链接。
- `total` 仅计当前可见且当前返回类别的匹配，翻页越界仍保留状态/总数；不要只看当前页数组是否为空。
- `indexUpdated` 是索引时间（未知为 0），`scanning` 表示扫描/等待导入。503 表示尚无可用索引；已有旧索引时照常查询并带扫描状态，不能当实时完整目录。

### 错误处理

响应为 HTTP 错误码及 `{ "error": "说明" }`：400 参数错误、401 未登录/会话失效、403 无权限、404 未知接口、405 方法不支持、503 索引未准备。网络失败、TLS 错误、接口不存在或旧版本服务器响应不能转成 `no_visible_match`。

## 已有分类和上传接口

| 能力 | 可复用 | 后续缺口 |
| --- | --- | --- |
| 分类 | `/api/tree` 的 `path`、子树及数量，按账号过滤 | 扩展连接设置、保留根引用、本地名单与在线名单区分、断线保留 |
| 模型 | `/api/avatars`；管理员配置的模型别名见现有设置接口 | 对可见模型/别名输出做专用适配与权限审核，不能直接向扩展搬整个 settings |
| 资源种类 | 现有 `/api/subplan` 分类方案 | 扩展配置映射和版本/缓存约定 |
| 传文件 | `/api/upload/start`、`chunk`、`finish`、`cancel` 的既有分块流程 | 扩展无任意本地文件读取；需用户授权选择文件或另行设计传输能力 |
| 商品绑定 | upload/start 的 `booth` 可选字段，既有来源候选/人工确认流程 | 多平台来源、批次素材分组、合集共享文件和幂等协议另行设计 |

现有上传属于需要上传权限的写入，仍需要 `X-VRC-Request`；查询接口不会授予上传权限。Chrome 的 Windows `actualPath` 不是 NAS 路径，发送“已下载”元数据不代表文件已入库。现有同名同大小跳过是传输规则，不是内容哈希证明。

## 扩展客户端下一步

1. 增加用户配置的可信素材库基址、最小主机授权和连接检查；在后台独立实现仅允许上述 GET 的连接器，验证实际登录会话行为。
2. 从主题/商品页取得完整商品 URL 与原商品名，展示四种状态、封面及多个本地版本，提供素材详情入口。错误独立展示，用户始终可继续下载。
3. 对实际收集的商品逐项查询、限制并发、允许取消，汇总“准确已有 / 待核对 / 可能缺少”；**本版本没有全站抓取、批量任务或缺失清单界面**。
4. 分类同步和文件上传分阶段实现并验收；不自动改名、合并、删除、确认来源或取消下载。

本次验证包括本地 Go API/权限/匹配回归和浏览器详情链接回归；不把它们当作 Chrome 扩展真实联通、NAS 部署或实际文件入库的证明。

## 0.71.0 新增

### 已确认是别的商品的素材不算「疑似已有」

查询带了商品链接时，如果某个素材已经绑定 BOOTH 号或已确认来源、且不是查询的这件商品，即使名字很像也**不再出现在名称匹配里**，只计入顶层的 `otherProducts`（同名但已确认为别的商品的可见素材数，0 时省略）。扩展可以据此提示「库里有同名的其他商品」，但不要显示成已有。只按名称查（没有 `url`）时无从判断，照常列出。

### `POST /api/extension/lookup-batch`

一次查多个商品，减少请求数。需要素材库登录会话和 `X-VRC-Request` 请求头（和其他 POST 一样；只读，不需要上传等权限，访客可用）。

```json
{
  "queries": [
    {"url": "https://booth.pm/ja/items/1234567", "name": "Cute Dress"},
    {"name": "Fairy Wings"}
  ],
  "limit": 5
}
```

| 字段 | 规则 |
| --- | --- |
| `queries` | 1–50 个，每个和单个查询的 `url` / `name` 规则相同 |
| `limit` | 每个查询最多返回几条匹配，默认 5，范围 1–20；不影响 `total` |

响应：`results` 和 `queries` 一一对应。正常的项和单个查询的响应结构相同（`offset` 恒为 0，需要更多再用单个查询翻页）；某一项参数不对时，那一项是 `{"error": "说明"}`，不影响其他项。整个请求格式不对、个数超限返回 400；索引没准备好返回 503。

```json
{
  "protocolVersion": 1,
  "results": [ {"status": "confirmed_match", "...": "..."}, {"error": "名称需要至少两个有效文字或数字"} ],
  "scanning": false,
  "indexUpdated": 1792540800
}
```

### `info` 新增字段

- `capabilities` 多了 `batch_lookup`；`maxBatch` 为批量上限（50）。
- `nameMatch`：管理员设的名称匹配灵敏度。`normal` 容忍少量拼写差异；`strict` 只认名字一样或整段包含；`off` 不按名称找（结果只会是准确匹配、候选或未找到）。

### 被管理员关闭

「设置 → 浏览器扩展」里关掉查询，或关掉「访客也能用」后访客请求时，`info`、`lookup`、`lookup-batch` 都返回 **403** 和 `{"error": "...", "disabled": true}`。扩展应显示「管理员关闭了查询」，和未登录（401）、网络错误分开，不能当作「库里没有」。

### 使用记录

素材库记下每个账号最近一次使用、今天和累计查了几个商品（批量里的每一个都算）、浏览器名称，只在内存里，供管理员在设置页查看；不记查询内容。
