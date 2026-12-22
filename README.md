<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 素材库</h1>

<p align="center">
  把散落在不同文件夹里的 VRChat 素材整理到同一个库。保留原文件，在 Windows 上看封面、查适配、核对商品来源，再把选中的包导入 Unity 工程。
  <br><a href="#multi-store"><strong>五家商店（1.0.8 Preview 1）</strong></a> · BOOTH、Gumroad、Payhip、Jinxxy、itch.io
  <br>在 NAS 上用飞牛 fnOS 或 Docker 自托管，也可共享 Windows 本地库。手机和电脑浏览器、Windows 桌面版及 Mac 预览版都能连接同一个库。
  <br>维护者的日常素材库含 <strong>15,408 项 VRChat 素材，共 3.2 TB</strong>。 <a href="#nas-indexing">查看 NAS 索引实测</a>
  <br><sub>项目维护者 · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>下载正式版 1.0.7</strong></a> ·
  <a href="#preview-108"><strong>试用 1.0.8 Preview 1</strong></a> ·
  <a href="#release-107">查看 1.0.7 的改动</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#搭配图">搭配图</a> ·
  <a href="#unity-插件与-ai-改模">Unity 插件与 AI 改模</a> ·
  <a href="GUIDE.md">使用指南</a> ·
  <a href="native/static/docs/robot-integrations.md">机器人接入</a> ·
  <a href="#使用边界与免责声明">使用边界与免责声明</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="当前版本" height="20"></a>&nbsp;
  <a href="#windows-x64"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#preview-108"><img src="https://img.shields.io/badge/macOS-Apple%20Silicon-333333?logo=apple&amp;logoColor=white" alt="macOS · Apple Silicon · Preview" height="20"></a>&nbsp;
  <a href="#fnos"><img src="docs/readme/badge-fnos-zh.png" alt="飞牛 fnOS" width="74" height="20"></a>&nbsp;
  <a href="#docker"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord 服务器" height="20"></a>&nbsp;
  <a href="#qq-group"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ 群 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="VRC 素材库 Windows 桌面版实机截图，左侧是模型分类树，右侧是带商品封面的素材卡片">
  <br>
  <sub>Windows 桌面版实际界面。</sub>
</p>

<a id="preview-108"></a>

## 1.0.8 Preview 1 新功能与下载

Mac 用户可以在本机建库，也可以连接已有服务器。上传前会按文件内容查重，已有素材可以直接补传文件。在「设置 → 储存空间」可查看素材、离线商品资料和缓存各占多少空间。

在「BOOTH 已购与免费鸡蛋」打开「每日鸡蛋」，可将免费文件直接收入素材库。「照图找件」支持用 BOOTH Lens 框选衣服或发型搜索，公开包需要自行配置 API Key。

| 预览版下载 | 安装与使用 |
| --- | --- |
| [Windows x64](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-desktop_1.0.8-preview.1_windows-x64.zip) | 完整解压，运行 `Start-Preview.cmd`。管理 Unity 工程、导入素材包和 AI 改模请用 Windows 版。 |
| [macOS · Apple Silicon](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-macos-arm64-1.0.8-preview.1.zip) | 需要 macOS 13 或更高版本。解压后打开 `VRC 素材库.app`。应用仅作临时签名，未经 Apple 公证，系统可能拦截启动。 |
| [fnOS x86-64 · 0.1.30](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-test_0.1.30_x86.fpk) | 已用飞牛开发者证书签名。在「应用中心 → 手动安装」安装或升级 `vrc-library-test`。支持商店加速和节点测速。 |

> 预览版使用独立配置。整理和写回仍会修改所选文件，请用素材副本试用。飞牛两版默认都用 HTTP `18891` 和 HTTPS `18892`，同一台 NAS 上请先停用正式版。

