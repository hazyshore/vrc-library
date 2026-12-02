# VRC 素材库 · 会话交接（2026-10-26 整理）

新会话先读这份，再按需查 `CHANGELOG.md`（版本记录）和 `GUIDE.md`（识别规则、功能与构建说明）。`README.md` 是仓库首页。
这里只记「现在是什么样、哪些地方容易踩坑」；按版本的实现细节和验证记录看 CHANGELOG 与 git 历史（`git log -p -- HANDOFF.md`）。

## 1. 现状

- **1.0.3**（2026-12-02）：桌面版 AI 改模的「照图找件」「捏脸工作台」「AI 设置」同排显示。

- **1.0.0**（2026-11-29）：Windows 桌面版、飞牛 fnOS 与 Docker 正式发布，继续沿用公开的版本清单和 Docker 签名公钥。Live2D 看板娘设置提供官方 SDK 下载入口与部署者自行安装 Core 的说明。

- **0.165.0**（2026-11-29）：三种安装默认查询 GitHub Releases 的发布清单，Windows 起始页也可检查客户端。Docker 官方镜像默认配备签名更新启动器。公开源码从清理后的快照起始，公开包的 Live2D Core 由部署者按许可自行配置。

- **0.164.0**（2026-11-29）：新建库的管理员引导可沿用现有分类或创建所选模板目录，设置页也可单独打开模板。「直播模式」使用原账号配置，按素材及屏蔽分类过滤，恢复工具和整理建议入口。积分照常入账，直播时隐藏飘字。

- **0.163.0**（2026-11-29）：新增首次设置与新手引导，Windows 桌面工具单独介绍。新建库默认开启 BOOTH 补充和回收站删除，已有库读取已保存的设置。精简规则覆盖促销和新增适配标记，应用于本地原名及 BOOTH 商品名。内置 Unity 插件 0.27.10 移除层级窗口的三角面数统计。

- **0.162.0**（2026-11-29）：Windows 托盘新增搭配图和 AI 改模。桌面端接收 WebView2 主页面连接失败事件，打开本地恢复页，提供重试、切换素材库及桌面工具入口。

- **0.161.0**（2026-11-28）：Docker 新版弹窗支持管理员「更新并重启」。更新包须经发布者签名。Compose 启动脚本检查新版启动状态，失败时回退程序。启用、打包和签名步骤见 `docs/app-updates.md`。

- **0.160.0**（2026-11-28）：关于页手动检查和登录后的自动更新弹窗使用部署者配置的 HTTPS 版本清单。Docker 可通过 `compose.app-update.yaml` 挂载独立程序并沿用原镜像。配置和回退方法见 `docs/app-updates.md`。

- **0.159.0**（2026-11-28）：以图搜源只提供 AI 搜源和 Google 识图 API。AI 搜源由管理员填写 Responses Base URL、模型和密钥，旧默认地址需要重新配置。「关于」页提供开发者 GitHub 和爱发电链接，三种 README 共用内置品牌按钮。

- **0.158.0**（2026-11-28）：通用机器人入口为 `api/bot/v1/`，旧 Coopanion 入口与它共享凭据、限流和幂等记录。写入可记录 QQ、Discord、Telegram 或自定义平台标识。实际收发消息由机器人适配器处理。

- **0.157.0**（2026-11-28）：Coopanion 的 VRC 素材库 World 源码位于 `extensions/cortico-world-vrc-library/`。构建通过 `COOPANION_ROOT` 找宿主源码和工具。设置页提供内置接入指南和 HTTP API 文档，机器接口仍使用 `api/coopanion/v1/`。插件构建、类型检查、52 项本地测试和设置页到 API 的浏览器验证通过。

- **0.153.1**（2026-11-28）：AI 捏脸查询按网格报告完整计数和续页，比较走只读键名清单；工作台读取完整权重快照。工程内的 AI 工具也需更新。

- **当前本地版本 0.148.84**（2026-11-25）：管理员可在网盘导入弹窗启用自动导入。运行在 Windows x64 / Linux x86-64 的服务从百度 CDN 下载固定版本 bdpan，校验发行包和可执行文件，保存在素材库私有目录，重启时复用。托管组件的授权配置与用户目录都在应用数据目录，显式配置仍优先。Windows 浏览器实测安装、生成官方授权链接、保留分享和重启复用，Linux Docker 普通用户实测安装和生成官方授权链接。真实账号授权和飞牛真机待验证。

- **本地版本 0.148.83**（2026-11-25）：缺外部正式封面时优先找 ZIP 内同名或明确命名的展示图，支持 ZIP 根目录和一层内与 UnityPackage 同目录。缓存区分展示原图与预制件预览，列表复用缩略图，详情用原图。预览缓存键版本更新后随扫描重建。用真实 WINTER LOVE WEAR、La Rose Noble Dress、Marycia Tights 的副本验证了列表、详情和全屏，Docker 用只读挂载验证了展示原图。原生、桌面 Go 测试与 vet、114 项网页回归通过。

- **桌面版 0.148.82**（2026-11-25）：装配由「AI 改模 → 让 AI 动手」会话通过 vrc_assembly 调用，独立页签和接口已移除。catalog 和 preview 计为读取，apply 只有实际装上素材才计为改动，并由 Unity 检查指定的模型。项目需按提示更新 AI 工具。会话测试覆盖从指令到查找、预检、写入和汇报的路径。

- **桌面版 0.148.81**（2026-11-25）：桌面 AI 改模增加「模型装配」，支持按工程路径搜索 Prefab、选明确 Avatar、预检、批量装配、可选独立开关和装配后模型检查。工程需要更新 AI 工具。Unity 编辑器内核对预检快照，单项失败撤销该项，成功部分可整批撤销。Unity 2022.3.22f1 临时工程验证了预检、重复跳过、过期预检和 Undo。另用真实 VRChat SDK 与 Modular Avatar 验证了穿戴、右手挂点、两个独立菜单开关与一键撤销。桌面 Go 测试、vet 和界面回归通过，Windows ZIP 已校验。

- **当前本地版本 0.148.80**（2026-11-25）：复制百度网盘分享后，Windows 桌面前台可提示导入或忽略。桌面工具页通过一次性票据交给当前素材库，网页也支持用户主动粘贴分享时提示。桌面 Go 测试与 vet、模拟剪贴板提示和跨登录交接、114 项浏览器回归通过。依赖独立窗口站的实机剪贴板测试因 Windows 权限被拒绝。飞牛、桌面和 Docker 已构建。

- **当前本地版本 0.148.79**（2026-11-25）：百度网盘导入复用上传弹窗、分类选择器、表单和任务行。窗口内可返回上传，按 Esc 先收起分类选择或返回上一页，任务继续运行。桌面浅色、手机深色、模拟授权与导入、手动回退路径及 114 项浏览器回归通过，飞牛、桌面和 Docker 已重新构建。

- **当前本地版本 0.148.78**（2026-11-25）：新增百度网盘导入、持久任务和 Docker 构建。Windows / Linux 可配置百度官方 bdpan，飞牛也可配置原生桥接。使用说明见 `docs/baidu-netdisk.md`。验证 Windows 原生和 Linux 容器可运行 bdpan 3.8.9，Docker 模拟授权、下载、扫描与重启恢复通过。Go 全量和 114 项浏览器回归通过。飞牛 FPK 与 Windows ZIP 已校验。真实百度分享验收需要账号授权，飞牛原生桥接尚待真机验证。

- **当前本地版本 0.148.77**（2026-11-25）：缺封面素材在扫描结束后从独立或 ZIP 内的 UnityPackage 读取预制件预览，缓存位于应用数据目录，卡片与详情标为「预制件预览图」。正式封面优先。使用 Shawl 原包副本验证独立包、ZIP、桌面和手机显示，以及补上正式封面后自动切换。Go 测试与 vet、114 项浏览器回归通过，已校验飞牛 FPK 和 Windows ZIP。

- **当前本地版本 0.148.68**（2026-11-24）：桌面版 AI 改模可识别旧回复里的 `vrclib:编号` 简写，走原有素材详情入口。

- **当前本地版本 0.148.67**（2026-11-24）：桌面版 AI 改模按工程和会话恢复未发送的文字与参考图，捏脸工作台按工程恢复未发送的要求。

- **当前本地版本 0.148.63**（2026-11-20）：重复整理用左侧摘要队列、右侧当前组副本行。20／50／100 组每页、可跳页和键盘切组；勾选跨页保留，队列显示组内待删数。手机列表与详情分屏，两个滚动区域各自保持布局。副本展示首个文件名及可展开完整路径，组头提示分类 / 首个文件名差异；文件清单按需读取并优先显示差异，支持只看差异及部分副本缺文件提示。1440×1000 预览约 14 组摘要，402px 浅色 / 深色截图已核对。后端全量 / vet、桌面 production / vet、107 项网页回归通过，已校验飞牛 FPK 与桌面 ZIP，尚未部署。

- **当前本地版本 0.148.62**（2026-11-20）：不同已知 BOOTH 号不能通过同名同大小文件或解压匹配合组。先确认未绑定组的所有候选商品号，只有一个时才并入。重复整理临时拒绝 BOOTH 号冲突的旧组，卡片显示 BOOTH 号并可搜索，文件匹配标签注明是组内部分文件。截图实际来自 NAS，未读取其第三份副本。后端全量 / vet、桌面 production / vet、107 项浏览器回归通过；修正新搜索回归影响下一条模拟分页测试的问题后完整复跑。已校验飞牛 FPK 与桌面 ZIP，尚未部署。

- **当前本地版本 0.148.61**（2026-11-20）：合并补全「各份内容」与重复整理「文件清单与差异」按索引过滤预览图和下载说明，保留独立图片素材及图片包内容。合并仅过滤展示方案，保留同名冲突处理和实际移动；重复清单在比较及项数计数前跳过附属文件，回收和恢复按原素材范围执行。后端全量 / vet、桌面 production / vet、107 项前端检查通过，已校验飞牛 FPK 与桌面 ZIP，尚未部署。

- **当前本地版本 0.148.60**（2026-11-19）：针对朋友偶发无法交给 Unity，修复 PackageImportBridge.active 仅依赖导入结束事件、部分窗口关闭后永久阻塞的问题。插件 0.27.6 独立 InitializeOnLoad 每秒检查，编译 / 更新时保持等待，有导入窗口时保留保护，空闲且窗口消失 3 秒后恢复。桌面交接等待 90 秒，未认领并成功撤回返回 how=retry（兼容旧 NAS 转发成功数据），flow 原任务重试，不重新下载；回执不明不可一键重投。实际朋友现场原因未确认。Unity 2022.3 临时工程 6 项恢复 / 窗口保护检查通过，正式插件源码编译通过；桌面 production 全量 / vet 及真实浏览器重试流程通过。已构建并校验桌面 0.148.60 ZIP 和 SHA-256；需更新桌面版及工程内插件到 0.27.6，NAS 不用升级。用户表示尚未确认等候 / 重启能否恢复，未将此缺陷断言为朋友现场唯一原因。

- **当前本地版本 0.148.59**（2026-11-18）：积分商店称号增加结构化 titleStyle：5 个预设、自选颜色、渐变、加粗、分层描边、底牌静态微光、4 种底牌、5 个内置图标及自定义 PNG 图标。编辑器浅 / 深背景实时预览并提示低对比度，自定义图标独立裁剪至 128 方图、保留透明度。shopTitlesLocked 用商品当前样式覆盖展示，已有称号文字 / 有效期 / 积分及历史订单快照保持不变；共用 js/title-style.js 渲染商店、已拥有称号、确认框、记录和排行榜。后端严格校验颜色、枚举和本地图标，旧商品无样式配置继续用主题色。新增后端样式同步 / 校验 / 透明图标测试及两项网页回归；实际浅色、深色、手机截图复查通过。native 全量测试 / vet、桌面 production / vet、前端最终 107 项通过；7 项商店独立流程亦通过。已构建校验 0.148.59 飞牛 FPK、桌面 ZIP 与 SHA-256，未部署 NAS。

- **当前本地版本 0.148.58**（2026-11-18）：设置新增积分商店。管理员管理称号 / 自定义商品、图片、价格、库存和上下架；称号支持永久、限时续期与佩戴，排行榜和商店展示。自动交付内容仅购买者 / 管理员可见；手动订单可发放或退款。contrib.json 内 shop 与 shop_buy / shop_refund 流水同锁原子保存，订单快照和请求 ID 持久化保证重试不重复扣款，商品版本检查保护价格与库存。shop-images 保存 640 方形 JPG；浏览器拖拽 / 缩放 / 方向键裁剪，服务端重新编码。实现 native/shop.go、shop_image.go、js/point-shop.js，说明 docs/points-shop.md。native 全量测试 / vet、桌面 production / vet、最终前端 105 项通过；另有 5 项商店独立流程测试，含响应丢失重试、访客、图片裁剪与编辑失败恢复。桌面 / 手机 / 深色截图复查通过，修复与既有浏览器 shopSave 重名、浅色对比度和编辑失败提示位置。已构建校验 0.148.58 飞牛 FPK、桌面 ZIP 与 SHA-256，尚未部署 NAS。

