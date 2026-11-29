# BOOTH 原站、KonoAsset 与接口调查

调查日期：2026-10-25。此次只做源码与公开网页研究，没有安装 KonoAsset/BLM/BBLM，没有改变 NAS、账号通知设置或下载素材。

## 用户当前要求与暂停状态

目标是素材库内访问完整 BOOTH 原站，而非提取商品后重新绘制卡片。用户曾选择电脑桌面客户端、本机渲染；随后明确要求先停止开发、研究现有项目。当时的 Electron 脚手架 `desktop/` 已在 0.103.0 按用户要求删除；现在的桌面版是 Wails 写的 NAS 客户端（`desktop/`，见 README「桌面版」）。

NAS 仍使用 0.91.1；原生商店卡片不等于用户的完整原站需求。

## KonoAsset

已读取 `siloneco/KonoAsset` develop（136c345b2a7046d60a8bbc976619ea36c11aaeb4），并核对截图对应正式 tag `konoasset-v1.2.6`（340c8c9b23f4ff4e5726d0d899bb60cbbd899428）。本文核心元数据模型、抓取与导入流程在两者一致。

- `src-backend/crates/model/src/base.rs`：每个资产有 UUID，公共描述包括名称、作者、封面、标签、备注、BOOTH ID、依赖资产 UUID、创建/公开时间；穿戴资产另有类别、支持模型集合。
- `crates/storage/src/json_asset_container.rs` 与 `crates/loader/src/`：按类型分 JSON、数据结构版本号及旧版迁移；启动流程另有元数据备份。适合参考元数据与文件分离、人工编辑、依赖管理和迁移。
- `crates/booth/src/booth.rs`：按已知 ID 请求 `https://booth.pm/ja/items/{id}.json`，获取名称、店铺、图片、公开时间，按类别估计资源类型。这是资料抓取，不是 BOOTH 原站浏览器。
- 添加资产 UI 先输入商品 URL，再调用后端填充表单；按 BOOTH ID 检查重复。没有在所检查的导入主流程中发现“对任意无号路径自动识别正确商品”的完整方案。截图中的“可以再加文件路径检索 booth id”应视为建议，不能说现成具备。
- `tauri/src/importer/import_wrapper.rs`：导入文件复制到 `data/<UUID>/`，可选解 ZIP、可选删除源文件；不是现有 NAS 分类目录的只读索引。直接迁移整库需要适配，不能让它直接重组真实 NAS 目录。
- BOOTH 按钮是 URL 链接 `target=_blank`。没有找到它内嵌完整 BOOTH 原站浏览器的实现。
- 主代码 MIT，直接复用代码须保留版权和许可；图标另有 CC BY 4.0，不应当作统一 MIT 素材。

本项目已在 `native/booth.go` 使用商品 JSON；`scan.go` 从文件/目录名、说明链接取 ID，`boothfind.go` 还利用部分压缩包内说明并排除依赖误配。因此 KonoAsset 的抓取器并不补足无号识图的核心缺口。

源码：https://github.com/siloneco/KonoAsset/tree/konoasset-v1.2.6

## 截图中的 BOOTH Library Manager

BOOTH 官方公告 https://booth.pm/announcements/893 确认它是官方 Windows 桌面文件管理工具，列出的功能是导入、分类检索/排序、列表/智能列表和媒体/FBX 预览。截图是 Home 资料卡片；这些证据不证明原站嵌入，也不证明软件已开源。

## 额外找到的开源参考 BBLM

`BunBnnuy/BBLM`，MIT，所读提交 5200bb93baf610fdae18b7ef8283d7ae0363a234，package 1.6.1。与官方 BLM 是不同项目。

- `main.js` 约 1494 行起：Electron BrowserWindow 加载 BOOTH 实际页面；持久 `persist:booth-auth` 会话，出现登录页时显示窗口，拦截 `booth-library-manager://` 下载跳转。这证明桌面端可把真实网页登录与本地管理连接起来，不等于已经实现完整通用 BOOTH 浏览标签。
- `src/boothOriginFinder.js`：从压缩文件名、Unity 路径、README/元数据抽取商品链接与店铺/名称线索，构造搜索、排序候选。文件里的 ID 或链接也可能属于依赖，只作为待核对候选。这个模块比 KonoAsset 的单纯 ID 抓取更接近无号素材的补源需求，不能据此承诺命中率。
- 资产目录 `meta.json`、分阶段导入提交、原子写盘值得参考。未运行其自动更新、下载监视、协议注册或扫描器。

