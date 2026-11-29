# 机器人 HTTP API

QQ、Discord、Telegram 及其他服务端程序均可使用此接口。当前协议版本为 `1`。创建凭据和选择平台见 [机器人接入指南](robot-integrations.md)。

调用方应核对目标会话和合法接收范围。创建下载票据或咒语、发送附件及转发查询结果，应符合相应素材授权和平台条款。 [使用边界与免责声明](usage-notice.md)

## 认证与请求示例

接口前缀为 `api/bot/v1/`，接在素材库服务地址之后。例如服务地址是 `https://library.example.com/vrc/`，能力查询的路径就是 `/vrc/api/bot/v1/info`。请求头为 `Authorization: Bearer <专用 Token>`，JSON 请求另外带 `Content-Type: application/json`。现有 Coopanion 插件可继续使用 `api/coopanion/v1/`。两个入口共享权限、限流和幂等记录。

以下 PowerShell 示例读取已经存入进程环境变量的 Token。请把示例域名换成自己的服务地址。

```powershell
$base = 'https://library.example.com/vrc/'
$api = [Uri]::new([Uri]$base, 'api/bot/v1/').AbsoluteUri
$headers = @{ Authorization = "Bearer $env:VRC_LIBRARY_API_TOKEN" }

$info = Invoke-RestMethod -Uri "${api}info" -Headers $headers -MaximumRedirection 0
$info.capabilities

$query = [Uri]::EscapeDataString('Maya 连衣裙')
$page = Invoke-RestMethod -Uri "${api}search?query=$query&limit=6" -Headers $headers -MaximumRedirection 0
if ($page.items.Count -gt 0) {
    $id = [Uri]::EscapeDataString($page.items[0].id)
    Invoke-RestMethod -Uri "${api}items/$id" -Headers $headers -MaximumRedirection 0
}
```

在 Linux 或容器中也可用 `curl --fail-with-body -H "Authorization: Bearer $VRC_LIBRARY_API_TOKEN" 'https://library.example.com/vrc/api/bot/v1/info'` 验证连接。

`info` 返回 `protocolVersion`、`libraryVersion`、`authentication`、`serverTime`、`capabilities` 和 `audienceChannelPattern`。例如具有「查素材」权限的 Token 会看到 `search`、`detail` 和 `facets`。`audienceChannelPattern` 表示当前服务端接受的发送平台标识格式。

## 接口与权限

下表路径均相对于 `api/bot/v1/`。

| 方法与路径 | 所需 scope | 用途 |
| --- | --- | --- |
| `GET info` | 有效 Token | 核对协议与可用能力 |
| `GET search` | `catalog:read` | 查可见素材。支持 `query`、`avatar`、`category`、`family=1`、`limit` 和 `cursor`。 |
| `GET items/{id}` | `catalog:read` | 按内部素材 ID 取得详情、已确认来源和文件元数据 |
| `GET facets?kind=avatars` 或 `kind=categories` | `catalog:read` | 列出模型或分类。分类用结果里的 `id` 筛选。 |
| `GET stats` | `stats:read` | 统计当前可见素材、文件数量和逻辑容量 |
| `GET freebies` | `freebies:read` | 查 BOOTH 免费商品。支持 `period=today` 或 `latest`。 |
| `GET freebies/{boothId}` | `freebies:read` | 预览商品各档位、免费文件及入库条件 |
| `POST freebies/downloads` | `freebies:download` | 将当前免费档位的选定文件排队下载到素材库 |
| `GET freebies/downloads/{jobId}` | `freebies:download` | 查询自己账号创建的任务，取得入库结果 |
| `POST shares` | `share:create` | 为可见的单文件素材签发临时文件票据 |
| `DELETE shares/{id}` | `share:revoke` | 撤销文件票据 |
| `POST spells` | `spell:create` | 为可见素材生成可在素材库内兑换的魔法咒语 |

- 搜索响应包括 `items`、`total`、`nextCursor`、`asOf` 和 `scanning`。`limit` 为 1–10，默认 6。保持筛选条件并原样传回 `nextCursor` 可读取下一页。
- BOOTH 商品号或官方商品链接可用作 `query`。只有 `match: "source"` 表示已确认来源匹配。读详情时使用搜索结果的 `item.id`。
- 免费商品的「今天」按日本时间计算。入库下载还要求绑定非访客账号，具备上传权限，且该账号已连接 BOOTH。素材库复核零元档位，并选择既有商品目录、推荐分类或默认下载位置。
- 文件和咒语要求绑定账号为非访客并具备原文件下载权限。文件分享能力 `share` 在创建和撤销两个权限都可用时出现。机器人还需自行校验当前请求人与接收会话。

## 写入请求

写入接口使用 `audience` 记录平台和会话来源。`channel` 为必填项，接受 `qq`、`discord`、`telegram`、`matrix` 等符合 `^[a-z][a-z0-9_-]{0,31}$` 的标识。`conversation`、`userId` 和 `messageId` 传平台事件中的字符串标识，分别最多 128 字。数字 ID 也应以字符串传入，例如 Telegram 的 `"-1001234567890"`。机器人负责确认这些标识来自当前授权会话。

下例是 Discord 机器人调用 `POST shares` 的请求体。内部素材 ID、幂等键和接收信息需取实际值。每次新的明确请求使用不同幂等键，格式是 **64 位小写十六进制**。生成键时可纳入平台、会话、消息标识和操作类型。结果未知时应查询业务状态或使用原来的幂等键核对同一请求。

```json
{
  "itemId": "asset_example",
  "mode": "file",
  "expiresInSeconds": 120,
  "maxBytes": 104857600,
  "idempotencyKey": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "audience": {
    "channel": "discord",
    "conversation": "123456789012345678",
    "userId": "123456789012345679",
    "messageId": "123456789012345680"
  }
}
```

- **文件**返回 `id`、`deliveryUrl`、`fileName`、`sizeBytes`、`sha256`、`expiresAt` 等字段。机器人取回 `deliveryUrl` 的文件后，用目标平台的附件接口发送。该同源地址使用短期票据，沿用 `coopanion-download/` 路径，支持 HEAD / Range，无需附带机器人 Token。票据最长 120 秒内开始下载，开始后允许短时续传。请把票据当作秘密处理。
- **咒语**的 JSON 请求体为 `{itemId, idempotencyKey, audience}`。成功时返回 `spell`、`expiresAt`、`unlockSeconds` 等字段。访客登录素材库后兑换，仍受分类和内容可见性限制。
- **免费文件入库**的 JSON 请求体为 `{boothId, fileIds, idempotencyKey, audience}`，其中 `fileIds` 从预览接口取得，一次可选 1–20 个。返回任务 `id` 后，用 GET 查询状态。只有 `ready` 表示文件已入库。

## 错误与限制

错误返回 JSON `{"error":"说明","code":"稳定错误码"}`。401 表示 Token 无效或已失效，403 表示权限不足或账号停用，404 表示记录不存在或当前账号不可见，409 表示冲突或暂未准备好，413 表示文件大小超限，503 表示索引或上游服务暂未就绪。每个 Token 默认每分钟最多 120 次，收到 429 时按 `Retry-After` 等待。只在 HTTP 成功后才把空查询结果当作「未找到」。
