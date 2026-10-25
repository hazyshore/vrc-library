# 自动搜图浏览器组件

需要浏览 BOOTH、RipperStore、闲鱼原站时，使用另一个[完整商店浏览器组件](README-browser.md)，不复用这里的地址或登录资料。

素材库 0.48.0 的后台任务会自动读取封面、调用本组件、保存候选。人工只需核对候选并确认来源。
FPK 不含 Chromium，因此需要一次性运行此组件。无需搜索 API Key 或付费服务；搜索引擎仍可能限流或要求验证。

当前是测试版：本轮真实搜索曾找到 BOOTH 候选，但后续 Bing 对两张示例图返回“无法处理此搜索”，Google 无界面搜索遇到验证。自动流程已接通，搜索稳定性尚未验证通过；先测试少量素材，不应直接把 5000 项匹配视为已解决。

## 在同一台 NAS 上运行

需要 Docker Compose 和 Python 3（只用于生成随机组件密钥）。解压本目录后运行：

```sh
python3 setup.py
docker compose up -d --build
```

打开 `.env`，复制 `SOURCE_WORKER_TOKEN=` 后面的值。素材库 → 候选清单 → 自动搜图 → 连接浏览器组件：

- 地址：`http://127.0.0.1:18892`
- 密钥：刚才复制的值
- 点击「连接并保存」，选择引擎并勾选允许发送封面，再点「搜索当前素材」先验证一项。
- 成功后用「批量搜索此范围」。范围取当前分类和搜索文字；已有候选、已搜索项会跳过。单项搜索可重新搜索。

Compose 仅把服务端口绑定 NAS 本机回环地址，不需要将 18892 暴露到公网。应用和组件必须运行在能互通的网络中；若应用被单独容器隔离，127.0.0.1 指的是应用容器本身，需由管理员配置 HTTPS 内部服务地址。不得为此关闭鉴权。

容器使用独立非 root 用户，开启 Chromium 沙箱，按 Playwright 官方示例附带 seccomp 配置。`cap_drop: ALL` 后仅保留沙箱需要的 `SYS_CHROOT`；seccomp 允许现代 runc 初始化所需的 `openat2`，并让 `clone3` 返回 ENOSYS，以便 glibc 回退到已有规则允许的 `clone`。若宿主内核不支持沙箱，请修复运行环境，不要使用 privileged 或关闭沙箱。

若 NAS 无法直连搜索引擎，可在 `.env` 增加 `SOURCE_WORKER_PROXY=http://代理主机:端口` 或 `socks5://代理主机:端口`，再执行 `docker compose up -d --force-recreate`。代理必须是用户已有、NAS 可以访问的服务；容器里的 127.0.0.1 指容器自身。只给 Chromium 使用此代理，素材库与组件之间仍通过本机地址连接。不要把代理帐号密码写入此地址。未配置时保持直连，程序不会自动寻找或使用公共代理。

2026-10-19 NAS 实测：Bing HTTPS 首页可访问（HTTP 200），但被定向到 cn.bing.com 图片页，没有可用的图片上传入口。Google 直连报网络不可达。不能用延长超时解决这些访问条件；需要可用网络后再验证真实图搜，代理本身也不保证能取得候选。

离线部署包通过 Dockerfile.patch，以已经导入的基础镜像在 NAS 本地构建一个脚本补丁层（COPY --chown=pwuser:pwuser），不下载浏览器或依赖，也不需要将脚本挂载到容器或更改 NAS 文件 ACL。更新脚本后重新构建本项目即可；请保留项目目录内的 worker.py 和 Dockerfile.patch。

## 在 Windows 电脑运行

用于本地预览，或由管理员通过 HTTPS 反向代理提供给 NAS：

```powershell
py -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
py setup.py
$env:SOURCE_WORKER_TOKEN = (Get-Content .env -Raw).Trim().Substring('SOURCE_WORKER_TOKEN='.Length)
.\.venv\Scripts\python.exe worker.py --channel msedge
```

