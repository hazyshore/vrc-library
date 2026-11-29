# 自动搜图组件（source-worker）NAS 部署记录

从 HANDOFF.md 挪出来的详细记录：镜像版本、实测过程、截图位置。按时间倒序，新的在上面。
HANDOFF.md 只留最新状态的一行摘要；**以本文最上面一段为准**，后面的段落里写的「当前」「最新」都是当时的状态。

注意：`.env`、订阅、`dist/source-proxy/` 里的东西是密钥，不要打印、提交或公开。

## 2026-10-20 补充：Lens 整图选区与跳过原因

- **最新运行 fullimage4**（`vrc-source-worker:0.64.0-fullimage4`，ID `sha256:f2e6efc0d3f67804e52d919f526c51f88dc1ddfbada54f273b18ceb9b91868fa`）。用户再次亲自通过验证码后，fullimage3 在原页面续搜，未重传，但仍选区失败。终端读取 cropTrace 证实：初始 L10/T28/R50/B100，drag-0 后 L0/T0/R41/B72，drag-3 后 L59/T28/R100/B100——是整块平移而非缩放。Google 装饰手柄盒中心在交点内侧约 28px，隐藏 range 中心也不能用。fullimage4 的 `lens_drag_points` 改由图片矩形与四边百分比计算真实交点（例如初始左上应是 402.5,211.2，而非 429.34,238.84），向图片边缘拖动。13 单元测试通过，沙箱浏览器夹具已模拟“控件中心内移 28px、不触发缩放”的真实陷阱，也通过。
- fullimage4 还捕获 SIGTERM 并在 Playwright 所在线程关闭 context，让容器停止时有机会保存浏览器资料。新版本已构建启动；随后同一 Maya Lace Garter 的新请求再次遇 Google 验证，**尚未完成 fullimage4 的 NAS 整图实测**。已发异步问题请用户再次完成当前验证，等待「已完成」后仅点击原素材「搜索当前素材」复用此页，不重启、不重传。当前 iframe 中的两个终端都是旧容器，诊断需开 fullimage4 的新终端。订阅、节点配置、宿主端口与数据卷未变。
- 用户已当场授权「完成本次 Google 验证并继续实测」。代理在 source-verify 远程画面里处理当前验证码两轮，连续换题并两次显示 `Verification challenge expired`，还有一次 `Please try again`，**没有通过**，不得归咎为已确认的网络故障或声称验证成功。当前需要用户亲自在已保留页面完成，已发异步问题让其完成后回复「已完成」。不要重启 fullimage3 或重传图片；通过后点击原素材「搜索当前素材」，代码应复用同一页面。截图 `build/nas-source-deploy-20261020/verification-expired.png`。
- 关于“为什么每次都有验证”：Google 官方说明把程序/自动化搜索以及共享 VPN 上其他人的自动请求列为触发异常流量的原因，来源 `https://support.google.com/websearch/answer/86640?hl=zh-Hans`。本地生成的 Mihomo 配置为 url-test、interval 600、tolerance 100（只读取了这些非秘密字段）；可能自动换出口，但当前这一轮截图的出口一直相同，不能说自动切节点就是已证实根因。未改变代理配置、节点或订阅。不能保证通过一次验证就能跑完 5000 项。
- 用户通过第一次验证码后反馈验证窗口仍为局部。实际重试 fullimage1 后失败，原生页明确显示「无法确认 Google Lens 已选择整张封面」，没有存候选；不能把第一版称为 NAS 实测通过。随后 fullimage2 改用可见角手柄（`[jsname=BQAtqd]`）代替隐藏 range 的坐标，并记录安全的 cropTrace/lensCrop/控件标签供诊断，选择失败也保留页面。fullimage2 的下一次搜索又先遇验证码。
- **当前运行 fullimage3**（镜像 `vrc-source-worker:0.64.0-fullimage3`，ID `sha256:ef281103c68ffabfa90f90d76d64f2fbef1a6b045ec76f4610bc1b1ddf874a39`），新增同一引擎+JPEG 哈希在验证后直接复用保留页面；不再关掉验证成功的页、重新上传。同一素材的选择失败重试也复用现场。12 项单元测试和本地沙箱拖动测试通过，**真实 NAS 四边仍未核验成功**。目前这张 Maya Lace Garter 再次遇验证码并暂停，验证页保留，正询问用户是授权代理完成本次 CAPTCHA 还是自己完成。回答后继续本次会话，不重启组件、不重新上传。截图 `build/nas-source-deploy-20261020/fullimage3-awaiting-verification.png`。
- `/verification` 现附带 lensCrop/cropTrace/controls（只含渲染几何、百分比、控件标签，不含 URL、密钥、图片外发），原生页面暂不显示这些额外字段。如还失败，可在新容器终端通过组件鉴权读取该响应，仅打印这三个字段，切勿打印 image 或环境密钥。NAS 上旧终端绑定的是 fullimage2，重建后需重新打开新容器终端。
- 用户反馈 Lens 经常自动框局部，已用其 Maya Lace Garter 封面在真实 Lens 页面复现，展开编辑器后四角 range 显示 left 10%、top 28%、right 51%、bottom 100%。可访问的四个 `input[type=range][data-corner-type]` 分别以 0/1/3/2 表示左/上/右/下。Home/End 在 Google 的纵向控制上不可靠，不能直接用它们设置选区；已通过鼠标拖动验证全图 0/0/100/100。
- `worker.py` 新增 `lens_crop`、`select_lens_full_image`，按渲染图片边界拖左上、右下两个角，等待搜索响应空闲并复核四边后再采候选。不确认整图则返回明确失败，不能当无结果或保存局部候选。候选证据标注「Google Lens 整图」，新缓存键避免旧局部缓存复用。未改素材库原生程序，仍为 0.64.0。
- 组件 11 项单元测试通过，网络拦截的本地真实沙箱浏览器拖动/替换面板测试通过（脚本 `build/source-worker-offline-tools/test_full_image.py`）。部署生成脚本 `prepare_full_image.py`，材料在忽略目录 `dist/source-fullimage/`。
- NAS 同一 Compose 项目已本地构建并启动 `vrc-source-worker:0.64.0-fullimage1`，镜像 ID `sha256:247ad367fdbe83865b778ff2129d68e9dd2d0aabd8e81adde7393f1251c5a141`，以 verify1 为基础 COPY --chown 脚本，保留 Mihomo、密钥、端口及数据卷。仅测试了用户所示 Maya Lace Garter 一项，再次遇 Google 验证而暂停，**尚未在 NAS 真实请求中完成整图/候选实测**。验证窗口已打开等待用户，未操作验证码；截图 `build/nas-source-deploy-20261020/fullimage-awaiting-verification.png`。用户完成后继续此单项验证，不自动跑全库。
- 跳过来自 `sourceItemForAttempt` 的 bindKey 冲突保护：有压缩包按第一个文件名+大小，无压缩包按素材 ID；多项同 key 则不搜索/写候选，不代表已核实内容重复。NAS 搜索 anaka_fairy 实见 3 项，目录分别 Kikyo/发型 Hair、Imeris、Maya/发型 Hair，其中 Kikyo/Maya 显示此跳过，Imeris 显示未搜；未删除、合并、重命名或绕过保护。对用户解释时不要笼统说三项都是真重复。