[预览版说明与全部下载](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [校验值](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/SHA256SUMS.txt) · [浏览器助手 0.1.5](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-browser_0.1.5.zip) · [独立商店浏览器](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-store-browser_1.0.8-preview.1.zip)

<a id="multi-store"></a>

## 在一个库里管理五家商店的素材

> **五家商店需要 1.0.8 Preview 1 或开发版。** 连接服务器时，商店功能取决于服务端版本。正式版 1.0.7 的内置商店可浏览 BOOTH，其他商店可记录商品链接和名称。

买衣服前想确认库里有没有这件？在侧栏打开「素材商店」，切换平台，粘贴商品链接，就能核对库内记录。已有 ZIP 想补上出处？打开素材详情，点「关联商品」粘贴链接。每件素材只绑定一个商品，换绑时保留本地文件。

| 商店 | 怎么找商品 | 怎么把已购文件放进素材库 |
| --- | --- | --- |
| BOOTH | 按关键词、模型、分类和价格筛选 | 在「BOOTH 已购与免费鸡蛋」读取已购、礼物和免费下载记录，补下缺件或新版。 |
| Gumroad | 搜索关键词或粘贴链接 | 用浏览器扩展读取购买库，勾选可下载的文件入库。服务端定时同步需另配独立浏览器组件。 |
| Payhip | 筛选当前公开目录或粘贴链接 | 按店铺读取购买记录，或导入已保存的购买页。文件从原站下载后上传。 |
| Jinxxy | 筛选当前公开目录或粘贴链接 | 手动标记已拥有或批量导入链接，文件从原站库存下载后上传。 |
| itch.io | 搜索关键词或粘贴链接 | 用个人 API 密钥同步购买记录，检查文件更新并选择要下载的版本。 |

**离线查看商品资料。** 管理员可在「设置 → 识别与分类 → 商品资料」统一管理五家商店。BOOTH 沿用 TXT 下载说明和商品图。其余四家默认把 Markdown 介绍、原图和动图保存在素材旁，视频保留链接。已有绑定可点「补齐已绑定商品」。

**在浏览器里查库。** [VRC 素材库助手](extensions/vrc-library-browser/README.md) 可复用 Chrome 或 Edge 的登录状态，在商品页查库、拖入文件。服务器读不到 Gumroad、Payhip、Jinxxy 或 itch.io 的公开资料时，可按需开启扩展自动补全。各平台的同步和下载方法见[多商店使用指南](docs/multi-store.md)。

**Payhip 返回 HTTP 202 或 403 时**，在能打开商品的浏览器中保存网页，回到已关联的素材详情点「导入网页」。支持 HTML 和 MHTML，也能手动填写介绍、选择封面。要浏览保存的目录，在「素材商店 → Payhip」点「导入目录网页」。

<a name="能做什么"></a>

<a name="从挑素材到发成片"></a>

## 什么情况下值得选 VRC 素材库？

| 我想做什么 | 正式版 v1.0.7 可以怎么做 |
| --- | --- |
| 只有一台 Windows 电脑，能直接用吗？ | 解压桌面版，点「本地素材库」，选已有的素材文件夹。首次扫描沿用原目录和素材文件。打开素材详情，核对商品来源后，选择要导入 Unity 的包。 |
| 手机上挑好的衣服，回电脑能接着用吗？ | 手机浏览器打开素材库地址，Windows 桌面版在「连接服务器」里填同一个地址。用同一账号登录，就能在手机收藏衣服，回到电脑从收藏里选包导入 Unity。访客和成员的权限可分别设置。 |
| BOOTH 买过的素材，能直接下载到库里吗？ | 可以。在「BOOTH 已购与免费鸡蛋」连接自己的账号，读取已购、礼物和免费下载记录。已有文件可核对后绑定商品；缺的文件可单个或批量下载到指定分类。入库后，在 Windows 桌面版选中素材包，导入当前 Unity 工程。 [从 BOOTH 已购到 Unity 工程](#booth-to-unity) |
| 两包同款衣服，哪一包该留？ | 先对照目录和文件。如果一包有 Airi 版、另一包多了 Manuka 版，就在「可补全」里预览合并方案。 |
| 它为什么说这件衣服适配 Airi？ | 卡片会标明依据来自 BOOTH 商品资料、素材名还是压缩包内文件。「共通素体」会单独标出其他同素体模型的衣服。批量找 BOOTH 时也能核对候选商品后再绑定。 |
| 发成片时，怎么列出衣服和发饰的出处？ | Windows 端管理 VCC / ALCOM 工程、VPM 包和备份。从当前工程的素材清单复制署名，或把清单送进搭配图，给照片配上商品封面和 BOOTH 链接。 |

**接到自己的工作流。** 支持导入 VTube Studio 模型和百度网盘素材，也为 QQ、Discord、Telegram 等机器人提供 HTTP API。

<a id="nas-indexing"></a>

### NAS 索引实测

实测使用维护者日常运行的飞牛 fnOS NAS，配备 AMD Ryzen 5 5600GT 和 16 GB 内存。以下耗时取自服务端目录索引日志。

- **2026 年 12 月 4 日（测试版 `0.1.7`）** — 首次授权素材目录后，服务端读取了 8,658 个文件夹，未复用文件夹索引，用时 **5.1 秒**。
- **2026 年 12 月 7 日（测试版 `0.1.9`）** — 当日库中有 15,408 项素材，共 3.2 TB。这次更新重读了 8 个文件夹，索引新增和移除各 2 项，用时 **1.4 秒**。

<a id="release-107"></a>

### 1.0.7 更新内容

- **从其他素材库迁入**。支持 VRCAL、MioVRCA、ItemManager 和 AvatarVault。核对目录后逐项选择素材和 BOOTH 链接，复用已有原件，只复制缺少的文件。
- **下载待入库与多目录**。Windows 本地库可同时索引多个素材目录。监听浏览器下载目录和百度网盘目录，识别待入库的素材包、商品目录和 Unity 工程。
- **Unity 工具**。兼容的 Avatar 工程可以从桌面端一键安装「Avatar 测试与上传」。MMD 本地播放器支持倍速，加入 PhysBone 风场，并改进层级物体启停和 T-Pose 恢复。
- **整理与设置**。设置按功能分组，首次建库可直接打开迁入入口。迁移备份可选类别，搭配图可按 BOOTH 链接恢复高清封面。

[下载当前正式版](https://github.com/hazyshore/vrc-library/releases/latest) · [1.0.8 Preview 1](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [完整更新记录（中文）](CHANGELOG.md) · [复测 BOOTH 匹配样本](docs/booth-match-samples.md)

## 侧边栏能做什么

分类树上方的七个图标从左到右排列。分类树对应库里的文件夹；有整理权限时，选中分类后点「＋」可建子分类，也可以把素材拖到目标分类。

| 入口 | 什么时候用 |
| --- | --- |
| 公告板 | 看管理员发布、置顶的通知和未读提醒，也能读到从 GitHub 配置的远程公告。 |
| 浏览（标签 · 店铺 · 模型） | 按风格、服装、发型等标签翻已有素材，按店铺看收藏了这位作者的哪些作品，或打开模型素材表看各模型有哪些类别、各有多少件。 |
| 以图搜源 | 本地压缩包只有封面、忘了出处时，用配置好的 AI 搜源或 Google 识图 API 找候选商品页。把本地封面和商品图并排核对，再确认来源；也可手动补链接，或标记无公开来源。 |
| 照图找件 | 拿一张参考图找造型时，AI 可以拆出前发、马尾、上衣等部位，分别在本地库和 BOOTH 找相似素材，选中的部件组成拼装清单。配置 BOOTH Lens 后还可框选衣服或发型找同款。 |
| 搭配图 | 把 Avatar 成片和工程素材清单放在一起，用连线标出衣服、发饰和道具，导出带商品信息的 PNG。勾选附加底图和编辑数据后，以后还能重新排版。 |
| BOOTH 已购与免费鸡蛋 | 读取自己买过、收到或免费下载过的商品，核对哪些文件已经在库里，绑定或排队补下缺件；也可浏览免费素材、查看档位和可下载文件。 |
| 素材商店（1.0.7 中为「BOOTH 商店」） | [预览版可切换五家商店](#multi-store)，核对库内已有素材。BOOTH 还支持关注新品、愿望单降价和最近浏览。打开商店需要「商品来源与 BOOTH」权限。 |

<a name="sidebar-screenshots"></a>

<p align="center">
  <a href="docs/readme/booth-store.png"><img src="docs/readme/booth-store.png" width="950" alt="在顶部切换五家商店。BOOTH 商品卡片会标出库内匹配、已购和礼物状态。"></a>
  <br><sub>在顶部切换五家商店。BOOTH 商品卡片会标出库内匹配、已购和礼物状态。</sub>
</p>

<details>
<summary>展开「每日鸡蛋」浏览与一键入库界面</summary>

<p align="center">
  <a href="docs/readme/booth-free-items.png"><img src="docs/readme/booth-free-items.png" width="950" alt="按日期查看全部免费、部分免费和热门商品。选好入库分类后，点「一键入库」下载免费文件。"></a>
  <br><sub>按日期查看全部免费、部分免费和热门商品。选好入库分类后，点「一键入库」下载免费文件。</sub>
</p>

</details>

<details>
<summary>展开「照图找件」示例，查看部位拆解和候选对比</summary>

<p align="center">
  <a href="docs/readme/part-finder-overview.png"><img src="docs/readme/part-finder-overview.png" width="950" alt="彩色连线把参考图中的前发、马尾和发饰指向两侧的候选素材，方便逐个对照。"></a>
  <br><sub>彩色连线把参考图中的前发、马尾和发饰指向两侧的候选素材，方便逐个对照。</sub>
</p>

<p align="center">
  <a href="docs/readme/part-finder-outfits.png"><img src="docs/readme/part-finder-outfits.png" width="950" alt="向下查看 BOOTH Lens 找到的主衣装和下装。「库里有」标出已收录的素材，点「＋」加入拼装清单。"></a>
  <br><sub>向下查看 BOOTH Lens 找到的主衣装和下装。「库里有」标出已收录的素材，点「＋」加入拼装清单。</sub>
</p>

</details>

<details>
<summary>展开本地素材的三种浏览视图：标签、店铺、模型素材表</summary>

<p align="center">
  <a href="docs/readme/browse-tags.png"><img src="docs/readme/browse-tags.png" width="950" alt="标签页把圣诞、冬天等当季标签与热门服装标签放在一起，卡片上的数字是本地素材数。"></a>
  <br><sub>标签页把圣诞、冬天等当季标签与热门服装标签放在一起，卡片上的数字是本地素材数。</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-shops.png"><img src="docs/readme/browse-shops.png" width="950" alt="店铺页列出每家店在库里的素材数量、标签和代表封面。"></a>
  <br><sub>店铺页列出每家店在库里的素材数量、标签和代表封面。</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-avatars.png"><img src="docs/readme/browse-avatars.png" width="950" alt="模型素材表按行列出模型、按列统计素材类型，可以横向查看 Airi 的衣服、发型和饰品数量。"></a>
  <br><sub>模型素材表按行列出模型、按列统计素材类型，可以横向查看 Airi 的衣服、发型和饰品数量。</sub>
</p>

</details>

<a name="booth-to-unity"></a>

## 从 BOOTH 已购到 Unity 工程

1. **先盘点已有文件。** 例如一件衣服同时提供 Airi 和 Manuka 版。打开「BOOTH 已购与免费鸡蛋」，连接自己的 BOOTH 账号并读取清单；对照商品下的文件，把库里已有的包绑定到商品。需要的版本缺了，可以单独下载，也能把「库里没有」的文件批量加入队列。确认目标分类后，文件直接进素材库。下载入库需要上传权限。

2. **再选工程和包。** 回到 Windows 桌面版，打开这件衣服的详情，点「导入到当前工程」，也可切换到另一项 VCC / ALCOM 工程。界面会列出可读取的 `.unitypackage`、所在压缩包和大小，并标出材质包或应先导入的包。给 Airi 改模时，可只勾 Airi 版及它需要的共用材质；导入前可选备份工程。

3. **检查依赖，再交给 Unity。** 桌面版准备所选文件，列出识别到的依赖和工程已有文件。缺少且可安装的插件可逐项确认安装，SDK 提示可到工程管理里核对。目标工程收到包后，在 Unity 里按顺序确认导入窗口；回到工程的「管理」可查看导入记录。

<p align="center">
  <a href="docs/readme/booth-purchases.png"><img src="docs/readme/booth-purchases.png" width="950" alt="已购清单按商品列出文件。同一套衣服的 Airi 版、Manuka 版和共用材质可以分别下载。"></a>
  <br><sub>已购清单按商品列出文件。同一套衣服的 Airi 版、Manuka 版和共用材质可以分别下载。</sub>
</p>

[已购与下载指南](GUIDE.md#浏览商店核对已购)

## Unity 插件与 AI 改模

在 Windows 桌面版打开「Unity 工程 → 管理」，给目标工程安装或更新 **VRC 素材库工具**（`com.hazyshore.vrclib`）。Unity 编译完成后，编辑器菜单栏会出现「VRC 素材库」。回到素材详情点「导入到当前工程」，选择需要的 `.unitypackage`，最后在 Unity 核对导入清单。

| 内置工具 | 能用来做什么 |
| --- | --- |
| Avatar 测试与上传 | 选中场景中的 Avatar，构建 Windows 本地试穿包，或打开 VRChat SDK 的 Builder 页确认发布。桌面版一键安装需要 Unity 2022.3 或更新版本，以及 VRChat Avatars SDK 3.10.6 至 3.10.x 正式版。 [使用说明](desktop/unity-plugin/com.hazyshore.avatar-builder/README.md) |
| 性能检查 | 查看 Avatar 的三角面、材质槽、纹理内存等指标，选中对应对象定位开销。 |
| 更新改模信息 | 把当前 Avatar 的网格、材质、贴图、表情参数和 PhysBone 信息更新到桌面版，方便在工程的「改模信息」里核对。 |
| 工程瘦身 | 从场景依赖找出疑似未用资源，在 Project 窗口标记候选。可先保护指定目录，核对后分批回收，误收时从备份恢复。 |
| 修复 T-Pose | 将身体骨骼恢复到导入时的 T-Pose 或 A-Pose，也可使用参照模型的姿势。 |
| 合并相同 PhysBone | 预览衣服、头发或整个 Avatar 上可合并的组件，勾选后生成优化配置。需要 VRChat Avatars SDK 和 Avatar Optimizer。 |
| PhysBone 风场（Preview） | 拍照时可在 Unity Play 模式调风向、风力和阵风，观察头发和衣摆的摆动。安装 VRChat Avatars SDK 和 Modular Avatar 后，还能把风源随模型上传，在游戏里的「拍照自然风」菜单调节。 |
| MMD 本地播放器（Preview） | 在 Humanoid 角色上播放舞蹈 VMD 或 AnimationClip，可配镜头 VMD 和音乐。支持同步变速、拖动进度和循环播放，进入 Play 模式还能检查头发、衣摆的物理效果。 |
| 插件汉化 | 给已安装的 EreMorph、MochiFitter、柔影着色器、AvaPo! 和 Mesh Separator 启用简体中文，也可恢复原语言。 |
| Animator 信息 | 在原生 Animator 图中直接看动画片段、Blend Tree、参数类型和 Write Defaults 混用提醒。 |
| 工作区增强 | 给 Project 文件夹和 Hierarchy 物体设颜色、图标和书签。用层级引导线和场景选择器定位对象，也可直接在 Hierarchy 中启用或停用物体。 |

<details>
<summary>工程里的其他插件从哪里来？</summary>

桌面版「素材库插件」按工程类型列出**你自己的库里**可见的模型插件或世界插件，可以搜索并导入。「常用插件推荐」则提供按需安装的第三方 VPM 包：

- Avatar 工程可用 **Modular Avatar** 装配衣服和菜单，**lilToon** 调整卡通材质，**Avatar Optimizer** 优化网格，**Gesture Manager** 测试手势和表情，**VRCFury** 制作开关和动画。
- World 工程可用 **AudioLink** 让材质和特效随音乐变化，**VRWorld Toolkit** 检查场景设置并辅助构建。

</details>

**让 AI 帮你改模。** 打开桌面版「AI 改模」，选好工程，在「AI 设置」填入所选服务商的 API Key。用「报错检查」可以分析 Unity 编译错误，逐项确认建议后再写入脚本。要让 AI 操作场景，在「让 AI 动手」按提示安装或更新 **AI 工具**，打开目标工程并等编译完成。

例如，先导入发饰，再告诉 AI：“把刚导入的发饰挂到当前 Avatar 的头部，给它加一个开关。” 想调五官，可以在「捏脸工作台」对照参考图调节模型已有的形态键。装配完成后在 Unity 里检查效果并保存场景。分析报错时，相关日志和脚本会发送给你选的 AI 服务商。

[查看 Unity 工程与改模指南](docs/unity-workflows.md)

## 搭配图

发 Avatar 照片时，可以用一张搭配图回答“这套造型用了哪些素材”。从侧栏打开「搭配图」，拖入照片，按素材名、BOOTH 链接或商品号找出衣服、头发和配件。把素材卡片拖到照片旁，再把连线端点拖到对应部位。

<p align="center">
  <a href="docs/readme/outfit-board-polaroid.png"><img src="docs/readme/outfit-board-polaroid.png" width="950" alt="拍立得样式的搭配图，商品封面围绕 Avatar 照片排列"></a>
</p>

排好后可以换成拍立得等样式，导出 PNG，也可以点「复制清单」，把部位、素材名和 BOOTH 链接一起贴进帖子。想以后换照片或调整卡片，导出前勾选「附加底图和编辑数据」，下次用「导入搭配图」打开这张 PNG 就能接着改。

<details>
<summary>展开查看选素材和调整标注的界面</summary>

从左侧素材库挑选商品，已选卡片排列在照片两侧

<p align="center">
  <a href="docs/readme/outfit-board-picker.png"><img src="docs/readme/outfit-board-picker.png" width="950" alt="从左侧素材库挑选商品，已选卡片排列在照片两侧"></a>
</p>

拖动卡片和连线，标出发饰、雨伞等素材在照片中的位置

<p align="center">
  <a href="docs/readme/outfit-board-callouts.png"><img src="docs/readme/outfit-board-callouts.png" width="950" alt="拖动卡片和连线，标出发饰、雨伞等素材在照片中的位置"></a>
</p>

</details>

## 快速开始

第一次试用，可以先选一个已有的素材文件夹。扫描完成后，在顶部选你常用的适配模型，打开一件熟悉的衣服，看看它的封面、适配依据和商品来源。

下方是正式版 1.0.7 的安装步骤。使用 Mac 或试用多商店功能，请看 [1.0.8 Preview 1 安装说明](#preview-108)。预览版需手动更新。

Windows 桌面版、飞牛 FPK 和 Docker 镜像可从 [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) 获取，也可以[从源码构建](#从源码构建)。登录后应用会检查版本，也可在「设置 → 关于」手动检查。[应用版本检查](docs/app-updates.md)

### Windows x64

解压整个桌面版 ZIP，运行 `vrc-library-desktop.exe`。选择电脑上的素材文件夹，或连接已有的素材库服务器。

### fnOS

在飞牛应用中心手动安装 x86-64 FPK，授权素材目录后打开应用。[飞牛安装说明](GUIDE.md#安装)

### Docker

在 Linux x86-64 主机上，可从 Docker Hub 拉取 `hazyshore/vrc-library`，或导入发布页的镜像归档。默认端口是 `18891`。[Docker Hub 镜像](https://hub.docker.com/r/hazyshore/vrc-library) · [安装与更新说明](website/install/docker.md)

## 从源码构建

**自己部署，也能自己维护。** 仓库提供服务端、Windows 和 macOS 客户端、Unity 插件的源码和构建脚本。自有代码采用 [MIT 许可](LICENSE)，可以按自己的需要修改、构建和部署。

准备 Go 1.24.6、Python 3 和 Pillow。飞牛包构建默认使用 Node.js 和 Edge 或 Chrome 运行前端测试。在 PowerShell 中按实际安装位置填写 `-GoRoot`。

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

桌面版输出到 `build/desktop/`，飞牛包输出到 `dist/`。[完整构建说明](GUIDE.md#构建)

在 Apple Silicon Mac 上安装 Go 和 Xcode 命令行工具，运行 `bash build-macos.sh`。应用和 ZIP 输出到 `build/macos/`。[macOS 构建与测试](docs/macos-desktop.md)

## 更多资料

[多商店使用指南](docs/multi-store.md) · [浏览器扩展](extensions/vrc-library-browser/README.md) · [BOOTH 筛选与已购](docs/store-browser.md) · [百度网盘导入](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [机器人 HTTP API](native/static/docs/bot-api.md) · [更新日志](CHANGELOG.md)

## 合作伙伴

特别感谢 [@sthsmall](https://github.com/sthsmall) 开发并维护 [BOOTH Lens](https://booth.catlee.fun/)。接入其 API 后，「照图找件」可以拆解整套穿搭，也可以框选单个部位搜索同款。

感谢焦糖可可授权「每日鸡蛋」使用 [BOOTH Daily](https://loliice.github.io/booth-daily/) 数据，可浏览免费、部分免费和热门商品。

## QQ Group

遇到 Bug 或有改进想法，可以在素材库「设置 → 关于 → 诊断与支持」点「反馈问题或建议」，提交到项目的 [GitHub Issues](https://github.com/hazyshore/vrc-library/issues)。也可以在 QQ 搜索群号 `1102570050`，交流使用体验或反馈问题。

## 爱发电

<a href="https://afdian.com/a/hazyshore"><img src="native/static/docs/afdian-support.png" width="276" height="96" alt="在爱发电支持 hazyshore"></a>

如果 VRC 素材库帮到了你，欢迎通过爱发电支持项目的开发和维护。

## 使用边界与免责声明

**请尊重创作者的素材授权。** 购买、收礼、免费下载或给朋友开账号，都不会自动扩大素材许可。开通成员下载、转发咒语或让机器人向群聊发图、发文件前，请确认作者允许该内容以这种方式提供给这些接收者。仅供浏览时请关闭原件下载，只做机器人查询时优先回复官方商品页。

在适用法律允许的范围内，项目作者、维护者及贡献者不因提供本软件而对第三方自行上传、共享或转发素材引发的侵权争议或损失承担责任。自托管实例和机器人由其实际运营者管理。

[完整声明与权利反馈说明](native/static/docs/usage-notice.md)

## 许可

自有代码采用 [MIT 许可](LICENSE)。第三方组件的许可和署名见[第三方许可说明](THIRD-PARTY-NOTICES.md)。