- **当前本地版本 0.148.57**（2026-11-18）：重复整理大组默认显示 6 份副本，每份文件清单先显示 100 项，可继续展开；搜索防抖 150ms，命中 / 已选优先，保留整组与跨页选择，关闭跳过大 DOM 克隆动画。受控 6×120 副本对照首屏卡片 720→36，渲染约 54–73ms→4–10ms，仅为测试样本。贡献趋势默认 earned，可切换 balance；合计余额跳过 gift_out / gift_in 的零净额转账，避免中间记账造成虚假负向影线；新增请求序号防旧响应覆盖。native 全量 / vet、桌面 production / vet 通过，最终前端 100 项通过；既有上传取消计时测试改为测下一项启动耗时，避免包含后续上传全程。桌面与 402px 窄屏大组选择已验证。已构建并校验 0.148.57 飞牛 FPK、桌面 ZIP 与 SHA-256，尚未部署 NAS。

- **当前本地版本 0.148.56**（2026-11-18）：用户确认图片能正常加载，仅要求无封面素材显示「无预览图」。重复整理的空灰块加入该占位文字，尺寸与配色沿用现有 UI。桌面及 402px 窄屏占位 / 有图并存验证通过，JS 语法检查、桌面 production / vet 通过。已校验 0.148.56 飞牛 FPK、桌面 ZIP 与 SHA-256，尚未部署 NAS。

- **当前本地版本 0.148.55**（2026-11-18）：疑似重复筛选新增「重复整理」，入口需删除权限。按组展示完整磁盘目录、大小、文件数与日期，跨页选择、搜索 / 依据筛选、保留一份勾其余、跳过本轮、整组全选提示，沿用 UI 和回收站确认。保留标记存 settings.keptDuplicates，绑定成员与文件元数据签名，普通重复提示同步隐藏，可重新核对。实体文件对照按相对名和大小，最多 10000 项，读错或与索引不符时不判断独有。删除前验证分组、同组登记文件的存在与大小、解析后的重叠路径；多根分批入回收站并返回部分成功记录，trashBatch.user 支持成员恢复自己的批次。实现于 native/dup_review.go 与 js/dup-review.js。后端全量 / 新增回归 / vet、桌面 production / vet、前端最终 98 项通过（首次预跑既有上传取消耗时检查超限，最终构建通过）。桌面与 402px 窄屏排版、整批恢复已验证。已校验 0.148.55 飞牛 FPK、桌面 ZIP 与 SHA-256，尚未部署 NAS。

- **当前本地版本 0.148.54**（2026-11-18）：修正普通素材库主题仍半透明的问题。浅色 / 深色 / 跟随系统使用不透明页面、顶栏、侧栏与列表背景；Win11 22621+ 普通素材库主题 DWM 背景设为 None(1)，毛玻璃设 Acrylic(3)，桌面起始页等自有页面仍用原有 Mica(2)。旧系统通过与 Wails 相同的 SetWindowCompositionAttribute 接口切换 ACCENT_DISABLED / BLURBEHIND。独立原生窗口实测 Win11 的 1/3 切换和普通主题 RGB 实心背景，Win10 兼容路径未现场实测。native 全量 / vet、桌面 production / vet、前端 97 项通过。已校验 0.148.54 飞牛 FPK、正式桌面 ZIP 及 SHA-256；须同时更新服务端和桌面版，尚未部署 NAS。

- **当前本地版本 0.148.53**（2026-11-18）：常规主题加入 glass-light / glass-dark（毛玻璃浅色 / 深色），沿用账号 theme 偏好同步；页面拆成 data-theme 深浅色与 data-material=glass。正式桌面窗口主题接口新增可选 material，Win11 Build 22621+ 用 DwmSetWindowAttribute(38) 在 Acrylic(3) / Mica(2) 间切换，旧系统沿用框架兼容透明背景，旧调用缺 material 保留兼容。浏览器使用静态柔和背景配色。窗口请求串行合并为最后一次选择。独立测试库与原生窗口实测五种选项、DWM 属性 2/3 和刷新恢复，临时调试接口及窗口已关闭。native 全量 / vet、桌面 production / vet、前端最终 97 项通过（首次既有上传取消时限检查超 24ms，完整复测通过）。已校验 `dist/vrc-library_0.148.53_x86.fpk`、`dist/vrc-library-desktop_0.148.53_windows-x64.zip` 及 SHA-256，尚未部署 NAS；完整效果需同时更新服务端和正式桌面版。

- **当前本地版本 0.148.52**（2026-11-18）：用户反馈新版滚动更卡。检查当时体验版连接的 NAS 返回 0.148.50，实际页面尚未启用 0.148.51 优化，不能直接认定为 51 的回归。进一步收紧 51 的加载观察器，仅监听未加载封面，load / 最终 error 后解除监听，保留闲置动画优化。隔离测试 600 张已加载卡片滚动 120 帧，状态改写 975 → 0；真实 WebView2 同页通过临时资源替换对比 51 与候选，120 帧状态改写 365 → 70，主线程任务约 0.509s → 0.366s，两版 rAF 间隔均未超过 25ms，尚未复现主观卡顿。诊断窗口与本机调试监听已关闭。native 全量 / vet、桌面 production / vet、前端 96 项通过。已校验 0.148.52 飞牛 FPK、普通桌面 ZIP、毛玻璃体验 ZIP 及 SHA-256，未部署 NAS，连接 NAS 须更新 FPK 后对照。

- **当前本地版本 0.148.51**（2026-11-18）：针对毛玻璃桌面窗口静置 CPU 占用，在用户当前体验版页面通过临时 WebView2 本机调试采样，确认屏外懒加载缩略图的 shimmer 和顶部 SVG 无限眨眼持续重绘。列表加载动画改用 IntersectionObserver，仅可见区域运行；眨眼改为每 5.2 秒播放一次短动画，保留视觉效果。原页面一次采样 50 个 shimmer、每 5 秒主线程任务约 3.375 秒，两处临时补丁后每 12 秒约 0.250 秒，仅为本机页面任务耗时对照，不等同整机 CPU。临时调试窗口已关闭、监听已结束，打开了无调试参数的新版毛玻璃体验包。native 全量 / vet、桌面 production / vet、前端 95 项通过。已校验 `dist/vrc-library_0.148.51_x86.fpk`、普通桌面 ZIP 和 `dist/vrc-library-desktop_0.148.51_glass-preview_windows-x64.zip` 及 SHA-256。连接 NAS 需升级服务端页面才生效，尚未部署 NAS。

- **当前本地版本 0.148.50**（2026-11-17）：贡献页新增管理员与成员互赠可用积分，双方记录 gift_out / gift_in，排行榜按贡献统计。请求 ID 持久化用于重试去重，双方记录原子落盘，失败回滚；后台贡献保存串行，赠送 / 兑换 / 每日扣分的余额检查与扣款在贡献锁内完成。因积分不足停用的接收者补足积分后自动恢复，维护任务补完中断后的恢复。新增余额、并发、落盘失败、重启重试、权限及恢复测试，浏览器验证管理员与成员互赠和刷新重试，另实测成员间赠送及桌面 / 手机布局。native 全量 / vet、桌面 production / vet、前端 94 项最终通过（首次上传取消耗时检查略超阈值，最终构建复测通过）。已校验 `dist/vrc-library_0.148.50_x86.fpk`、`dist/vrc-library-desktop_0.148.50_windows-x64.zip` 及 SHA-256，未部署 NAS。

- **当前本地版本 0.148.49**（2026-11-17）：新建模型子分类完整显示方案中的预设，已有分类及别名标注「已存在」并置灰，显示总数与已有数。默认仍为 14 个分类；Salt 的 7 个已有分类此前被隐藏，这次改为全部可见。弹窗按内容收缩高度。桌面与 320px 窄屏验证通过，native 全量测试 / vet、桌面 production 测试 / vet、前端 93 项通过。已构建校验 `dist/vrc-library_0.148.49_x86.fpk`、`dist/vrc-library-desktop_0.148.49_windows-x64.zip` 及 SHA-256，未部署 NAS。

- **当前本地版本 0.148.48**（2026-11-17）：纠正 0.148.47 停用未整理建议的处理。未整理及其子目录恢复跨目录建议和 AI 整理，候选来自同一授权目录的正式分类；标题或 BOOTH 商品名只认出一个模型时限定到该模型，多模型商品进入共用分类。批量窗口显示完整目标路径；AI 返回也校验模型范围。临时目录继续不参与训练。Salt 妆容 → Salt/贴图、多模型毛衣 → 毛衣分类已在临时库通过浏览器批量移动验证，AI 用本地模拟响应验证。native 全量测试 / vet、桌面 production 测试 / vet、前端 93 项通过。已构建校验 `dist/vrc-library_0.148.48_x86.fpk`、`dist/vrc-library-desktop_0.148.48_windows-x64.zip` 及 SHA-256，未部署 NAS。

- **当前本地版本 0.148.47**（2026-11-17）：单模型新建子分类加入方案预设；关于页新增素材总大小，访客按可见素材汇总；未整理目录及其内部文件夹退出子分类推荐和样本学习，修复 Salt 妆容误推荐到 mayo 等问题，AI 整理同步处理。尚未实现从未整理跨目录推荐到模型分类。native 全量测试与 vet、桌面 production 测试与 vet、前端 93 项通过。已构建并校验 `dist/vrc-library_0.148.47_x86.fpk`、`dist/vrc-library-desktop_0.148.47_windows-x64.zip` 和 SHA-256，桌面独立目录 `build/desktop-0.148.47/`。未部署 NAS。

- **0.145.0 Live2D**：窗口内固定 DeepSeek-chan（大肥鱼），用户提供模型并确认授权。前端 `native/static/js/companion.js`，资源 `native/static/live2d/`，官方 Web R4 Framework/Core 在 `third_party/live2d/`。`scripts/prepare_live2d.py` 生成最大边长 2048 的显示贴图及动作表；`scripts/live2d/renderer.ts` 经固定 esbuild 构建，Shader 随 Framework 内嵌、Core 原样作为模块前缀。桌面宽屏初次默认开启，其余默认关闭；偏好只存设备。开启才加载、隐藏暂停、关闭释放、减少动态效果静帧。新画布隔离重开时的旧 WebGL context，加载串行且可取消；详见 `docs/live2d.md`。NAS 未部署。
- **0.145.0 交付验证**：原生 Go 全量与 vet、桌面 production 测试与 vet、TypeScript 检查、79 项原网页回归通过；真实模型在无界面 Edge 验证表情、动作、拖动、窗口边界、减少动态效果、暂停恢复、反复开关、关闭中断加载、失败重试和无 WebGL 提示，页面无脚本错误。截图 `build/live2d/screenshots/`。交付 `build/desktop-0.145.0/`、`dist/vrc-library-desktop_0.145.0_windows-x64.zip`、`dist/vrc-library_0.145.0_x86.fpk` 及 SHA-256。未启动新版原生桌面窗口，未替换用户旧程序、NAS 或真实 Unity 工程，未提交。测试脚本直接管理临时服务进程，避免 Windows 上 shell helper 只关 cmd 留下旧服务。

- 0.128.0 交付验证：159 项 Unity 临时工程检查（fixture-f3e9ea916f）、6 项桌面入口检查、Go 桌面全量/vet、正式无测试宏 C# 编译及独立构建通过；正式 DLL 不含 TestAfterGroupBackup 字段。新 zip `dist/vrc-library-desktop_0.128.0_windows-x64.zip`，独立目录 `build/desktop-0.128.0/`；用户当前程序/真实工程/NAS 均未操作。新增首项 DeleteAsset 返回失败但源文件已移除的恢复分支；删除开始后无论返回值都尝试组恢复，备份后外部移除则保留 prepared 记录供恢复。最后仅窗口名称同步的改动已正式编译和重建，159 项运行测试在该标题变动前完成；无本轮原生鼠标 UI 截图，引用图及 UI 补全/预览链路由真实 Unity 探针检查。

- **0.128.0 根闭包 + 关联组回收（用户最新授权）**：按用户要求读取 Maya_RE/Packages/jp.lilxyzw.avatar-utils/Editor/Analyzer/CommonAnalyzer.cs（2.1.2），参考组件/材质递归思路，未复制实现。TextureCleanup.Scan 新 grouped 参数，UI 场景模式开启，原 allResources/保守模式和 Avatar 内部测试默认保持旧语义。CleanupDependencyGraph.edges 为 Unity 直接文件依赖，场景/不支持回收的配置代码/Packages/保护文件/校验失败文件/字面与 ProjectSettings 为 roots；完整闭包外可跨类型成组候选。SafeSelection 把最终未选文件也作为根，变化项先剔除后再算边界。候选弱连通组用于补全 UI，不把组号作为后端安全依据。CleanupGroupRecycle.cs 同 partial class 整批备份 prepared 一次写入，校验内容后 Refresh/重扫/边界再检，StartAssetEditing 批量 DeleteAsset，失败 Restore；atomicGroup 记录恢复预检整组冲突。历史 version1/TextureTrash 路径兼容。测试宏 VRCLIB_CLEANUP_TESTS 的故障注入只在临时探针 DLL 定义，用户插件正常编译不含该字段。插件 0.11.0 / 桌面 0.128.0；根闭包方案优先于下面旧版“所有其它引用都保留”的描述，但仍不允许破坏保留根或保留文件的引用。真实工程/NAS 不操作。