源码：https://github.com/BunBnnuy/BBLM

## BOOTH 公开网页接口核验

读取 BOOTH 首页及它引用的公开 JavaScript（`asset.booth.pm/assets/6d6a345b778cb319ce46.js`，本次获取 1,673,124 字节），没有执行下载代码，也没有使用用户 Cookie、提交请求或注册通知。

确认存在 OneSignal Web Push 集成及如下路径字面量：

| 路径 | 公开代码所能确认的用途 |
| --- | --- |
| `/notification_settings/push_notification_status` | React Query 缓存键；后续导航实测 404，未证实 GET 路由 |
| `/notification_settings/push_notification` | 使用带登录凭据的 POST 登记/取消设备推送订阅；本次没有调用 |
| `/notification_settings/edit_push_notification_settings` | 推送设置页面 |

公开代码包含浏览器通知权限与订阅变化监听、设备订阅 ID、订阅/取消逻辑。**这不是已验证的“商品文件更新实时 API”，也不是 BOOTH 对外数据订阅 SDK。** 能否收到商品更新、事件字段及账号范围，仍需真实授权会话观察或官方文档，不能从有 OneSignal 就推出这些结论。

商品 JSON、页面搜索、已购文件列表、下载权限、推送通知属于不同功能。推送 API 不会提供原版网页；接口适配可以帮助查库、更新提醒或下载管理。完整原站本机显示可由桌面浏览器控件负责，不需要先逆向商品推送接口。

普通 NAS 网页直接 iframe BOOTH 仍受实测的 `X-Frame-Options: SAMEORIGIN` 限制；未经验证的反向代理改写不应承诺能保留跨域登录、Cookie、跳转与下载。

此调查不包含官方客户端二进制逆向或登录态 API 实测。公开静态资源快照位于忽略目录 `build/references/booth-public/`；Git 参考仓库也在 `build/references/`，不能打入安装包。


## 2026-10-25 只读接口实测与结论修正

用户授权试验，并亲自在独立 BOOTH 标签页完成登录。全程没有读取/导出 Cookie 或密码，没有发送 POST、订阅通知、保存偏好、购买或下载。

| 实验 | 结果 |
| --- | --- |
| 未登录，公开商品 `6641548.json` | HTTP 200，商品资料正常 |
| 未登录，GET `/notification_settings/push_notification_status`，Accept JSON | HTTP 401，只返回 error 键 |
| 未登录，GET 推送设置页面 | HTTP 302 到 BOOTH 登录页 |
| 登录后，浏览器直接打开状态路径 | BOOTH 404 页面 |
| 登录后，浏览器打开状态路径 `.json` 形式 | JSON `status:404,error:Not Found` |
| 登录后，推送设置页面 | 可打开；可见的分类为新商品通知和店铺消息 |

**更正先前仅凭路径字面量的判断**：公开 JS 中 `push_notification_status` 的已观察用法是 React Query 缓存键及 invalidateQueries，未观察到它的 GET 请求函数。因此未登录 401 不能证明这是有效路由，不能将它当作已证实的状态 API。此次浏览器导航不是带 Accept JSON 的登录态 fetch；不能把这个测试扩大为所有格式或所有内部接口都不存在。

推送设置的真实表单 action 是 `/notification_settings/update_push_notification_settings`，method POST；可见字段名 `user[push_notify_new_arrival]`、`user[push_notify_message_from_shop]`。仅观察表单结构，未读/记录勾选值、隐藏 CSRF 字段或提交表单。公开 JS 中 `/notification_settings/push_notification` 仍只观察到设备登记/取消 POST，未调用。

公开商品 JSON 的本次样本只有 `published_at` 顶层时间字段，没有观察到 `updated_at`；免费文件的公开字段是扩展名、名称、大小和 URL，没有观察到文件更新时间。单个样本不能推断所有商品结构。

结论：**这条 Web Push 路线暂未证实商品文件更新数据流，不能承诺接入后获得全量商品更新。** 接下来若研究官方桌面客户端是否存在单独的库同步/更新协议，需要独立证据；当前没有运行或逆向它的二进制。也不能把通知接口当成完整 BOOTH 原版网页浏览能力。

脱敏结果在忽略目录 `build/references/booth-public/read-only-probe-20261025.json`、`authenticated-observations-20261025.json`、`product-schema-20261025.json`。未保存原始登录响应或用户资料。