## 2026-10-19 补充：0.64.0 人工验证窗口

- 最新实测：用户已亲自完成 Google 验证。重试同一素材 0035 成功，1/1 处理完成、1 项有候选、0 失败，自动收集 5 个待核对候选（4 BOOTH、1 Jinxxy）。首项 Karin CAT TECHWEAR `https://booth.pm/ja/items/5070785`，已显示本地封面与候选封面对照；未勾人工核对、未确认绑定、未启动全库。截图 `build/nas-source-deploy-20261019/verified-search-candidates.png`。此结果覆盖下方“仍为 0 候选、等待验证”的历史状态。
- 新增管理员页面 `/source-verify`，来源核对的自动搜图工具栏可打开。原生服务仅转发固定 `/verification`、`/verification/input`，组件密钥留在服务端；管理员登录与 POST CSRF 保护沿用现有机制，搜索运行时拒绝操作。没有新增 VNC 端口或通用远程浏览入口。
- worker 无头模式遇验证也保留同一个 Playwright 页面，截图与人工点击、滚动、文字、受限键盘输入都作用在该会话。只允许控制 Google/Bing 页面；放弃关闭页面但保留浏览器资料。不会自动解验证码，也不会自动恢复批量搜索。
- NAS 已本地构建 `vrc-source-worker:0.64.0-verify1`，镜像 ID `sha256:fb7c5c9472177446d6f715e73134afb52ead23cd3f0d4ea09b9155ea486b6584`。沿用原项目目录、18893 回环端口、Mihomo 及两个数据卷，2 个容器均已启动。部署材料在忽略目录 `dist/source-verify/`，生成脚本 `build/source-worker-offline-tools/prepare_verify_deploy.py`。
- 本地 Go 全部测试、go vet、36 项前端测试及 worker 9 项测试通过；沙箱浏览器用网络拦截的本地假页面验证了截图、点击、输入和丢弃流程，未操作真实验证码。安装包 `dist/vrc-library_0.64.0_x86.fpk`。
- 用户当场确认飞牛的未经验证应用责任声明后，0.64.0 已覆盖升级，保留现有管理员设置。实机再次仅搜索样本 0035，任务遇验证暂停；管理员验证页已显示同一 NAS 浏览器内 Google reCAPTCHA 的 “I'm not a robot” 复选框，画面与轮询正常、页面无控制台错误。未点击或解真实验证码，等待用户亲自完成后再手动重试。仍为 0 候选，未批量启动。截图 `build/nas-source-deploy-20261019/verification-window.png`，验证页 `https://vrc-library.hazyshore.5ddd.com/source-verify`。