- **Maya_RE 现场只读审计（2026-10-29，用户最新反馈）**：用户认为 0.127 的 3.05 GiB 候选偏少，要求实际读取 `D:/Unity/Project/Maya_RE`。已离线读取 Assets 19,987 个源文件 / 33.397 GiB，6 个 Assets 场景；插件确为 0.10.0，LastSceneManagerSetup 为 Assets/maya.unity + NDMF preview。静态 GUID 图计支持类型源文件 27.309 GiB，场景/保护/工具/配置等根不可达 13.570 GiB，额外保护保留二进制模型所在目录后待复核 10,349 项 / 13.055 GiB；只是静态估计，不是已确认可删除容量，也不保证下限。二进制 FBX 完整导入依赖/动态路径/内存状态需 Unity 复核。发现明确 rootless prefab→FBX→mat→106MiB normal 链：DaystarAndTwilight；#Labyrinth 108MiB fabric normal 同理。当前算法 incoming-any 第一轮漏列这些链上的下游，不是完整场景不可达组。报告 `build/maya-audit/Maya_RE_工程瘦身审计.md`、静态图 JSON 和待复核 CSV 已生成并打开（queued）；真实工程未安装探针/启动 Unity/改文件/删除。分析脚本仅 build 下，未改生产算法或版本。下一步若做组清理，应保留根闭包+整组选项的入边边界检查，不能简单取消其它引用保护。最初审计 firstLayer 被目录扩展边污染成 0，已按实际文件引用边重算修正；离线第一层 2.074 GiB 与 UI 3.05 不同，不要拿两者作精确差值，Unity 类型/导入器判定才权威。
- 0.127.0 交付检查：115 项 Unity 临时测试、6 项入口检查、桌面 Go 全量/vet 与独立构建通过；已输出 `build/desktop-0.127.0/` 和 `dist/vrc-library-desktop_0.127.0_windows-x64.zip`。真实用户工程及旧版程序未改。新增测试 ResourceCleanupProbe.cs 仅编入临时测试 DLL，不能发布进插件。无本轮原生 GUI 截图验证，类型筛选和异步窗口链路由真实 Unity 测试探针验证。
- **0.127.0 工程瘦身**：用户确认 0.126 扫描正常（478 张 / 2.20 GiB），要求不能只删贴图。本版 UI 扫描 allResources=true，覆盖材质、ModelImporter/独立 Mesh、Prefab、动画控制器等、音视频、RenderTexture/TerrainData；ResourceKind 白名单之外的脚本/着色器/场景/自定义配置不回收，仍作为依赖来源。内部 TextureCleanup 类名/原贴图兼容模式及 TextureTrash 路径保留，report.allResources 传到回收前重扫。工程依赖改为每个文件 direct dependencies 去自身，解决材质模型自身路径假引用；任何来自其它文件的引用仍硬保护。先回收无引用 prefab/mat，再扫描下游，不解除跨文件引用/不处理循环组。模型子网格按完整文件保留或回收。UI 类型筛选/分类大小/LoadMainAssetAtPath 查看资源；插件 0.10.0、桌面 0.127.0，入口名称工程瘦身。真实工程/旧桌面不操作，NAS 不动。

- 0.126.0 交付补记：桌面 Go 全量/vet、6 项桌面入口检查及独立构建通过，82 项 Unity 临时检查通过。新包 `dist/vrc-library-desktop_0.126.0_windows-x64.zip`。CUA 能读取本轮临时 Unity 窗口树，但 Raise/click 报缓存元素不存在，截图返回其它前台窗口，未据此输入、未能完成原生鼠标点击验证；不声称已复现/根治用户现场无响应。临时测试进程 33396 仅在核对 executable + fixture 路径后结束。用户实际 Unity、插件及 NAS 未改。

- **0.126.0 扫描点击无反应 / 空白排查**：用户确认点击后一直空白，不能据此认定没有候选。独立普通按钮替代工具栏按钮，排入 EditorApplication.delayCall 再扫描；即时反馈、合并重复请求、关窗取消，显式尚未扫描/失败/零候选/重载失效/筛选无结果状态。完成显示场景/其它引用/保护数量，仍保留所有场景及工程引用，不恢复强制删除。插件 0.9.0 / 桌面 0.126.0，82 项真实 Unity 临时测试通过（含异步窗口生命周期）。真实工程未更新或清理，NAS 不动。原版本在真实项目点击不响应的确切触发条件未复现，不能声称一定是零候选或确定由 domain reload 引起；应让用户更新后查看明确状态。

- **0.125.0 用户再次纠正：按场景全部引用保护，不能允许删除**。用户指出场景多个模型、天空材质都应保留。默认 UI 现为「当前场景整体反选」（所有已加载场景），不再指定一个 Avatar；保留相机/灯光/隐藏物体、RenderSettings.skybox/customReflectionTexture、LightmapSettings 颜色/方向/ShadowMask 及已保存附加场景依赖。删除 allowOtherReferences 参数和 UI 开关，任何已识别工程引用一律不进回收候选，禁止绕过；回收前场景快照和引用再检查。原 Avatar 引用收集器仅内部参考/测试，不再是默认操作范围。插件 0.8.0 / 桌面 0.125.0，累计 74 项真实 Unity 临时检查通过。 桌面 Go 全量/vet、6 项入口检查及独立构建通过；已校验二进制不含 allowOtherReferences/危险开关。最后一次交互 GUI 后台进程未产生可见测试窗口，未操作真实 Unity；已只结束经命令行确认属于临时 fixture 的 43972，未追加新的 GUI 截图。用户真实工程/插件不改、NAS 不动，输出独立 build/desktop-0.125.0/ 与新 zip。优先于下面的旧 0.124 允许开关方案，切勿恢复那个危险开关。

- **0.124.0 按 Avatar 反选（用户最新要求）**：用户给 lilAvatarUtils 2.1.2 截图，说“这个插件可以参考，我们反向选择就行”。已只读核对真实辉耀工程里的 jp.lilxyzw.avatar-utils/Editor/Analyzer/CommonAnalyzer.cs；独立 AvatarTextureUsage.cs 收集选定 Avatar 的对象引用（材质变体生效值、动画、非激活物体、组件贴图），不引入 lilAvatarUtils 依赖。Unity 窗口默认 Avatar 反选、可切原工程级模式；目标或模式变化清空旧清单。候选有其它工程引用时默认不允许选，显式允许才可回收，保护与代码/配置引用仍不能绕过；回收前按原目标重新收集，目标丢失不能退回全工程。插件 0.7.0 / 桌面 0.124.0，58 项 Unity 实测通过（含原 38 项）。用户已自己把真实工程插件更新到了 0.6.0；本轮不更新它，不清理真实资产，不动 NAS，输出新目录和 zip。 已完成桌面 Go 全量/vet、6 项入口检查。临时 GUI 默认 Avatar 反选、指定 Prefab 根物体，使用 1 / 工程源图 24 / 候选 19，一键反选只选中 8 张可回收项，仍有其它引用的项保持未选；截图 build/texture-cleanup/avatar-inverse-window.png。临时窗口已退出（进程已结束），输出 build/desktop-0.124.0/ 和 dist/vrc-library-desktop_0.124.0_windows-x64.zip。

- **0.123.0 未使用贴图检查**：用户同意按建议做，第一版为 Unity 插件 0.6.0 的工程级候选检查（TextureCleanup.cs / TextureCleanupWindow.cs），不做单 Avatar 自动删除。保护目录按 GUID 跟随改名，启用的目录丢失则拒绝清理；自动保护工具目录、Resources/Editor/Gizmos/StreamingAssets、PSD/PSB；字面加载路径也保留，拼接路径仍靠用户保护。回收前重新扫描 + 文件快照检查，图片及 .meta 先复制/校验到工程外 `%LOCALAPPDATA%/VRC素材库/TextureTrash/<工程摘要>/<批次>`，manifest 写好才 DeleteAsset；恢复保留原 GUID、不覆盖冲突、不自动清空。Go /api/modinfo/texture-cleanup 只接受已知且 Unity 已开的工程、新版插件，只写打开窗口请求，没有删除接口。scripts/test_texture_cleanup.py 编译探针 DLL，在全新 build/ 临时 Unity 工程执行 38 项实际检查；不运行 vrc-get。辉耀真实工程未安装/更新插件、未清理，仍须用户更新插件后使用；不改 NAS。build-desktop.ps1 新增 -OutputDir，避免覆盖用户正在运行的 build/desktop/。 已完成桌面 Go 全量/vet、C# 编译、38 项真实 Unity 临时工程检查、6 项桌面入口浏览器检查；用 computer-use 在 fixture-917cc3d02d 临时 Unity 窗口验证保护开关、扫描和候选 5→6→5，只查看/勾选，未通过 GUI 删除。截图 build/texture-cleanup/unity-window.png。临时 Unity 验证窗口已退出；已核验辉耀工程插件仍是 0.5.0、旧桌面版进程仍运行，真实工程与旧桌面版保留。新版 build/desktop-0.123.0/，交付 dist/vrc-library-desktop_0.123.0_windows-x64.zip。