默认使用本机 Edge、绑定 127.0.0.1。素材库 0.64.0 的「打开验证窗口」会显示本组件保留的验证页，管理员可以亲自点击、滚动和输入，无需另开远程桌面端口。画面与输入都使用既有组件密钥，密钥不会发给网页；无界面模式也保留验证页。验证后回到素材库重试，任务不会自动恢复。需要本机直接显示浏览器时仍可加 `--headed`。组件不会自动处理验证码。NAS 不能直接访问电脑的 127.0.0.1；跨设备连接需要管理员配置的 HTTPS 地址和同一密钥。

## 行为与限制

- Google Lens 上传后会自动选中人物或物件的局部。组件会拖动选区左上、右下角到图片边缘，读取四边的 0%/100% 状态确认整图，并等待新的搜索结果后再收集候选。如果不能确认选区覆盖整图，则记录失败，不把局部搜索当整图结果。旧候选不自动重写；需要时对当前素材重搜。
- 人工验证完成后，对同一引擎、同一封面重试会继续使用保留页面，不关闭它重新上传；选区失败也保留现场供检查。Google 仍可能因自动化请求或共享 VPN 的其他流量反复要求验证，不能保证通过一次就能无人值守搜完整库。参见 [Google 异常流量说明](https://support.google.com/websearch/answer/86640?hl=zh-Hans)。
- 「素材标识不唯一」发生在多项素材具有相同的第一个压缩包文件名和大小时，是素材库避免候选串到其他项的保护，不代表已经核实文件内容重复。请按素材名搜索查看各目录中的同名项，核对后再整理；组件不会自动删除或合并文件。
- 仅发送重新编码的 JPEG 封面（宽度不超过 720、长图高度不超过 1440 像素），不发送压缩包、文件路径、NAS 账号或密码。Google Lens / Bing 接收图片，组件密钥只发给组件。
- Google Lens 返回的商品链接和搜索卡片缩略图会作为候选保存。支持 BOOTH、Gumroad、Jinxxy、itch.io、Payhip 商品页；不把店铺首页或 AI 概览文字当商品号。
- Bing 如只返回图内提取词，素材库会自动按该词检索 BOOTH，并注明证据类型。这条后备通道不代表视觉匹配，也不覆盖 Gumroad。
- 一次仅处理一项，每项后间隔 5 秒；重复图片在组件当前进程中缓存最多 128 项。重启后素材库根据任务记录跳过已完成项。
- 「暂停」取消素材库当前请求；组件已开始的浏览器请求可能仍需片刻结束。重启不会自行恢复上传，点击「继续」才续跑。
- 连续 3 次失败或出现验证码立即暂停。失败、无商店候选、无封面跳过分别记录。没有结果不等于商品不存在。任务进行中不要反复点重试。
- 候选和确认记录随素材库现有设置备份；任务进度 `source-search.json`、组件配置 `source-worker.json` 和缩略图缓存 `source-previews/` 仅保存在应用数据目录，普通备份不含它们。迁移时需单独保留；缺少缓存图时可打开商品页核对。
- 自动搜图由管理员启动；有商品来源权限的成员仍可查看和核对候选。
- 仅在诊断时设置 `SOURCE_WORKER_DEBUG=1`，它会在组件数据目录保存最近的页面截图和文字。默认关闭，诊断文件可能包含搜索信息，不要公开上传。

验证方式：`python -m unittest discover -s . -p test_worker.py`。真实搜索依赖服务当时状态，自动化测试不代表 5000 项的命中率或长期可用性。

浏览器基础镜像和沙箱配置参考 [Playwright 官方 Docker 文档](https://playwright.dev/python/docs/docker)。

`seccomp_profile.json` 基于 Microsoft Playwright v1.63.0（Apache-2.0），补充上述 runc / glibc 兼容规则；许可全文见 `LICENSE-Playwright`。
