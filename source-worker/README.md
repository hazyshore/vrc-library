# 自动搜图浏览器组件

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

容器使用独立非 root 用户，开启 Chromium 沙箱，按 Playwright 官方示例附带 seccomp 配置。若宿主内核不支持沙箱，请修复运行环境，不要使用 privileged 或关闭沙箱。此 Compose 在本轮没有连接 NAS 部署验证。

## 在 Windows 电脑运行

用于本地预览，或由管理员通过 HTTPS 反向代理提供给 NAS：

```powershell
py -m venv .venv
.\.venv\Scripts\python.exe -m pip install -r requirements.txt
py setup.py
$env:SOURCE_WORKER_TOKEN = (Get-Content .env -Raw).Trim().Substring('SOURCE_WORKER_TOKEN='.Length)
.\.venv\Scripts\python.exe worker.py --channel msedge
```

默认使用本机 Edge、绑定 127.0.0.1。若需要手工处理搜索引擎验证，可停止组件后用同一 `--data` 目录加 `--headed` 启动，打开组件自己的浏览器完成验证后在素材库重试。组件不会自动处理验证码。NAS 不能直接访问电脑的 127.0.0.1；跨设备连接需要管理员配置的 HTTPS 地址和同一密钥。

## 行为与限制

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

`seccomp_profile.json` 来自 Microsoft Playwright v1.63.0（Apache-2.0），许可全文见 `LICENSE-Playwright`。