- **当前本地版本 0.148.46**，Unity 插件 0.27.5。AvaPo! 汉化分帧安装，全部就绪后统一生效，支持中途取消与重载恢复；缓存文案查找。隔离 Unity 2022.3.22f1 工程 build/selection-perf/fixture-f5c76cf6 展开 6202 行，对照卸载/安装、汉化开关、冷启动/脚本重载、首次/连续选中、Hierarchy/Inspector 与原生点击。原版恢复汉化回调约 1.7 秒，AvaPo! 412 个方法重写约 1.53 秒；修复后恢复回调峰值 197 ms，分帧安装批次峰值 55 ms。语言启停、缓存切换、中途取消、重载中恢复、Mesh Separator 及原有三项汉化回归通过；无 SDK 工作区 240 项通过（build/texture-cleanup/fixture-58b4503894）。朋友现场连续点选严重卡顿尚未复现，需要卡顿时的 Editor CPU Profiler .data 录制与选中对象/窗口信息。测试仅使用临时工程，退出 Unity 时写入了全局最近窗口布局。
- **0.148.46 交付**：桌面 production 测试与 go vet 通过，已构建 build/desktop-0.148.46/ 与 dist/vrc-library-desktop_0.148.46_windows-x64.zip，附 SHA-256。核对压缩包 8 个文件的 CRC/内容摘要，以及桌面程序内嵌版本 0.148.46、插件 0.27.5 和本次修复代码。
- **0.148.45**，Unity 插件 0.27.4。「插件汉化」支持 AvaPo! 和 Mesh Separator 1.01。AvaPo! 简体中文加入语言下拉框，Mesh Separator 通过窗口类型识别 Unity 默认程序集内的安装。
- **0.148.44**，Unity 插件 0.27.3。Hierarchy 引导线按 Transform 和排序模式缓存分支，去掉引导线及组件列逐行的原生 FindItem。Unity 2022.3.22f1 临时工程中展开 6202 行，绘制引导线及组件列后仍保持原生行的惰性初始化。搜索结果不画父子引导线。
- **0.148.43**，Unity 插件 0.27.2。BOOTH 写入错误区分权限拒绝与只读文件系统，失败素材与写入类型各自重试。
- **0.148.42**，Unity 插件 0.27.2。Hazyshore 镜像 36 个仓库、241 个包的中文用途和原始说明内置在 `desktop/mirror_package_catalog.json`，仓库页可展开查看。镜像在线目录与工程管理按包 ID 使用同一份中文说明，离线时使用内置目录。
- **0.148.41**，Unity 插件 0.27.2。Unity 工程管理抽屉在已安装和可添加的包下显示用途与原始说明。中文按包 ID 匹配，项目详情补读已装包的 manifest，原始说明可用 manifest 或 GitHub Releases 对应的项目链接。
- **0.148.40**，Unity 插件 0.27.2。MochiFitter 简体中文界面统一字重，优先使用系统简体中文字体。切换英日语时恢复原样式。
- **0.148.39**，Unity 插件 0.27.1。EreMorph 和 MochiFitter 自带的语言下拉框加入「简体中文」，英日语继续走原插件选项。中文偏好复用 0.27.0 的工程设置。
- **0.148.38**，Unity 插件 0.27.0。新增「插件汉化」，通过工程已有的 Harmony 为 EreMorph、MochiFitter、柔影着色器替换已匹配的编辑器文案。开关按本机工程记忆。词条以 White Lily 中已安装的版本为基准。
- **0.148.37**，Unity 插件 0.26.0。搭配图视频导出保留较高分辨率，最长边 3840 像素，使用按分辨率计算的码率和单独的高清封面。
- **上一轮 0.148.36**，Unity 插件 0.26.0。合并相同 PhysBone 工具按场景选择范围扫描，严格比较序列化设置，生成 AAO 的合并配置，可撤销。
- **上一轮 0.148.35**，Unity 插件 0.25.0。AI 改模按欧洲央行参考汇率切换报价与费用的显示币种，选择保存在本机。
- **上一轮 0.148.34**，Unity 插件 0.25.0。AI 改模按 DeepSeek 官方 Markdown 价格表估算，币种优先从余额 API 确认，区分高峰、空闲和中国节假日。请求保存实际模型和报价。报价页面改为只读，HeyRoute 缺少账户报价时显示未计价。
- **上一轮 0.148.33**，Unity 插件 0.25.0。AI 改模三栏提供本地会话切换和请求用量。旧会话保留，历史费用缺单价时列为未计价；新请求按发送时保存的模型单价估算。
- **上一轮 0.148.32**，Unity 插件 0.25.0。Unity 工程管理面板标题支持长名称换行，Avatar 和 Unity 版本标签按整块排版。
- **上一轮 0.148.31**，Unity 插件 0.25.0。修复旧 ZIP 和嵌套 ZIP 在导入列表里的名称乱码，使用 Unicode 路径记录及压缩包名称判断编码。连接 NAS 的桌面用户更新服务端并重新打开导入窗口。
- **上一轮 0.148.30**，Unity 插件 0.25.0。桌面手动下载由后台流式保存，目标文件仅在完成后发布；服务端让大文件给缩略图和列表请求让路，解码槽不跟随发送占用。NAS 模式同时更新桌面和服务端。
- **上一轮 0.148.29**，Unity 插件 0.25.0。桌面导入支持识别嵌套压缩包、多选并只下载所选 unitypackage、合并依赖检查、目标 Unity 内按顺序弹出导入窗口。NAS 模式需同时升级服务端和桌面版。
- **上一轮 0.148.28**，Unity 插件 0.24.0。0.148.27 为 BOOTH 商品名优先显示。0.148.28 修复双开 Unity 错投：flow.html 锁定所选工程和下载 ID，桌面端检查依赖时绑定，已打开时由 PackageImportBridge 从目标工程 Library/VrcLibrary/imports 接收并回执，移除无目标的 -openfile 路径。临时改选不改当前改模。交付包 dist/vrc-library-desktop_0.148.28_windows-x64.zip。
- **上一轮 0.148.26**，Unity 插件 0.23.0（AI 穿衣服全流程：vrc_avatar add_prefab / setup_outfit（MA SetupOutfitUI）/ capture 全身照，recent_imports，回复里 vrclib:item 链接打开详情页，outfit 技能改写；在 kaguya 测试工程批处理实测；0.148.25 已提交：AI 改模加技能 toggles-menu / physbone / animator / emote-pose，performance 重写，插件资料卡 13 张（skills/card-*.md，kind: card + packages，按工程装的包列，aiskills.go projectPackages），vrc_avatar 加 menu / animator / physbones（只读）和 add_toggle（自动）/ set_wd（要确认），在 build/cleanup-audit/kaguya 用批处理实测过，白名单版本注释 0.148.25；修仓库加完列表偶尔不刷新（writeJSON 一律 Cache-Control: no-store，projects.html get() 用 cache: no-store，加完用 loadReposAfterAdd 等新仓库和包数出现）；0.148.24 已提交：AI 改模页去掉 Live2D 看板娘（ai.html 的 pet 整段删掉），桌面版不再带 live2d/（build-desktop.ps1 不拷、companion.go 的 serveLive2D 和 /live2d/ 路由删掉，THIRD-PARTY-NOTICES 去掉 Live2D 一段）；0.148.23 已提交：AI 捏脸：vrc_face list 带形态键 hint、capture 给 eyeY / faceBox（VrcFace.cs，白名单加版本注释触发更新提示），桌面版拼参考图和截图的对比图（aifacecmp.go），face 技能更新；搭配图署名换成系统中文字体 7 种（按钮预览署名）+ 样式 deco（描边 / 印章 / 横线 / 竖排），署名可在图上拖动（sign.x / y）、颜色用调色板（#rrggbb），boards.go 的 Sign.Deco / X / Y；修「离开再回来」测试刷新后没等新页面加载完的偶发失败；0.148.22 已提交：AI 改模对话记录存盘（desktop/aichat.go，ai-chats/，关掉重开还在，补齐半路的工具结果）、「新对话」、显示上下文用量（DeepSeek include_usage / GPT usage，DeepSeek 1M）；0.148.21 已提交：「Unity 工程」页显示最近打开时间并固定按它排（去掉了拖动 / 置顶）；起始页保存多个服务器快速切换（servers.go，改名、移除、数字键）；搭配图左栏可收起、加署名水印（board.sign，boards.go 的 Sign）；素材库离开再回来恢复搜索 / 筛选 / 滚动 / 详情（main.js saveView / restoreView，sessionStorage vrc-view）；AI 改模回复里的 BOOTH 号对上库里素材变成链接和封面卡片（ai.html libRefs → /api/ai/booth-items → desktop-dl/booth，native/boothlookup.go）；0.148.20 已提交：以图搜源：Google 识图 API、GPT 搜源可批量搜索此范围，没封面的跳过，Lens / Bing 后端也拒绝批量；GPT 搜源可换服务商 Base URL / 联网工具 / 代理，报错带服务商错误码和原话；AI 改模回复按 Markdown 显示（ai.html 的 mdRender，先转义）））））），已构建 build/desktop-0.148.26/、dist/vrc-library-desktop_0.148.26_windows-x64.zip、dist/vrc-library_0.148.26_x86.fpk，已提交，未部署 NAS。
- **0.146.0**（看板娘缩放和底部输入框；素材库 AI 助手 native/assistant.go；AI 改模页显示看板娘），已构建 build/desktop-0.146.0/、dist/vrc-library-desktop_0.146.0_windows-x64.zip、dist/vrc-library_0.146.0_x86.fpk，已提交，未部署 NAS，要升级 NAS 和桌面版。聊天未用真实 Key 跑过。
- **Key 的分工（用户定的，0.146.0）**：素材库的 AI 用 NAS 上的 Key，桌面版窗口里优先用桌面版的；AI 改模和其它位置只用桌面版的 Key，不要把改模的 Key 挪到 NAS。
- **0.145.0**（Live2D 固定看板娘和反应系统，见 docs/live2d.md；素材库只读 MCP，native/mcp.go、docs/mcp.md；桌面版 AI 接素材库 desktop/librarymcp.go；看板娘聊天和行为记录 desktop/companion.go，未用真实 Key 跑过；NAS 和桌面版都要升级）。本轮交付和验证见本节首条及 CHANGELOG。已构建 build/desktop-0.145.0/、dist/vrc-library-desktop_0.145.0_windows-x64.zip、dist/vrc-library_0.145.0_x86.fpk，已提交，未部署 NAS。
- **0.144.2**（工程卡片能移除、拖动和置顶，顺序在 desktop.json 的 projectOrder；连不上仓库的错误改成一句话；只改桌面版），已提交，未构建。
- **0.144.0**（公告板：native/notices.go、js/notice.js，数据在 notices.json；NAS 要升级才有），已构建 build/desktop-0.144.0/、dist/vrc-library-desktop_0.144.0_windows-x64.zip、dist/vrc-library_0.144.0_x86.fpk，已提交，未部署 NAS。
- **0.143.0**（上传新版本：native/replace.go，uploadMeta 带 item、file，传完才替换，失败退回；NAS 要升级才有），随 0.144.0 一起构建和提交。
- **0.142.0**（素材清单改卡片网格，选中后发送到搭配图：桌面版跳到 `?board=ID&board=ID`，native 的 addBoardFromLink 接收，所以 NAS 也要升级），随 0.144.0 一起构建和提交。
- **0.141.8**（全部升级改成逐个排队，后端去掉 upgrade-all：vrc-get 整批升级会因一个查不到的包全失败），已提交 0d3920c，随 0.144.0 一起构建。
- **0.141.7**（AI 对话区、状态卡片、read_packages、DeepSeek 流式和重试），已构建 build/desktop-0.141.7/、dist/vrc-library-desktop_0.141.7_windows-x64.zip、dist/vrc-library_0.141.7_x86.fpk，已提交，未部署 NAS。DeepSeek 用户已用真实 Key 跑通对话和工具调用；流式版本待实测。
- **0.141.6**（迁移卡死和编译错误：`job.run` 用 stdin 回答 vrc-get，失败时按 ALCOM 参数补跑），已构建 build/desktop-0.141.6/、dist/vrc-library-desktop_0.141.6_windows-x64.zip、dist/vrc-library_0.141.6_x86.fpk，已提交，未部署 NAS。**vrc-get migrate 没有 -y，必须给 stdin。**
- **0.141.5**（包列表加重装，被依赖的包确认后可卸，`/api/project/op` 的 force），已构建 build/desktop-0.141.5/、dist/vrc-library-desktop_0.141.5_windows-x64.zip、dist/vrc-library_0.141.5_x86.fpk，已提交，未部署 NAS。
- **0.141.4**（迁移进度不再整块重建，和 0.141.5 一起提交）。
- **0.141.3**（工程版本低时提示升级，已构建 build/desktop-0.141.3/、dist/vrc-library-desktop_0.141.3_windows-x64.zip、dist/vrc-library_0.141.3_x86.fpk，已提交，未部署 NAS）：用户要求复用 ALCOM 的逻辑，不要自己发明：`migrate.go` 的 `unityVersion` 迁移，先备份，再用目标 Unity 跑 `-quit -batchmode -ignorecompilererrors -logFile - -projectPath`，和 ALCOM 的 `project_call_unity_for_migration` 一样。目标版本由 `unityUpgradeTarget` 选（同一大版本内已安装的最新版）。
- **0.141.2**（升级队列按钮文字和失败原因），已构建 build/desktop-0.141.2/、dist/vrc-library-desktop_0.141.2_windows-x64.zip、dist/vrc-library_0.141.2_x86.fpk，已提交，未部署 NAS。
- **0.141.1**（AI 设置改下拉框，`aiModelList` 向服务商查模型），已构建 build/desktop-0.141.1/、dist/vrc-library-desktop_0.141.1_windows-x64.zip、dist/vrc-library_0.141.1_x86.fpk，已提交，未部署 NAS。
- **0.141.0**，Unity 插件 0.22.0，已构建 build/desktop-0.141.0/、dist/vrc-library-desktop_0.141.0_windows-x64.zip、dist/vrc-library_0.141.0_x86.fpk，已提交，未部署 NAS（AI 改模不需要 NAS）。AI 改模：`desktop/aifix.go`（接口、报错来源）、`aifix_provider.go`（Key、GPT / DeepSeek）、`aifix_apply.go`（改文件、备份）、`ai.html`，插件 `AiDiagnostics.cs`。**用户定的：Key 放桌面版不放 NAS，不要再改回去。** 用户又定了「让 AI 动手」：`aifix_agent.go`（任务循环、两家工具调用）、`aifix_tools.go`（工具表、分级、TCP 桥）、`third_party/unity-mcp`（改过的副本，改动见 VENDORED.md，**工具表和 VrcLibraryToolAllowlist 要一起改**）。不用 Python：桥是本机 TCP，握手一行后收发「8 字节大端长度 + JSON」，端口在 `~/.unity-mcp/unity-mcp-status-*.json`。安全模式下 MCP 也不运行，所以报错检查页和 read_compile_errors / edit_script 要留着。默认模型 deepseek-v4-pro、gpt-6.1-sol，可在页面改；DeepSeek 接口按官方文档写的，还没用真实 Key 跑过。
- **0.140.0**，Unity 插件 0.21.0，已构建 build/desktop-0.140.0/、dist/vrc-library-desktop_0.140.0_windows-x64.zip、dist/vrc-library_0.140.0_x86.fpk，已提交，未部署 NAS。信息增强在 `WorkspaceInsights.cs`（层级信息按根物体缓存、文件夹大小后台线程、来源读 sources.json），桌面端 `desktop/sources.go`，NAS 端 `projectMatch` 的 links。第二批候选（用户还没选）：Avatar 性能等级、PhysBone 标记、动画控制标记、贴图信息、引用次数。
- **0.139.0**，Unity 插件 0.20.0：工作区窗口改 UI Toolkit（`WorkspaceNavigatorUI.cs` + `WorkspaceWindow.uss`，开关和数据页在 `WorkspaceSettingsGUI.cs`）。**坑**：USS 不支持 `+` 和 `:first-child`，一条写错整张样式表失效且不影响编译，只在导入日志里有；窗口 uss 不能用粗体（动态字体图集被弄脏，普通文字里的汉字也变粗）。截图用临时工程里的 `ReadScreenPixel`，不抢前台窗口。
- **0.138.2**（账号页 `timeAgo` / `onlineText`、上传取消 `removeUploadDir`、排行榜：只列现有非访客账号，`balance` 只给管理员；已构建 build/desktop-0.138.2/、dist/vrc-library-desktop_0.138.2_windows-x64.zip、dist/vrc-library_0.138.2_x86.fpk，已提交，未部署 NAS；下面是 0.138.1 的交付状态）：上传前端 / Windows 与 NAS 后端都有改动，Unity 插件 0.19.2。已构建 build/desktop-0.138.1/、dist/vrc-library-desktop_0.138.1_windows-x64.zip、dist/vrc-library_0.138.1_x86.fpk，已提交（0.133–0.138.1 合在一个提交里），未部署 NAS。
- **0.138.1 代码审查修复**：`boothBoundary`（scan.go）判定带号文件夹是否算一个商品：里面有别的商品号或是带子文件夹的模型文件夹时仍是分类。分块中断回 408 才会重试，`uploadRetryable` 不重试 507。`WorkspaceAppearance.mainAssetId` 用内部 `AssetDatabase.GetMainAssetInstanceID` 取 ID，**不要改回 LoadMainAssetAtPath**（会把可见资源读进内存）。`WorkspaceTreeCommands.Handle` 多了 UI Toolkit 输入框判断（class `unity-base-text-field`）和 X 的 0.3 秒连发保护。`test_workspace_package.py` 偶发 phase 文件占用（Sharing violation，夹具写文件时撞上），重跑即过。
- **0.138.0 单项上传取消 / 队列不被卡住任务阻塞**：upload.js 每文件独立 abort signal 覆盖 start/chunk/finish/backoff，XHR 上传 / 接收进度重置无活动计时；单文件和单组按钮，全部取消保持独立，取消确认异步不阻塞队列，失败显示可重试。upload.go 将网络流写入 .vrc-上传中/.chunk-*，不持会话 / 全局锁；提交前会话重校验，取消删除会话后迟到 chunk 404。每会话提交锁 + 每目标目录命名提交锁避免相互阻塞或并发覆盖。内存完成回执按 library / ID / user 隔离并 24 小时清理，重复 finish 不重复入库 / 计分，晚取消返回 completed 不删成品。测试仅临时目录，不动真实上传 / NAS。结果：294 项后端（含子项）+ 74 项网页检查，Go / vet、Windows / Linux 构建通过。前端复现挂起 XHR / start / finish、retry wait 与 cancel 确认无回复，单取消后保留队列；完成时取消返回 completed 并保留成品。输出 build/desktop-0.138.0/、dist/vrc-library-desktop_0.138.0_windows-x64.zip 及 dist/vrc-library_0.138.0_x86.fpk。未替换运行程序、未提交 / 推送。
- **0.137.0 BOOTH 文件夹优先识别（主程序 / NAS 后端）**：native/scan.go classify 在固定分类 / 容器 / merge 开关判断前识别明确带号的非空文件夹，手动 category 优先。含压缩包使用 folder，未解压与图片分类保留 extracted / pack；addProduct 的 folder 类型不截断 60 个文件，记录文件时间并监测整个产品目录子树。通过现有 nextBoothID / fetchAndStore / fillCover 自动补全，不启用用户已暂停的 BOOTH 设置。真实 D:/BaiduNetdiskDownload 两个给定文件夹已做只读 metadata 探针：8568028 得到 1 卡 / 1 包 / 2 文件；9048449 得到 1 卡 / 49 包，原目录 mtime 不变。未对真实素材启动补图、写说明或扫描服务，未部署 NAS。Unity 插件未变仍 0.19.1。验证：291 项后端（含子项）、67 项网页回归、后端及桌面 Go / vet、Windows / Linux 构建通过；桌面 build/desktop-0.137.0/，zip dist/vrc-library-desktop_0.137.0_windows-x64.zip，NAS dist/vrc-library_0.137.0_x86.fpk。网页测试新增文件夹号搜索一卡 / 多包详情，修正测试助手 login/logout 的已登录重定向竞态和 CDP 导航等待，未改登录产品代码。
- **0.136.1 用户纠正 Animator 方向，以此为准**：不要独立信息报表，要像 RATS 一眼看懂的节点内信息。WorkspaceAnimatorWindow 已清空，仅保留旧布局自动 Close 的迁移类，无菜单。WorkspaceAnimatorOverlay 只绑定画布和原生 ReorderableList；WorkspaceAnimatorRatsDisplay 改编自 RATS 1.3.2 / 384b3f3bc1d5b8389ed8c27fb3268b19593a5c9d 的 PatchAnimatorLabels / PatchLayerWriteDefaultsIndicator / PatchAnimatorParameterVisuals。节点内动画名、WD B S M、循环 / 空动画提示，图层 WD / 混用 / 空层与参数类型；连线无附加文字。不要再恢复独立报表、信息按钮或连线文字。旧报表扫描 / 导出后端也已删除，WorkspaceAnimatorData 仅保留有效 Motion / 同步层解析；新测试针对节点内显示和真实 RATS 共存，不再使用旧报表检查数量作为本版显示验收。原版 RATS Harmony 所有者存在时分别让位；自身无 Harmony 依赖。原始许可在包根 ThirdParty-RATS-LICENSE.txt，构建附带同份署名许可。结果：26 项独立显示 + 28 项真实 RATS 显示补丁共存 + 29 项正式包生命周期通过，C# / Go / vet / 构建通过。密集手势图目测标记及动画名均在节点内；采用物理坐标缩放，不能在 GUI.BeginGroup 后再直接缩放 GUI.matrix（会使标签偏离裁剪区域）。本版 build/desktop-0.136.1/、dist/vrc-library-desktop_0.136.1_windows-x64.zip；真实工程 / NAS / 旧桌面未改，无提交。
- **0.136.0 Animator 信息显示**：新增 WorkspaceAnimatorData / Window / Overlay 三个独立 Editor 模块。数据递归扫描有效同步层、所有过渡、Blend Tree、曲线和参数来源，VRC SDK 反射无硬依赖；Overlay 在原生 m_GraphOverlayUI 追加 GUI 委托，节点坐标通过 m_GraphUI.ChangeCoordinatesTo 对齐，不改图节点和控制器资源、不依赖 Harmony。生命周期解绑 beforeAssemblyReload；完整窗口及 JSON 导出独立可用。信息范围和运行混合器边界见 docs/animator-info.md。测试 scripts/test_animator_info.py 新建可丢弃工程，可只读拷贝 SDK Runtime DLL 到 fixture/sdk-reference 验证真实参数成本；manifest 必须带 com.unity.modules.animation，否则 Animator 在 Play 被 Unity 剥离。测试运行不读取或修改真实场景，只有 SDK DLL 参考拷贝。验证：60 项 Animator 专用（真实 SDK + Play，同步层 Motion 与实际运行一致）、29 项正式包（脚本重载 / Play 入口恢复）、213 项工作区及 C# / Go / vet / 构建均通过。最终手动 GUI 验证原生标签对齐 / 缩放和可展开的只读行为数组；修复隐藏 ProjectBrowser 未初始化的书签导航。输出 build/desktop-0.136.0/ 与 dist/vrc-library-desktop_0.136.0_windows-x64.zip；真实工程 / NAS / 正在运行的旧桌面未改，无提交。
- **0.135.2 去除名称背景块**：Hierarchy 名称擦除原内容时还原 Unity 同一行的原生 hoveredItem 背景，不再以固定底色截断悬停行；保留整行选择、隔行底色与自定义图标 / 简洁显示。插件 0.18.2。正式 C# 编译、桌面 Go / vet / 独立构建通过；专用临时工程实测悬停 / 选中行与隔行底色，日志无 GUI 错误。输出 build/desktop-0.135.2 和 dist/vrc-library-desktop_0.135.2_windows-x64.zip；真实工程 / NAS 未改，无提交。
- **0.135.1 组件浮窗按钮整理**：固定与关闭使用统一 28×22 点击区和居中抗锯齿线形图标，加入普通悬停 / 按下、固定选中、关闭红色悬停，标题与拖动区域避让按钮。圆圈原本是固定，已改为图钉，不改变为最大化功能。插件 0.18.1。C# 编译、桌面 Go / vet 与独立构建通过，临时 Unity 实际验证固定和关闭 Hover / 点击；交付 build/desktop-0.135.1 与 dist/vrc-library-desktop_0.135.1_windows-x64.zip，真实工程 / NAS 未动，无提交。
- **0.135.0 图标清晰度与实际自定义流程**：`WorkspaceIcons.Available` 曾把 assetbundle 目录的低清浅色 Texture 塞进同一个绘制 cache；现在目录仅名称，Get 优先走 Unity LoadIcon（主题 / @2x / DPI），cache key 带 DPI 和主题，绘制对齐设备像素。浮窗从黑色小 + 改成「编辑图标」「自定义图片」按钮；右键选项也可换 / 加。`WorkspaceIconCustomization` 统一项目 Texture2D / Sprite GUID、独立图片副本导入、选项编辑及应用。新图标副本在 Assets/VrcLibrary/WorkspaceIcons，以 GUI / Uncompressed / no mipmap / NPOT None 导入，不改原资产。长行换行，底部按钮与图标不重叠。原生对象启停修复继续保留。213 项工作区 + 26 项正式源码包 GUI / 生命周期检查、C# / Go / vet / 构建通过；临时 GUI 实际选图片并应用到对象 / 书签。新版 `build/desktop-0.135.0/`、归档 `dist/vrc-library-desktop_0.135.0_windows-x64.zip`。真实工程 / NAS 不改，无提交。
- **0.134.2 实际对象启停点击修正**：Unity `GameObjectTreeViewGUI` 在 row callback 后再调用 `SceneVisibilityHierarchyGUI`，同一 x=0..16 的 GUI.Toggle 会被原生眼睛抢占。新 `WorkspaceHierarchyActivation` 在宿主原生 GUI 前捕获点击，末尾绘制勾选框；行位置经屏幕坐标归一到宿主坐标，避免标签栏 / 自定导航 / 滚动偏移。启用开关即使导航关闭也保留输入宿主包装，导航关闭仍显示原生工具栏。真正调用 SetActive，保留多选和撤销，不自动重置既有眼睛隐藏状态。26 项真实源码包 GUI / 生命周期检查与 198 项工作区检查通过；C# / Go / vet / 构建通过。新程序 `build/desktop-0.134.2/`、归档 `dist/vrc-library-desktop_0.134.2_windows-x64.zip`。真实工程 / NAS 不操作，不提交。
- **0.134.1 Hierarchy 右栏留白修正**：Unity `GameObjectTreeViewGUI.UserCallbackRowGUI` 无条件扣掉 `rightArrow.fixedWidth + margin.horizontal`；现在按实际 GUIStyle 恢复整行宽度，背景 / 隔行色 / 悬停 / 组件区域统一延伸到滚动条，组件只在 `showPrefabModeButton` 为真时预留原生按钮位。普通物体、嵌套对象和 FBX 模型不再额外留空。198 项工作区检查、正式 C#、Go / vet / 独立构建通过；临时密集列表 GUI 确认贴边。新版 `build/desktop-0.134.1/` 和 `dist/vrc-library-desktop_0.134.1_windows-x64.zip`。仅修改插件绘制，真实工程 / NAS 不动，未提交。
- **0.134.0 完整工作区对照重做**：用户明确拒绝 0.133 简化版，要求与本机 vFolders 2.1.9 / vHierarchy 2.1.5 一样的功能。按源码行为重做而非改名拷贝原商业代码，功能矩阵见 `docs/workspace-parity.md`。增加独立调色板和递归属性、真实预览取消 / 提交、完整目录图标、原生宿主 `m_OnGUI` 接管、每窗口 SessionState 历史、可拖拽书签、场景选择器、完整组件浮窗、团队存储 / Undo、旧 YAML / meta / 场景数据迁移、规则 API、Prefab / Scene Save As / 移动 / 复制 / Play 标识。`WorkspaceNativeWindow` 在脚本重载前还原宿主，避免重复接管；`WorkspaceObjectIdentity` 不把跨场景的旧销毁通知误当物体已消失；类型自动序列化可能创建空调色板实例，schemaVersion 负责初始化且保留用户有意清空的数据。`Editor.asmdef` 自动引用开启，Editor 脚本可直接用公开 API。已验证 198 项工作区、14 项正式源码包生命周期、184 项工程瘦身、35 项桌面面板检查；Go / vet / 正式 C# / 独立构建通过。新程序在 `build/desktop-0.134.0/`，归档 `dist/vrc-library-desktop_0.134.0_windows-x64.zip`。运行中的 Maya_RE / Milfy / 用户桌面版均未改，NAS 不动，不提交 Git。
- **0.133.0 工作区增强**（用户要求重做 vFolders / vHierarchy）：只读核对 Maya_RE 中两个原插件的菜单与数据结构，独立实现 `WorkspaceAppearanceData.cs`（ProjectSettings 元数据 / Undo / 稳定标识）、`WorkspaceAppearance.cs`（原生行绘制 / 组件检查）、`WorkspacePalette.cs`、`WorkspaceNavigator.cs`（原生导航栏 / 书签 / 场景 / 设置）、`WorkspaceTreeCommands.cs`（受保护的树展开反射）。功能和差异见 README。交付检查：85 项新功能 + 184 项工程瘦身 Unity 检查、35 项桌面面板检查、桌面 Go / vet、正式 C# 编译及独立构建通过；临时 GUI 查看导航栏 / 配色选择器 / 行装饰。新版 `build/desktop-0.133.0/`、`dist/vrc-library-desktop_0.133.0_windows-x64.zip`。原插件仍启用时自动暂停对应增强，不改其 EditorPrefs、不卸载；原数据不自动迁移。导航历史仅脚本会话；未保存物体外观会话标识在 sceneSaved 时迁移。场景书签从 GlobalObjectId 的场景 GUID 定位，支持移动场景后打开；切换前走 Unity 保存询问。Project 首次 Init 必须在 GUI 已就绪后进行，不能用无界面 batchmode 冒充树展开验证；新 `--suite workspace` 用全新临时有窗口工程，原默认清理测试继续 batchmode。真实工程 / 用户旧桌面版 / NAS 不改，未提交 Git。
- **0.132.0 文件夹树 + Project 窗口标记**（用户：多人适配包导入后有很多不用的模型文件夹，一个一个选太慢，要文件夹树；Project 窗口里标出未引用的）。Unity 窗口用 UI Toolkit 的 TreeView（虚拟化，扫描后才重建，勾选时只 RefreshItems），桌面版是按需展开的 HTML 树。标记用 `EditorApplication.projectWindowItemOnGUI`，大图标视图（rect 高于 22）画在图标左下角。实测时 Steam 窗口在前台，测试脚本拒绝抢前台：改用写 request.json 发起扫描、PrintWindow 按进程截图，不打扰用户。
- **0.131.0 工程瘦身看图 + Unity 窗口重做**（用户：要看图、插件 UI 不好看要重做；用户选了「大图网格可切列表」「和桌面版同一套样子」）。Unity 窗口改成 UI Toolkit（逻辑方法名不变，`TextureCleanupWindowProbe` 照旧能测）；**坑**：UI Toolkit 默认 flex-shrink 1，上面的标题 / 卡片 / 筛选栏会被中间的列表压扁重叠，`.uss` 里给它们 flex-shrink: 0。AssetPreview 默认缓存 50 张，一页 120 个会被挤掉，调到 512；大预制体要渲染几秒，等满 8 秒再退回图标。测试 Unity 窗口在后台时改了插件文件不会自动重新编译，要切到前面按 Ctrl+R。
- **0.130.0 桌面版里操作工程瘦身**（用户定的：放在「Unity 工程」页、桌面版里看和选、Unity 里确认）：「管理」抽屉工具栏「工程瘦身」打开 `projects.html` 的 `#slimDlg`；接口 `/api/cleanup/scan|state|recycle`（`desktop/texturecleanup.go`），插件 `CleanupBridge.cs`（ModInfo.cs 的请求轮询转过来）。改模信息里的入口已去掉。**坑**：① Unity 在后台时 `EditorApplication.delayCall` 不执行（update 里读请求照常），所以桥接直接在读到请求时扫描，并且 `focusUnity` 把这个工程的 Unity 窗口（标题以「工程文件夹名 - 」开头）提到前面；② 桌面版用 os.ReadFile 读 cleanup.json 时插件 File.Replace 会失败（「无法删除要被替换的文件」），桌面版改用 `readShared`（FILE_SHARE_DELETE），插件也重试；③ 插件 `[InitializeOnLoadMethod]` 把停在 scanning / confirming / recycling 的状态改成错误。实测用的是 `build/cleanup-audit/kaguya` 副本 + 单独的 Unity 窗口 + 假 LOCALAPPDATA 的桌面版测试实例（`build/desktop-test`），用户的 Unity / 桌面版 / 真实工程没动。
- **0.129.0 工程瘦身准确度实测**（用户问「准不准」）：在 `build/cleanup-audit/` 的副本上（辉夜-2026-08-10、Maya_RE，原工程只读；副本约 70 GB，用户自己删）用 `build/cleanup-audit/CleanupAudit.cs`（放进副本插件目录，batchmode **不能加 -nographics**，AAO 不支持）扫描 → 删掉全部候选 → 每个场景比丢失引用、场景依赖、渲染器材质贴图，每个 Avatar 调 `VRCBuildPipelineCallbacks.OnPreprocessAvatar` 比结果；两个工程都无变化。`static_graph.py` 按文件里的 guid 文字独立建图交叉核对，候选里没有场景能到达的。据此改了两处漏列：字符串同名单词不再保护（Maya +1.12 GiB）、BlendTree / VRC 菜单参数 .asset 成为内容（连带 +1.17 GiB）。还保留着的场景不可达资源主要是 PSD（按设计）。注意：比对时 lilToon 材质第一次读可能没有贴图属性（着色器还没加载），不是丢数据；SDK 自己的性能统计在 batchmode 下拿不到。，最近的 NAS 安装包 `dist\vrc-library_0.122.1_x86.fpk`（NAS 上：2026-10-28 用户自己装了 0.114.x，详情页已有「导入到当前工程」，具体是 0.114 的哪一版没核对；以前 0.93 之后一直暂不升级。升级要用户明确说，飞牛会弹「未经验证应用」声明由用户确认）。
- **商店只做 BOOTH**（0.94.0 用户要求「Ripper Store与闲鱼删掉 完全删掉」）：RipperStore、闲鱼的商店页、闲鱼找相似、两站读取与白名单都已删除，**不要恢复**。RipperStore *浏览器扩展*的兼容（下载说明格式、文件夹识别、`extension.go` 查询接口）是基础功能，保留。
- **BOOTH 商店**（侧栏入口，0.95.2 前叫「商店搜索」）：`store_catalog.go` / `store_catalog_booth.go` 读公开搜索页和商品资料，前端 `js/store-catalog.js` 仿 BOOTH 的筛选栏 + 商品网格 + 详情。「关注新品」（`store_catalog_follow.go`）用该账号在「BOOTH 已购」填的 Cookie 读 `accounts.booth.pm/dashboard`——**页面结构没用真登录核对过**，用户第一次用时留意；「最近浏览」只存浏览器 localStorage（BOOTH 原站的最近浏览在用户浏览器本地，读不到）。
- **完整商店浏览器**（`store_browser*.go`、`js/store-browser.js` 的 `openLegacyStoreBrowser`、`source-worker/browser_worker.py`）：只放行 BOOTH 及其登录 / 付款站点；两站删除后**界面上没有入口**，删除还是加回入口等用户决定。
- **桌面版**（0.102.0 起，用户要求做）：独立 Go 模块 `desktop/`（Wails v2.12.0，再新的要 Go 1.25；WebView2），`build-desktop.ps1` 输出 `build\desktop\`（`vrc-library-desktop.exe` + `vrc-library-server.exe`）。0.105.0 起起始页 `desktop/home.html` 让用户选（用户要求「不要定死」）：连接服务器（窗口直接导航到 NAS 页面），或本地素材库（`desktop/local.go` 在后台起 native 的 Windows 版，`127.0.0.1:18893`，作业对象保证随桌面程序退出；第一次建库的管理员用 `admin-handoff` 交接文件，密码不进命令行）。两种都不用 Wails 的 AssetServer 转发（它在 Windows 上把响应整个缓冲进内存）。页面跳走后 Wails 运行时不可用，**Mica 半透明窗口里菜单栏不显示**，所以 0.106.0 在素材库页面里加了「切换」（顶栏 `#desktopSwitchBtn`、登录页 `#deskSwitch`，链接到 `http://wails.localhost/?switch=1`，只在桌面窗口里显示：起始页打开素材库时地址带 `#vrc-desktop`，`login.go` / `js/desktop.js` 记进 sessionStorage。**不能靠 User-Agent**：Wails 只改发出的请求头，`navigator.userAgent` 不带 `wails.io`），快捷键 Ctrl+L 也行；连 NAS 时按钮要 NAS 升级后才有。`js/desktop.js` 在桌面窗口里加 `html.desktop`（半透明样式）并显示「切换」。0.107.0 起附带 vrc-get 1.9.2（MIT；它后来的版本改成 MPL 2.0，升级时随附说明要加源码地址）列 Unity 工程（`desktop/projects.go` + `projects.html`，只读）：工程清单读 VCC/ALCOM 共用的 `settings.json` 的 `userProjects`，因为官方发布的 vrc-get 不含 `vcc project list`（实验功能）；每个工程用 `vrc-get info project -p 路径 --json-format 1`（输出 `unity_version`、`packages[{name,installed,locked,requested}]`）。0.108.0 起额外功能从**工具轮盘**进（用户指定的打开方式：按住组合键弹轮盘、光标停在格子上、松开打开；用户选了只在桌面窗口里、Alt+Q、和素材库一致的简洁风）：`desktop/hotkey.go` 用 WH_KEYBOARD_LL 钩子截 Alt+Q（只在本进程窗口在前台时；按下时垫一个 vkE8 防止 Alt 单按激活菜单），`runtime.WindowExecJS` 把 `desktop/wheel.js` 注入当前页面（任何来源的页面都行），松开时调 `__vrcWheel.release()`。窗口菜单已去掉，Ctrl+L 也在钩子里。新功能加到 `wheel.js` 的 ITEMS（占位项 soon:true）。0.109.0 管理软件包（`desktop/packages.go` + `projects.html` 的抽屉；用户选「在桌面版里自己做 ALCOM 的功能」、先做包管理，0.110.0 已做**新建工程**（`desktop/create.go`：模板放在 `desktop/third_party/alcom-templates`，从 ALCOM 仓库 gui-v1.1.9 逐个下载、按 git blob SHA 核对过；`addUserProject` 只做文字插入、有测试），0.115.0 起有我们自己的 **Unity 插件**（`desktop/unity-plugin/com.hazyshore.vrclib`，嵌入式包，桌面版 `plugin.go` 一键装进工程 Packages），第一个功能是性能检查（`Editor/PerformanceStats.cs` 按 VRChat PC 等级表统计，VRC 组件按类型名反射、不引用 SDK；`PerformanceWindow.cs` 是 IMGUI 窗口）。用户定的：性能检查、贴图改色做成 Unity 插件，3D 预览不做，轮盘占位换成「找素材」；插件安装方式是桌面版一键装（不做 VPM 仓库）。**改了 C# 先编译检查**：`<Unity>/Editor/Data/NetCoreRuntime/dotnet.exe <Unity>/Editor/Data/DotNetSdkRoslyn/csc.dll`，引用 `Editor/Data/NetStandard/ref/2.1.0/netstandard.dll` 和 `Editor/Data/Managed/UnityEngine/*.dll`；再在临时工程里 `Unity.exe -batchmode -nographics -projectPath … -executeMethod …` 跑一遍（不要动用户真实的工程）。0.116.0 加了**改模信息**（用户要的：不用按运行就能在桌面版看模型大小、纹理、参数、动骨）：插件 0.2.0 的 `ModInfo.cs` 在场景改动后自动写 `Library/VrcLibrary/modinfo.json`，桌面版 `modinfo.go` / `modinfo.html` 读了显示，轮盘有入口。VRC 的参数、菜单、动画层也是反射读字段（`expressionParameters.parameters[].name/valueType/saved/defaultValue/networkSynced`、`expressionsMenu.controls[].subMenu`、`baseAnimationLayers[].type/animatorController/isDefault`、`ViewPosition`），在临时工程里用真 SDK 3.10.5 跑通过。0.116.1：用户问「Assets/milfy.unity 不能读吗」——插件只看 Unity 当前打开的场景（用户开着的是无标题空场景），所以加了场景列表和「在 Unity 里打开」（桌面版 → `Library/VrcLibrary/request.json` → 插件每秒看一次；这一步要 Unity 有窗口，batchmode 测不了，**没实机点过**），以及没挂 Descriptor 时列出像模型的物体。0.117.0：用户的辉夜工程有 141 个 MA 组件，场景里的数值（47 万面）远大于上传后，用户提到运行时才有的 `Packages/nadena.dev.ndmf/__Generated/…(Clone)`——所以插件进入运行模式 3 秒后另写 `modinfo-play.json`（NDMF 已处理），页面可切换；统计跳过 EditorOnly。批处理模式按不了运行，**运行后那份没实机验证过**（要看用户 Unity 里 Apply on Play 开着时是否真的是合并后的数值）。0.117.2：用户拿 NDMF 控制台（AAO 优化结果）对比说不准——查下来辉夜工程的插件还是 0.2.1，没有「运行后」那份；加了页面上的「更新插件」提示。AAO 结果的「前」是 MA 合并后的，「运行后」应对上「后」：用户截图里骨骼 693→538、PhysBone 98→97、影响骨骼 674→635、纹理内存 492.69→491.44 MiB、BlendShape 1152→299（我们没统计 BlendShape）。用户更新插件跑一次后要对一下。0.118.0：用户要「很全的信息」，参照 AAO 的优化结果——插件 0.4.0 在 `counts` 里按组写出各种数量（`ModInfo.cs` 末尾），页面概览「全部数据」，运行后视图显示「合并前 → 运行后」（按 Avatar 名去掉「(Clone)」对上场景那份）。Animator 层数是 Avatar Descriptor 里各动画层（含特殊层）控制器的层数之和，GameObject 数含根物体、去掉 EditorOnly——和 AAO 的算法不一定完全一样，用户对照后再调。0.118.1：用户辉夜工程「运行后」对照 AAO：骨骼 538、PhysBone 97、BlendShape 299、GameObject 1513 都对上；Animator 层数 138 对 137（可能是我们算了特殊动画层）、PhysBone 影响骨骼 518 对 635（我们扣掉了 Ignore Transforms）、纹理内存 468.48 对 491.44 MiB 有差——用户说「改成一样」→ 0.119.0：读了用户工程里 AAO 1.9.16 的 `Editor/Processors/OptimizationMetrics.cs`（MIT）——AAO 的大部分数值来自 VRChat SDK 的 `AvatarPerformance.CalculatePerformanceStats`（`new AvatarPerformanceStats(false)`，字段 polyCount / physBone.transformCount / boneCount / textureMegabytes / aabb …），只有 BlendShape、纹理内存、GameObject、Animator 层数是 AAO 自己算的。插件 0.5.0 的 `SdkPerf.cs` 反射调用 SDK 那个函数覆盖性能各项，AAO 自己算的四项照搬算法；临时工程里用真 SDK 3.10.5 跑通（fromSdk=true、特殊动画层不算）。用户工程里还要对一次。用户也想要的后续（我提的，用户还没定）：上传前检查（丢脚本、紫材质、参数超、视点）、运行模式下导出 Modular Avatar 合并后的数值、Quest 标准、导入素材前后对比。0.121.0 做了第二期「边改边找」（适配当前素体筛选、「已导入」标记、圆盘「导入到当前工程」；轮盘「找素材」0.121.1 按用户要求删了，用户手动在「适配模型」里选），在桌面版测试窗口里实测过（Alt+Q 用 keybd_event 模拟按住、右键拖动用 mouse_event）。0.122.0 做了**工程素材清单**（用户选的：导入记录 + 扫描工程比对，导出署名文本和 CSV；`native/guidindex.go`、`desktop/assetlist.go`、`js/desktop.js` 的 deskOpenAssets），0.122.1 按用户的意思搬进了改模信息（顶部「模型信息 / 素材清单」），素材库顶栏按钮去掉；因为改模信息没有素材库登录，加了只读凭证（`native/desktopmatch.go`，用户同意的做法：只能查清单和封面、30 天、设置里能撤销）。测过：Go 测试（凭证领取 / 撤销 / 不能当下载票据、桌面版只收本素材库的凭证）、模拟后端下的改模信息页、本地预览服务里的领凭证和撤销；真实工程 + NAS 上的大素材库还没跑过（对照表第一次建要多久、抽样够不够准待看）。0.122.1 还按用户的意思让素材库顶栏和标题栏连成一片（方案 A，只改样式；用户问过自绘标题栏，我说了难点，用户选了 A）。轮盘加了「AI改模」占位：用户说只做占位，做什么、用哪家模型都还没定。下一步：贴图改色（插件里）、上传前检查、Quest 标准、导入前后对比。0.114.0 已做**改模第一期**（用户的工序：选模型 → 建工程 → 装依赖 → 打开工程 → 边改边找素材导入；`desktop/modding.go`、`flow.html`、`unitypackage.go`、`guids.go`，素材库 `native/desktopdl.go`、`js/desktop.js`）：详情页「用它开始改模」「导入到当前工程」，当前改模工程记在 desktop.json，导入记录 imports.json；用户定的：Alt+Q 放宽到 Unity 在前台也能用，导入默认不备份（有开关）。**坑**：WebView2 只把主页面发出的请求交给 Wails，iframe（flow.html）里 fetch wails.localhost 会真的去连网络失败，所以接口请求经素材库页面 postMessage 转发、桌面程序按 CORS 只认窗口里的素材库（`corsPaths`）；`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` 对 Wails 无效（它自己传了参数），调试 iframe 只能把错误显示在页面上。测试时只用没装的 Unity 版本（2022.3.6f1）建工程，**没真的启动 Unity 导入**（`-importPackage` / `-openfile` 和从 Unity 前台按 Alt+Q 要用户实机确认）。第二期待做：按素体筛选适配的素材、轮盘「找素材」。0.113.0 已做**仓库管理、指定版本 / 降级 / 预览版、迁移工程**（`desktop/repos.go`、`migrate.go`；用户说做完这些就可以不用 ALCOM）；工具轮盘去掉了「依赖检查」（用户同意：不做全库扫描，以后「导入到工程」时只查那一个）。0.112.0 已做**在 Unity 中打开 / 添加现有工程 / 从列表移除**（`desktop/unity.go`；removeUserProject 只删那一项文字、有测试；真实启动 Unity 没在测试里点过，只测了「没装这个版本」的提示），0.111.0 已做**备份**（`desktop/backup.go`，排除规则照 ALCOM 的 `collect_notable_project_files_tree`，有测试；还没做从备份恢复——ALCOM 也没有）（和 ALCOM 一样：zip 排除 Library/Logs/obj/Temp，`工程名-%Y-%m-%dT%H-%M-%S.zip`，放 settings.json 的 projectBackupPath））。注意 vrc-get `remove -y` 会照删被依赖的包，卸载前要自己查 vpm-manifest.json 的 locked 依赖。UI 测试里往系统选文件夹窗口输路径：中文输入法会把 \ 和 : 变成「、」「：」，Win11 的选文件夹窗口也没有经典 Edit 控件，要用剪贴板粘贴（先确认前台是那个窗口再发按键，用完恢复剪贴板）。测试改动类功能时用假的 LOCALAPPDATA（复制 Repos 缓存 + 测试工程 + settings.json，defaultProjectPath 指到临时目录），**不要动用户真实的工程和 VCC 设置**。**但 vrc-get 不认 LOCALAPPDATA 环境变量**（它用 Windows 的已知文件夹 API 找 VCC 目录），所以它读写的永远是用户真实的 settings.json 和 Repos 缓存：0.109.0 起测试时它刷新了真实的仓库缓存；0.113.0 测试「添加仓库」时它把 anatawa12 的仓库加进了用户真实的设置，已立即用 `vrc-get repo remove --id com.anatawa12.main` 删掉并核对 19 个字段和 ALCOM 的备份一致。**以后不要在测试里跑会改设置的 vrc-get 命令（repo add / remove）**；我们自己的代码（addUserProject 等）认 LOCALAPPDATA，可以隔离。下一步打算：素材依赖清单 → 用 vrc-get 装缺的包 → 导入 unitypackage（装包、改工程前要先问用户）。路线：① 外壳（已做）② unitypackage 解析 + three.js 预览 ③ Unity 桥接插件 ④ Blender / ComfyUI 工具 + AI 编排。旧的 Electron 脚手架已删除。BOOTH 接口 / 推送调研见 `docs/booth-integration-research.md`。
- **搭配图**（`js/board.js`、`boards.go`、`boardbooth.go`、`js/qr.js`）：12 种风格预设，访客可用（`/api/boards` 保存仍不给访客）。二维码编码器是自写的，用户手机扫过前不要说「已验证」。
- **AI 搜源**（`source_gpt.go`）：用户填写兼容 Responses 的 Base URL、模型和 API Key，密钥只存后端。说明见 `docs/source-gpt.md`。
- **自动搜图**：Google 识图 API（Cloud Vision）是默认引擎，**还没拿真密钥实测**；Lens / Bing 走 NAS 上的 `vrc-source-worker` Compose（浏览器组件 + Mihomo）。部署记录 `docs/source-worker-deploy.md`。
- **BOOTH 代理**：NAS 上 mihomo 映射 `127.0.0.1:7890`，素材库填 `http://127.0.0.1:7890`，代理不可用时自动直连（`docs/booth-proxy.md`）。
- **用户桌面版连的是外网地址 http://103.40.14.91:51896/**（转发到 NAS）。2026-10-28 实测这条路在并发时会断连接：30 个并发请求有 4 个在 5 秒时被断开、零响应（服务器自己的 ReadHeaderTimeout 是 10 秒，所以是转发那一层）。桌面窗口里样式或分类树没下载到，页面就空白。0.114.1 起样式、脚本带内容指纹长期缓存（`staticcache.go`），没下到时页面自动重新载入，GET 接口断开时重试。调桌面窗口里的页面：用 `-tags production,devtools` 编一个，Ctrl+Shift+F12 打开 DevTools（`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` 对 Wails 无效）。
- **外网访问**：HTTPS 端口 18892，Let's Encrypt（Cloudflare DNS-01），域名 `vrclab.hazyshore.com`，FRP 透传 TLS。飞牛反代 https://vrc-library.hazyshore.5ddd.com/ 。

