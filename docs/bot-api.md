# QQ 机器人接口（Coopanion 素材库协议 v1）· 素材库实现说明

契约以 Coopanion 拓展仓库的 `docs/API.zh-CN.md` 为准；本文只记素材库这边怎么实现的、和契约里留给服务端决定的地方。代码在 `native/botapi.go`（认证、Token、info / search / items / facets / stats、管理）、`native/botshare.go`（shares、下载路由、spells）、`native/botfree.go`（freebies）。0.82.0 起提供。

## 路径与认证

- 接入地址用 **NAS 内网 HTTP**（`http://内网IP:监听端口/`，设置页按本机网卡和 `-listen` 端口算出，跳过 docker0 / br- / veth 虚拟网卡），机器人那边打开「允许内网 HTTP」。机器人、NapCat、素材库在同一台 NAS 上，不经外网 HTTPS 入口。`deliveryUrl` 跟着机器人请求用的地址走，所以也是内网 HTTP。

- 接口：`<服务地址>/api/coopanion/v1/…`；NapCat 取文件：`<服务地址>/coopanion-download/<票据>`。
- 只认 `Authorization: Bearer <Token>`。这两个前缀在 `authMiddleware` 里单独分流：不读 Cookie、不要 `X-VRC-Request` 头，handler 自己逐个请求验证；网页登录的 Cookie 带过来也是 401。
- Token 在「设置 → QQ 机器人」由管理员创建（`/api/bot-admin`，要管理员登录和 CSRF 头）：`vrcb_` + 256 bit 随机（base64url），只存 SHA-256，明文只在创建时返回一次。可设名称、绑定账号、scope、有效期、是否允许成人内容；可撤销。存在应用数据目录 `bot.json`（不进资源库备份）。
- 每次请求都检查：Token 没撤销没过期、绑定账号存在且没停用、scope 够。限流：每个 Token 每分钟 120 次，超了 429（`Retry-After: 30`）。
- 可见范围：沿用绑定账号——访客的屏蔽分类照样屏蔽；**成人内容默认不出现**（创建 Token 时勾「也能看到成人内容」才出现，对成员 / 管理员账号也一样）。

## 各接口的服务端约定

- **info**：capabilities 只列 Token 有 scope 的；`share` 还要求同时有 share:create 和 share:revoke、账号非访客且有「下载原文件」权限；`spell` 同理。
- **search**：`query` 是商品链接或商品号时，只认 Booth 号 / 已确认来源对得上的素材（`match: "source"`）；否则所有词都要出现在素材名、分类路径、店铺、商品名、标签里（`match: "keyword"`，不做模糊匹配）。按入库时间新到旧。`category` 用 facets 返回的 id（树路径，如 `0/单模型适配 Single/Maya`），也接受不带根编号的相对路径。游标绑定 Token 和筛选条件，换了条件 400 `bad_cursor`。索引没建好 503 `index_not_ready`。
- **素材编号**：items/:id、shares、spells 的 itemId 除了素材库内部编号（搜索结果里的 id），也接受 BOOTH 商品号——正好对上一个看得到的素材（Booth 号或已确认的 BOOTH 来源）才用，对上多个 409 `ambiguous`。spells 返回的 itemId 原样给回请求里的值。
- **items/:id**：只读已有索引和应用数据目录里缓存的 BOOTH 介绍；不联网、不补图、不写说明、不读压缩包。介绍截到 2400 字，文件最多 20 条（文件 id 为 `f0`、`f1`…，只是序号）。
- **search 的 `family=1`**（0.147.0）：填了 `avatar` 时也列出同素体模型的素材，排在后面，带 `sameBody {from, scale, note, group}`。不带这个参数时行为不变。MCP 的 `search_assets` 总是带上。
- **facets**：`kind` 是 avatars、categories 或 shops（0.145.0，只算对上商品来源的素材）。categories 的 id 是树路径（`根编号/相对路径`，不含 NAS 绝对路径），label 是「A / B / C」；数量只算当前可见的素材。按数量多到少。
- **stats**：sizeBytes = 可见素材的文件条目（授权根 + 素材目录 + 文件名）去重后的大小之和；不含预览图；不是磁盘占用。
- **freebies**：复用「浏览免费鸡蛋」（BOOTH 上 VRChat 标签、价格上限 0、最新排序），同一页缓存 10 分钟。
  - 时区 **Asia/Tokyo**（BOOTH 的限时免费都按日本时间写）。`today` → `dateMeaning: available_checked_on_date`（今天检查时还免费，不是今天新上架）；缓存跨过日本时间零点会重读。`latest` → `dateMeaning: latest`。
  - `publishedAt`、`endsAt` 一律 null（列表里没有可靠的时间）。列表价格为 0 记 `freeStatus: free`（BOOTH 算商品价格时不算免费版本，标价 0 就是没有收费档位）。
  - `category` 只接受 BOOTH 的 3D 分类名（3D衣装、3Dキャラクター…）。BOOTH 连不上 503 `upstream_unavailable`，不返回空列表。不导出账号的 BOOTH 登录或已购清单。