## 2026-10-19 补充：NAS 自动搜图组件部署

- 最新状态：用户确认有 Clash/Mihomo 订阅但未装客户端，要求在 NAS 安装。用户已在本地私有文件填入订阅并明确回复「已保存」，授权保存到 NAS Mihomo 配置并直接向原订阅服务取节点。订阅及生成配置位于忽略目录 `dist/source-proxy/`，不要打印、提交或公开分享。
- Mihomo v1.19.30 已安装在现有 vrc-source-worker Compose 项目里，服务名 mihomo，项目现有 2 个运行中的容器。Docker Hub 官方镜像拉取一直 0%，已取消该拉取任务；改用 MetaCubeX 官方发布的 Linux amd64 v1 程序（资产 SHA256 `cbe553d0319a414bd3a372c5976a252155b2c4882b66bce88a4d6bba9571a553`，已对照官方发布 API 校验），借已有 vrc-source-worker:0.63.1 本地镜像构建约 51 MB 的新增层。实际镜像 `vrc-source-proxy:mihomo-v1.19.30`，镜像 ID `sha256:bb323d9c934c8626257c9bbad058d9c6aded59934f664f8544633dc975c82ccb`。
- source-worker 的 SOURCE_WORKER_PROXY 现在直接设为 http://mihomo:7890，仅 Chromium 使用。Mihomo 无宿主端口、无 host 网络、无 TUN/NET_ADMIN，管理 API 关闭。订阅配置只读挂载，不进入镜像；缓存保存在 mihomo-data 数据卷，默认每 24 小时更新订阅，Google 204 自动测速选节点。其他应用/容器没有配置代理。
- 代理接入后样本 0035 的 Google Lens 已进入搜索页面，但返回验证/访问限制，任务按设计暂停；Bing 已能上传图片，返回「无法处理这张图片」。两次测试均未取得候选，未启动全库批量；不得把安装或连通当作识图命中。此记录覆盖下方早期「目前没有代理」「代理未配置」的状态。截图 `build/nas-source-deploy-20261019/proxy-installed.png`，部署生成脚本 `build/source-worker-offline-tools/prepare_mihomo.py`。
- 后续诊断：在组件容器内 urllib 访问 Bing 返回 HTTP 200（约 0.7 秒）；Chromium 被定向到 cn.bing.com 图片页，没有可见的图片上传入口（仅有隐藏的 Visual Search 结果图标）。Google HTTPS 直连报 URLError / Errno 101 Network is unreachable。用户明确回复「目前没有代理」。因此访问条件仍未解决，不能宣称真实匹配可用。
- worker.py 已增加 SOURCE_WORKER_PROXY（http/https/socks5，无凭据 URL，仅 Chromium 使用）、分阶段错误提示、Bing 地区版缺失入口的明确错误，以及启动失败后的 Playwright 清理，7 项单元测试通过。
- 最终 NAS 使用 `vrc-source-worker:0.63.1-netfix1`（镜像 ID `sha256:1b7acf8d57c6d85a79df7ec8f8705f86d7fe1ee40e9741338d7306990a26d38c`）：以已导入的 0.63.1 本地镜像为基础，通过 Dockerfile.patch 的 COPY --chown=pwuser:pwuser 打入配套 worker.py，没有重新下载浏览器/依赖。离线 Compose 含可选代理环境及此局部构建，已取消脚本挂载。初试挂载遇到 NAS ACL 权限，临时给脚本加过 Everyone 读取数据，最后已删除该规则、恢复仅 Owner；.env 与目录权限未变。单项 Bing 测试已在素材库明确显示「当前地区页面未提供图片上传入口」，组件保持运行。代理未配置，真实候选仍为 0。
- 用户明确授权在已登录的飞牛 Docker 中配置。已使用 NAS 本地镜像 `vrc-source-worker:0.63.1` 创建 Compose 项目 `vrc-source-worker`，设置自动重启，回环地址 `http://127.0.0.1:18893`，素材库连接配置已保存。未改动其他服务，未启动全库批量搜索，也未确认任何商品来源。
- 项目目录：`/vol4/1000/Docker/vrc-source-worker-offline_0.63.1/vrc-source-worker-deploy/vrc-source-worker`。`.env` 为专用密钥，不要打印或提交。实际目录的 seccomp 文件已经修复，NAS 上此前上传的 ZIP 仍是修复前版本；本机 `dist/vrc-source-worker-offline_0.63.1/vrc-source-worker-deploy.zip` 已更新。
- 飞牛兼容修复：`seccomp_profile.json` 添加 `openat2` ALLOW（否则 runc 初始化报 unsafe procfs / ENOSYS），`clone3` 返回 ENOSYS（否则 glibc 创建线程失败）；Compose 在 cap_drop ALL 后加 SYS_CHROOT。更改已同步 source-worker 源文件。只重新“启动”旧容器不会加载新 seccomp；需停止项目后用“构建”重新创建容器，不需要重新下载镜像。
- 已在 NAS 容器终端用镜像内 SearchBrowser 独立启动并关闭沙箱浏览器，输出 BROWSER_LAUNCH_OK；素材库已完成 HTTP 连接。真实样本 `0035`（Karin / 卡琳衣柜）分别测试 Google Lens 和 Bing，均显示浏览器搜索超时，0 个候选。不能把部署成功当作识图可用：下一步诊断 NAS 外网访问及引擎页面控件兼容性。临时终端已断开，未变更网络代理。
- 本地离线镜像包已经 Docker Desktop 加载验证。修复后的配置在 NAS 实测；本轮本地 Docker Desktop 引擎不在线，未重复本地容器测试。截图与记录在 `build/nas-source-deploy-20261019/`；镜像包与部署记录在 `dist/vrc-source-worker-offline_0.63.1/`。