## 2. 项目基本信息

- 飞牛（fnOS）应用「VRC 素材库」，appname `vrc-library`，项目目录 `D:\Fnos\vrc-library`（git 仓库，分支 main；`build/`、`dist/` 不入库）。
- Go 原生后端 + 原生 JS 前端（`native/static/`：`index.html`、`styles.css`、`js/` 下按功能拆开的 28 个脚本，打包时嵌入）。脚本是普通 `<script>`（不是模块），按 index.html 里的顺序加载、共用全局作用域；`main.js` 必须最后（里面调 `init()`）；加载时就执行的顶层代码不能调用后面文件里的函数（调用时才解析的不受影响）。
- 资源库：NAS `/vol1/1000/VRChat Resource Library`（约 15,000 项）。
- 访问：飞牛 https://hazyshore.5ddd.com/ ，应用 HTTP 端口 18891 不对外。
- 搜图组件是独立的 Docker 服务（`source-worker/`，Python + Playwright），单装 fpk 没有搜图能力。

## 3. 构建与测试

- Go：`D:\Fnos\_go-runtime\go\bin\go.exe`（1.24.6），需要设 `GOTOOLCHAIN=local`。依赖 golang.org/x/crypto 固定 v0.39.0（更新的要 Go 1.26）。
- 打包：在 `D:\Fnos\vrc-library` 运行 `powershell -NoProfile -File build.ps1`。依次跑 `go test`、`go vet`，编译 Windows 预览程序（`build/vrc-library-preview.exe`）和 Linux 程序，跑前端测试，然后生成并校验 fpk。整个过程约 10 分钟，在后台跑并把输出写到文件，看「前端测试：N 项通过」和「已打包并校验」两行。
- 只跑 Go 测试：`cd native` 后 `GOTOOLCHAIN=local <go.exe> test -count=1 ./...`（可加 `-run`）。
- 前端测试：`node tests/ui/run.mjs [预览程序]`（build.ps1 自动跑，`VRC_SKIP_UI_TESTS=1` 跳过）。用 Node 自带 WebSocket 走 CDP 驱动无界面 Edge（带 `--disable-sync --disable-background-networking`），测试库由 `tests/ui/fixture.mjs` 生成在临时目录。改了前端交互就在 `run.mjs` 里加一项。
- **测试卡住不动**（日志停在某一项很久）：多半是上次残留的测试浏览器 / 预览程序。结束命令行含 `vrc-ui-profile` 或 `remote-debugging-port=93` 的进程，以及 `node.exe`、`vrc-library-preview.exe`、跑 build.ps1 的 powershell，再重跑。
- 搜图组件测试：`source-worker/test_worker.py`、`test_browser_worker.py`。
- build.ps1 必须保存为带 BOM 的 UTF-8，否则 Windows PowerShell 按 GBK 读、中文会把引号吃掉。
- 本机试运行：`go build -o <scratch>/x.exe .`（或直接用 `build/vrc-library-preview.exe`），再 `x.exe -listen 127.0.0.1:18899 -data <数据目录> -roots <测试资源库> -admin "名字:密码"`，用内置浏览器打开。改动类请求要带 `X-VRC-Request` 头。
- 打补丁的坑：
  - 仓库是 `* -text`，文件 LF / CRLF 混用（如 main.go、accounts.go、CHANGELOG、README、run.mjs、detail.js、main.js、menu.js、organize.js 是 CRLF；styles.css、index.html、store-*.js、board.js、新 Go 文件是 LF）。改完用 Python 对比 `git show HEAD:<文件>` 的 `\r\n` 数量核对；这个 Bash 里 `grep -c $'\r$'` 不可信。Python 写文件要 `newline=""`。
  - `gofmt -w` 会把 CRLF 文件改成 LF，别对 CRLF 文件用；CRLF 的 Go 文件用 `tr -d '\r' < x.go | gofmt -l` 判断。
  - 别在 bash heredoc 里写含反斜杠的 Python（`dist\vrc-…` 里的 `\v` 会变成控制字符，曾弄出 NUL 字节）。用 Write 工具把脚本写成文件再跑，或用 Edit 工具。
  - `login.go` 的登录页是 Go 反引号字符串，里面的 JS 不能用模板字符串（星空跃迁动画单独放在 `static/js/login-warp.js`，经免登录路由 `/login-warp.js` 读，那里可以随便写）；`page.eval` 的反引号模板里也不能再嵌反引号模板。