- **POST shares**：
  - 全部分类都可以（0.83.1 起去掉了「允许机器人提供的分类」）；账号要非访客、有「下载原文件」权限、看得到这个素材。`shareAllowed` 一律为 true。
  - **只支持单个文件的素材**（`item.Files` 正好 1 个），不现场打包；多文件、只有图片 → 409 `not_single_file`。超过 `maxBytes` → 413。
  - SHA-256 现算（同一文件按路径 + 大小 + 修改时间缓存）；7 秒内算不完 → 409 `preparing`，后台接着算，用同一个幂等键再请求即可。
  - `expiresInSeconds` 1～120，约束**开始下载**的时间；开始后 30 分钟内可以续传（Range），一张票据最多 6 次 GET（HEAD 不算）。
  - `deliveryUrl` = 请求的 scheme + Host（+ `X-Forwarded-Prefix`）+ `coopanion-download/<票据>`，和机器人用的服务地址同源。票据 256 bit 随机，只存摘要。
  - 幂等：同一个 Token + 幂等键 + 同样内容 → 原结果（同一个 id）；内容不同 → 409 `idempotency_conflict`。票据明文只在内存里：应用重启后重放，还没开始下载的会换一张新票据（同一个 id），已经开始下载的 → 409 `share_unavailable`。
  - 下载时每次都重新检查：票据没撤销、在期限内；Token 没撤销；账号还在、非访客、有下载权限；素材还在、还看得到；文件是授权根目录下的普通文件（不跟随跳出根目录的符号链接）、大小和修改时间没变（被换掉 → 409 `file_changed`）。第一次 GET 计入账号的每日下载额度和操作记录。
- **DELETE shares/:id**：生成它的账号或管理员可以撤销；重复撤销照样 200。
- **POST spells**：复用 `spell.go`（`accountStore.createSpell`）：四个两字词、7 天有效、多人可用；访客念咒语时照旧按自己的可见范围检查，念成功后单素材 7 天可下载。同样要账号非访客、有下载权限、看得到这个素材。幂等记录（含咒语原文，用于重放）存在 `bot.json`；操作记录和日志只写咒语编号（`spell_…`）。没有单独撤销咒语的接口。

## 下载免费鸡蛋（0.83.0，`native/botfreedl.go`）

按 Coopanion 的 `FREEBIE-DOWNLOAD-HANDOFF.zh-CN.md`。能力：`freebiePreview`（freebies:read）、`freebieDownload`（freebies:download，且账号非访客、有「上传」权限）。

- **GET freebies/<商品号>**：`boothId`、`title`、`shop`、`productUrl`、`freeStatus`（free / partial / none）、`priceLabel`、`images`（≤6，`url` / `thumb`）、`variations`（`name`、`price`、`currency: JPY`、`free`、`soldOut`、`files`[`id`、`name`、`sizeLabel`]，只有免费档位有文件）、`description`（≤1200 字，不可信文本）、`downloadAccountReady`、`downloadTargetReady`、`downloadCategory`、`inLibrary`、`itemIds`。商品资料同一个商品 10 分钟内不重复读。只读，不排队。
- **POST freebies/downloads** `{boothId, fileIds[1..20], idempotencyKey, audience}`：
  - 账号要在「BOOTH 已购与免费鸡蛋」连好 BOOTH（否则 409 `account_not_ready`）。
  - 排队前不走缓存，重新读商品 JSON，选中的每个文件都要在当前价格为 0 的档位里（否则 409 `no_longer_free`）。
  - 下载位置：已绑定这个商品、唯一的独立素材文件夹（放进去，不建子目录）→ `suggestDownloadDir` 预选的分类 → 账号的默认下载位置；都没有 409 `target_not_ready`。不接受机器人给的路径或下载地址。
  - 返回任务视图（同 GET）；幂等键绑定 Token + 商品 + 文件集 + audience，重放返回同一个任务的当前状态。
- **GET freebies/downloads/<jobId>**：只给创建它的账号看。`status`：queued / downloading / indexing（下完了，等重新扫描入库）/ ready（`itemId` + `files`）/ failed（`code`：account_not_ready、storage_full、upstream_unavailable、download_failed、interrupted、not_visible）。另有 `progress`（files、done、bytes、totalBytes）、`category`（分类名，不含路径）。下载记录只在内存里，素材库重启后没入库的任务报 `interrupted`，要重新发起。

## 管理与审计

- 「最近被拒绝的请求」：接口返回 4xx / 5xx 时记下时间、Token 名称、方法、路径（取文件的票据不记）、状态、错误码和说明，内存里最近 50 条，同时写日志。

- 「设置 → QQ 机器人」：Token 列表（最近使用、到期、撤销）、新建、接入地址、最近 100 条文件票据和咒语（可撤销票据）、按幂等键查处理记录（机器人显示「结果未知」时用；不显示咒语原文）。
- 操作记录（设置 → 账号 → 操作记录）里，绑定账号名下会记「机器人「名称」为 QQ group:… 准备发送 / 生成咒语」，下载开始时记一条下载。
- `bot.json` 里的票据、咒语记录和幂等记录保留 14 天。