## 2026-10-17 补充：0.48.0 自动搜图

- 用户澄清：要自动搜图收集候选，自己只做最终判断；0.47.0 手工搜图不满足此目标。
- `native/source_search.go` 管理组件配置、后台队列与缓存缩略图；`static/js/source-auto.js` 为控制入口。`source-worker/worker.py` 独立 Playwright 服务，`compose.yaml` 及 README 提供 NAS / Windows 部署方式。NAS 尚未部署或写入。
- `/api/source-worker`（管理员）连接保存；`/api/source-search` GET 查看、POST 管理员 start/stop/resume/retry。任务存 `source-search.json`，密钥单独 `source-worker.json`，缓存 `source-previews/`；三者不进普通备份。重启不自动上传。
- 测试图片和诊断保留在忽略目录 `build/booth-image-test/`。无界面 Google 遇到验证；Bing 可从 0035 封面导出 Karin Cat Techwear，后备按词搜索 BOOTH 能找到 5070785。不要将图片提词 + 名称检索声称为视觉匹配，也不要承诺 5000 项命中率。
- 最终验证：Go 全量测试、go vet、34 项前端回归、5 项 Python 测试通过；最终构建只改后台完成提示和组件上传步骤，复跑 Go / vet / Python。安装包 `dist/vrc-library_0.48.0_x86.fpk`、组件 `dist/vrc-source-worker_0.48.0.zip`，已校验 ZIP 无密钥且代码与源码一致。
- 真实外部搜索仍未达到稳定可用：此前 Bing 实测成功返回 3 个候选（含 5070785），后续 0035 与 Runa_hairset 均被 Bing 明确提示 Unable to process this search。已修复先打开图搜窗口再使用上传按钮的文件选择器，错误单独记录为失败；没有冒充无结果。不要将此测试版说成已解决 5000 项匹配。
- 最终本地界面截图 `build/source-auto-preview/auto-source-status.png` 展示实际失败状态。测试只使用公开封面和本地虚拟 ZIP；NAS 未部署、未写入。浏览器组件需单独运行，单装 FPK 不具备搜图环境。