## 4. 回归教训（改代码前先看）

改代码引出过下面这些问题，都是用户先发现的。动到相关地方时照着检查。

**每次提交前必做**（0.88–0.93 那次用户自己改完代码后，我接手提交时发现的两类问题）：

1. **换行符被改乱**：编辑脚本把 `styles.css` 整个从 LF 写成了 CRLF，一处小改动的 diff 变成 4285 行（实际只改了 153 行）；`main.js`（CRLF）里混进了 2 行 LF；HANDOFF 里原本带 CR 的行被 Edit 工具去掉。提交前逐个改动文件和 `git show HEAD:<文件>` 比 `\r\n` / `\n` 的数量，风格不一致就改回原样（Python 读写都用 `newline=""`）；`git diff --stat` 里行数明显比实际改动多，十有八九是换行符。新文件跟同目录同类文件保持一致。
2. **HANDOFF 过时**：「当前本地版本」停在旧版本、安装包名对不上，「NAS 上的素材库」写的还是 0.90.0（实际已是 0.92.0）。每升一次版本就同步改 HANDOFF「现状」里的本地版本、安装包名；NAS 上装了新版本（或用户决定不升级）时同时改 NAS 那一条。新会话会先读这份文件，过时的内容会直接误导后面的判断。

顺带：新加的 JS 要按仓库原有风格排版（不要压成一行），Go 注释用中文，跟周围代码一致。

