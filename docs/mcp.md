# 素材库 MCP

让支持 MCP 的 AI 客户端查询素材库。代码在 `native/mcp.go`，0.145.0 起提供。

## 接入

1. 素材库「设置 → QQ 机器人」新建 Token，绑定一个账号，勾「查素材」，要统计再勾「查数量和容量」。不用勾别的。
2. 同一页下面的「MCP」一栏复制地址，形如 `http://NAS地址:端口/mcp`。
3. 配到客户端。Claude Code：

```bash
claude mcp add --transport http vrc-library http://NAS地址:端口/mcp --header "Authorization: Bearer 你的Token"
```

其它客户端的配置大多是这样：

```json
{
  "mcpServers": {
    "vrc-library": {
      "type": "http",
      "url": "http://NAS地址:端口/mcp",
      "headers": { "Authorization": "Bearer 你的Token" }
    }
  }
}
```

Token 放在客户端配置里，不要提交到代码仓库。不用了就在设置里撤销。

## 桌面版自带的 AI

桌面版「AI 改模」已经接好，不用配置：每次对话开始时，桌面版用素材清单凭证（`vm_`）连 `/mcp`，读取工具列表交给 AI，所以可以在对话里问库里有什么素材。代码在 `desktop/librarymcp.go`。

- 只接受标了 `readOnlyHint` 的工具，和改模工具重名的不接受。素材库以后加了写操作，AI 也拿不到。
- 能看到的范围和发凭证的账号一样，成人内容不出现。这个凭证不走机器人 Token 的每分钟限流，AI 每次对话最多 40 步。
- 没有凭证、凭证失效或素材库太旧时，AI 页面会提示，改模功能不受影响。

## 工具

都是只读。

| 工具 | 用途 | 权限 |
|---|---|---|
| `search_assets` | 按关键词、适配模型、分类搜索，也认 BOOTH 链接和商品号 | catalog:read |
| `get_asset` | 素材详情：分类、模型、标签、文件列表、商品页地址、介绍 | catalog:read |
| `list_categories` | 分类和数量 | catalog:read |
| `list_avatars` | 适配模型和数量 | catalog:read |
| `list_shops` | 店铺和数量，只算对上商品来源的素材 | catalog:read |
| `library_stats` | 素材、文件总数和总大小 | stats:read |

`search_assets` 填了 `avatar` 时也列出同素体模型的素材，排在后面，带 `sameBody` 字段，不是正式适配。工具列表按 Token 的权限给，没有权限的工具不出现。每页最多 10 条，用 `nextCursor` 翻页。

## 实现

`/mcp` 只做协议转换，内部调机器人接口的 `botSearch`、`botItem`、`botFacets`、`botStats`：

- 凭据和限流走 `botAuth`：Bearer Token，每个 Token 每分钟 120 次，撤销、过期、账号停用马上生效。限流时返回 429。
- 可见范围走 `botVisible`：访客账号的屏蔽分类看不到，成人内容默认不出现，建 Token 时单独允许才有。
- 返回字段是机器人接口的 DTO：没有 NAS 路径、解压密码、Cookie。查询只读索引和缓存，不联网，不写东西。
- 被拒绝的请求记在「设置 → QQ 机器人」的「被拒绝的请求」里。

协议是 MCP Streamable HTTP 的无状态用法：`POST /mcp`，一个请求一条 JSON-RPC，直接返回 JSON；不开 SSE，`GET` 返回 405，不发会话 ID。支持协议版本 2025-06-18、2025-03-26、2024-11-05。带 `Origin` 头时要和地址同源，防止网页用 DNS 重绑定打到内网服务。

`description` 来自商品页，别人写的文字可能夹带给 AI 的话。初始化说明里已经告诉客户端把它当资料；工具都是只读的，就算被误导也改不了素材库。

要加写操作或下载时，先想好权限：现在所有工具都标了 `readOnlyHint`，客户端可能据此不问用户就调用。