**改功能时**：

1. **改了匹配 / 搜索规则，要让存下来的旧结果作废**（0.95.3）：批量找 Booth 号把「找过的素材」永久记在 `batchfind.json`，0.83.3 改进了搜索却没把 `batchRules` 加一，结果用户 2000 个没来源的素材里，以前没找到的全被默默跳过，「再找一遍」只找了 3 个新的。凡是**结果会落盘、下次跳过**的功能（批量找、自动搜图任务、更新提醒的 `versionRule` 等），改了判断逻辑就把对应的规则版本号加一；跳过了什么要在界面上说出来，并给「全部重来」的入口。
2. **改了接口返回的结构，要把所有调用方一起改**（0.85.5）：`api/item` 从直接返回素材改成 `{ item, booth, … }` 后，搭配图的 `boardFillLinks` 还按旧结构取，把整个对象拼进链接，存出了 `https://booth.pm/ja/items/[object Object]`。改返回结构前先 `grep` 前端所有用到这个接口的地方（包括 board.js、owned.js 这类后加的功能），并给已经存坏的数据写修复（`boardBadLink` / `boardRepairLinks`）。

另外几条开发时踩过、测试能拦住的：
- styles.css 里的 `:hover` 规则必须包进 `@media (hover: hover)`（有测试检查）；`prefers-reduced-motion` 里要取消悬停位移时，写成 `@media (hover: hover) and (prefers-reduced-motion: reduce)`。
- 改 HTML 结构时留意 JS / CSS 依赖的类名：0.94.0 简化布局时 `catalog-booth` 类没人再设，BOOTH 红色主题整个丢了。

## 5. 必须遵守的约定

- **每次改动都要升版本号**（改 `VERSION`；交付过的版本之后再改就要新版本号，飞牛不接受同版本覆盖安装），并在 `CHANGELOG.md` 写一条；涉及功能说明的同步更新 `README.md`；本文件「现状」里的版本号一起改。
- 跟用户用**中文**交流；不清楚性别时不用「他」。
- 用户说「Commit the working tree changes with a sensible message.」才提交，提交信息结尾加 `Co-Authored-By` 行。
- **删除策略**（2026-10-12 用户定的）：删除就是移进资源库里的隐藏文件夹 `.vrc-回收站`，可以恢复；不自动清理；删除功能默认关闭，在「设置 → 回收站」里手动打开；只有在回收站里再次确认才「彻底删除」。
- **NAS**：
  - 默认只读查看。查看前用户要先自己登录飞牛，我不输密码。
  - 要在 NAS 上做任何改动（装应用、改 Docker、改配置），必须用户明确要求。
  - 用浏览器在应用页面执行 `fetch('api/…')` 就能读数据，比如 `api/items?limit=500&offset=`、`api/state`。
- 应用会开放给其他账号（成员、访客）用，涉及权限的功能默认要保守，限制必须在服务器上做，页面上的隐藏只是为了好看。
- 搜图：不要把「部署成功 / 连通」说成识图可用，不要承诺全库命中率；不自动解验证码，不自动绑定候选。

## 6. 架构要点（容易踩坑的地方）

### 账号与权限（accounts.go、visibility.go、spell.go、quota.go）
- 角色：admin / member / guest。`requiredRole` 是权限表（没列出的改动类请求默认要管理员）；`authMiddleware` 做认证、CSRF（`X-VRC-Request` 头）、按角色放行。成员逐项权限 `account.Perms` + `can()`。
- 访客：`guestAllowed` 白名单之外一律 403；能看的素材由 `visibility.allows` 决定（成人内容 + 屏蔽的分类），素材列表、分类树、缩略图、原文件、标签页、贡献页都按它过滤。成人内容判断见 `isAdultLocked`（手动标记 > BOOTH R-18 > 成人分类）。
- 下载：`/raw` 要 `canDownloadItem`（有下载权限，或念魔法咒语解锁了这个素材，7 天）。成员每日下载限量在 quota.go，贡献分可兑换当日额度。
- `userByToken` / `userByName` 返回 `account.snapshot()` 深拷贝，别直接改共享的 map（以前会触发并发 map 致命错误）。
- 登录锁定按 账号+IP / IP / 账号 三档计数；`clientIP` 只用 RemoteAddr（HTTPS 走 PROXY 协议拿真实地址），不信任 X-Real-Ip。
- 在线：心跳 30 秒、90 秒窗口，pagehide 时发 bye；手机锁屏 / 后台标签页会停心跳，所以另外显示「5 分钟内用过 N 台」。

### 扫描与移动（scanflow.go、fileops.go、strays.go）
- 每轮扫描持有 `fileOpsMu`，移动和扫描不会重叠（以前重叠导致移动落下文件）。移动时 `companionEntries` 现场补上索引外的同名图片 / 说明。
- 前端乐观移动：`moveItemsTo` 先动界面，请求串在 `moveQueue` 上；后端 `patchMoved` 立刻改索引，`rescanSoon` 3 秒去抖后再扫。扫描后 ID 会变，旧 ID 经 `lib.idAlias` 仍可用，读素材一律用 `lib.item(id)`。
- 「残留图片」检查（strays.go）：和自己压缩包分开了的「仅图片」，可按最近一次移动方向并回。

### 贡献（contrib.go、js/contrib.js）
- `lib.contrib(r, …)` 记分并按 keys 防重复（整理 7 天内同一素材只算一次），撤销移动时 `revoke`。得分规则管理员可改。
- 排行和趋势所有人可看（`trend` 参数选账号）；记录带素材名，只有管理员能看别人的。
- 得分飘字：POST /api/* 的响应由 `withPoints` 包一层，这次请求得的分写进响应头 `X-VRC-Points`；core.js 的 fetch 钩子读到就调 fx.js `showPoints`。在 `writeJSON` 之后才记的分不会进响应头。

### HTTPS（https.go、acme.go、proxyproto.go）
- HTTPS 和 HTTP 共用同一个 handler。证书优先级：ACME > 上传的 > 自签（自带 CA，10 年）。ACME 用 Cloudflare 令牌（要 Zone:Read + DNS:Edit），剩 30 天自动续。
- 开了 PROXY 协议时，没有协议头的连接直接断开。用户本机开 Clash（198.18 假 IP）时会连不上，直连就好。

### 来源核对与自动搜图（sources.go、source_fetch.go、source_search.go、source_verify.go、source-worker/）
- 候选存在 `settings.SourceReviews`（按 bindKey），只有人工确认才绑定。自动搜图任务 `source-search.json`，组件密钥 `source-worker.json`，都不进普通备份。
- `/source-verify`（管理员）：只转发组件固定的 `/verification`、`/verification/input`，操作限点击 / 滚动 / 按键 / 输入 / 放弃，搜索运行时拒绝。
- 同一 bindKey 有多个素材时 `sourceItemForAttempt` 会跳过（防写错），这不等于内容已确认重复。

### Google 识图 API（source_vision.go）
- 自动搜图的 `vision` 引擎：`searchSourceItem` 里 engine=="vision" 时不找浏览器组件，直接 `searchVision`（POST vision.googleapis.com，`X-Goog-Api-Key` 头，经 `boothNet` 代理）。密钥 `source-vision.json`，接口 `/api/source-vision`（管理员）。
- `visionCandidates` 排序：商品页含完全相同图 > 部分相同 > BOOTH 图床（`booth.pximg.net/…/i/<号>/`）完全相同 > 部分相同 > 相似；最多 6 个。密钥 / 计费 / 未启用 / 429 → `Blocked`，任务暂停。间隔 2 秒。

### 访问 BOOTH 的代理（netproxy.go）
- `boothClient` 的 Transport 是 `boothNet`（`proxyFallback`）：设了代理先走代理，出错 / 超时 / 代理回 502·503·504 时当次改直连并冷却 5 分钟；配置在数据目录 `network.json`，接口 `/api/network`（管理员，POST `{proxy}` 保存、`{action:"test"}` 测速）。
- 管 BOOTH、Vision API，以及 `sourceImageCDN` 名单里的图床（0.66.2：候选商品图 / Lens 缩略图走 `fetchSourceImage`，读到一次存 `source-previews`）。`sourceHTTP`（其他商店的任意商品页）故意保持直连：它靠自己解析域名、拦内网 IP 防 SSRF，经代理就失效了；名单是固定公网域名，所以可以走代理。

### BOOTH 商店（store_catalog*.go、js/store-catalog.js）
- `/api/store-catalog` 只认 `platform=booth`；返回前统一清理（只留 BOOTH 商品链接和 `booth.pximg.net` 图），库内对应每次按当前账号可见范围重算，不进缓存。公开列表缓存 2 分钟（`catalogPublicCache`），关注新品按账号缓存（`followCache`）。
- 前端每次搜索 / 看详情都带序号和 AbortController，旧请求的结果不会盖掉新的；读取中 `catalogSkeleton()` 画占位卡片。

### 分类文件夹（folders.go、fileops.go 的 handleMkdir）
- `/api/rmdir` 只删整棵子树没有任何文件的文件夹（`emptyDirTree` 检查后从深到浅 `os.Remove`），授权目录本身不能删；mkdir / rmdir 后用 `noteEmptyDir` / `forgetEmptyDir` 改 `index.EmptyDirs` 并重建树，不等扫描。

### 前端
- 全局 `svg { width: 20px; stroke: currentColor }` 是给图标的，图表、吉祥物等要自己覆盖（`.contrib-chart svg`、`.brand-mascot`）。
- styles.css 里的 `:hover` 规则都要包进 `@media (hover: hover)`。动画都要尊重 `prefers-reduced-motion`。
- 深色样式写两遍：`@media (prefers-color-scheme: dark)`（guard `:root:not([data-theme="light"])`）和 `:root[data-theme="dark"]`。主题默认浅色，登录页按 localStorage `vrclib.loginTheme` 跟随。
- 自绘下拉 `select.js` `enhanceSelect`，原 `<select>` 移进 `#<id>Box`；要按角色隐藏时注意外框。
- 类名 `.member-only` 的意思是「非管理员才显示」，访客要隐藏的用 `.no-guest`。
- 触屏：`CAN_TOUCH` 开长按拖动，`TOUCH`（hover:none + pointer:coarse）才去掉卡片 draggable；手机 ≤600px 长按只弹菜单。不少 Windows 电脑 `maxTouchPoints` = 10，别用它判断触屏。
- 特效函数：`sparkleBurst`（spell.js）、`flyCardsTo` / `bumpTarget` / `popFav` / `showPoints` / `bindMascot`（fx.js）。

## 7. 待办与待验证

- **RipperStore 接入**：素材库 API 在 `extension.go`（测试 `extension_test.go`），协议见 `docs/extension-api.md`。下一步扩展端增加可信基址、最小主机授权及只读连接器，实测会话；按实际收集商品汇总待核对/可能缺少，不当作全站覆盖。分类与文件传输分阶段验收，Windows 下载路径不能直接给 NAS 读取。
- **改进自动搜图**：验证码问题改走官方 Vision API（0.66.0）。下一步：用户开通 Google Cloud 并填密钥后，在 NAS 上先单项、再小批量实测命中率；再看误报（候选排序、要不要按封面相似度过滤）。
- **BOOTH 代理**：已上线并测通（2026-10-20）。观察实际使用中补资料 / 搜索 / 商品图是否正常、代理断开时回退是否生效。
- **关注新品**：用户装上后用真实 BOOTH 登录看一次，读不出或商品名不对就按真实页面改 `parseBoothFollow`。
- **完整商店浏览器**：删掉（后端、组件、Docker 补丁）还是在 BOOTH 商店里加管理员入口，等用户决定。
- 涉及手机 / iPad 的交互（触屏拖动、0.63.0 的拖动放大）要用户真机确认。
- 一次没能复现的 Go 测试失败（0.60.0 时）：再遇到时留意带 sleep / 后台扫描的测试（TestOnlineDevices、移动后扫描相关）。
- 文案：长说明压缩、「素材 / 商品 / Booth 商品号」术语统一（0.50.4 时计划单独做）。
- 想法：左侧分类树加筛选框、「我的模型」置顶；设置里其余原生下拉换成自绘下拉。

## 8. 已知问题

- 测试库里识别不出 Sio（测试库没有 Single 文件夹）。用户 NAS 上没这个问题。
- 绑错 Booth 号时，当时已下载的 `[BOOTH-02]` 这类商品图不会自动删（换绑会清理应用自己下载的）。
- 没有「解除绑定」：下载说明里会写回商品链接，解除后重新扫描又会读回来；要改只能重新绑定。
- 合并补全只合并同一个 Booth 号的「多模型版」，单模型适配下各模型的单独版不参与；没有 Booth 号的零散压缩包不会被拉进来。
- 后端 `kind=archive` 筛选还在，界面入口在 0.63.1 删了。

## 9. 文件索引（native/）

| 内容 | 文件 |
|---|---|
| 入口、路由、素材接口 | `main.go`、`intro.go`、`diag.go` |
| 扫描与识别 | `scan.go`、`scanflow.go`、`watch.go`、`archive_list.go`、`analysis.go`、`avatars.go`、`titleclean.go` |
| 文件操作 | `fileops.go`（移动、撤销、新建文件夹）、`folders.go`（删除空分类）、`strays.go`、`trash.go`、`merge.go`、`dirmerge.go`、`namefix.go`、`upload.go`、`freespace_*.go` |
| BOOTH | `booth.go`、`refresh.go`、`boothfind.go`、`batchfind.go`、`booth_rebind.go`、`booth_rename.go`、`covers.go`、`gallery.go`、`notes_write.go`、`updates.go`、`matchtime.go`；已购/免费鸡蛋 `boothowned.go`、`boothfree.go`，断线续传 `boothdownload.go` |
| 来源核对、自动搜图 | `sources.go`、`source_fetch.go`、`source_search.go`、`source_vision.go`、`source_verify.go`（+ `source-verify.html`） |
| 扩展只读查询 | `extension.go`、`extension_settings.go`（设置 → 浏览器扩展）、`js/extension.js`；协议 `docs/extension-api.md` |
| BOOTH 商店 | `store_catalog.go`、`store_catalog_booth.go`、`store_catalog_follow.go`、`js/store-catalog.js`；完整商店浏览器 `store_browser.go`、`store_browser_fnos.go`、`js/store-browser.js` |
| 搭配图 | `boards.go`、`boardbooth.go`、`js/board.js`、`js/qr.js` |
| AI 搜源 | `source_gpt.go` |
| 访问 BOOTH 的代理 | `netproxy.go` |
| 账号、权限 | `accounts.go`、`login.go`、`visibility.go`、`spell.go`、`quota.go`、`activity.go` |
| 贡献 | `contrib.go` |
| HTTPS | `https.go`、`acme.go`、`proxyproto.go` |
| 分类方案、整理建议 | `plan.go`、`subplan.go`、`suggest.go`、`suggest_knn.go` |
| 标签、发现 | `tags.go`、`tagdict.go`、`discover.go` |
| 其他 | `dups.go`、`health.go`、`thumb.go`、`preview.go`、`backup.go` |
| 前端 | `static/index.html`、`static/styles.css`、`static/js/*.js`（按功能命名，如 `organize.js` 移动、`guest.js` 访客、`fx.js` 动效） |
| 打包 | `build.ps1`、`scripts/build_fpk.py`、`fnos/manifest`、`fnos/ui/config` |
| 搜图组件 | `source-worker/`（`worker.py`、`compose.yaml`、`seccomp_profile.json`）；部署记录 `docs/source-worker-deploy.md`；BOOTH 代理 `docs/booth-proxy.md` |
