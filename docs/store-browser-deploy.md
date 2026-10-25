# 飞牛 Chrome 接入实机记录 · 2026-10-25

## 已完成

- 用户亲自登录 NAS 终端并完成 sudo 提权；安装包上传后，用户确认飞牛「未经验证应用」责任声明，素材库已覆盖升级至 **0.90.0**。保留原管理员设置，未重置密码。NAS 安装后的程序 SHA256 与本地 Linux 构建相同。
- 飞牛 Chrome **1.0.4 / Chromium 152.0.7977.82** 已启动。素材库连接设置选择 `fnos`，CDP 为 `http://127.0.0.1:16002`，完整界面为 `https://hazyshore.5ddd.com/app/fygo-browser/browser.html`。已在素材库内看到原生 Chrome 标签、地址栏和网页，未新增独立浏览器 Docker。
- 共享 Chrome 入口仅对素材库管理员开放。后端不向浏览器网页发送 CDP 地址或素材库凭据，不读取 Cookie，不接管 Chrome 原有私人标签。

## 代理处理

运行容器和完整 Compose 文件均已存在 `127.0.0.1:7890:7890`，无需增加映射。最初只看到了界面编辑器的一部分 YAML，因此不能据此判断没有映射；以容器实际绑定和完整文件为准。

最初强制代理 curl 能建立 CONNECT，但 TLS 报 EOF。备份原 Mihomo 配置后，仅重启 Mihomo、刷新原订阅节点健康：缓存 52 项、健康检测 45 项可用。最后恢复了配置文件的**原始字节**，代理复测 Google `generate_204` 返回 204。未更换订阅、未修改策略组或节点，未新增公开管理端口。

诊断期间临时使用 root 私有目录中的 Unix 控制套接字（目录 0700、套接字 0600），随后已撤销配置并重启 Mihomo；最终确认该诊断接口不再监听。配置复原时先比较 YAML 语义，避免将 Windows 换行归一化误判为用户改动。

给 Chrome 应用的 `app/scripts/env.sh` 增加带去重保护的 `CHROMIUM_EXTRA_ARGS`：

```sh
--proxy-server=http://127.0.0.1:7890
```

只重启飞牛 Chrome 加载参数，未设置 NAS 全局代理。已在 Chrome 自己的 `chrome://version` 页面核验参数。该应用的 `/proc` 命令行会被裁剪，不应仅凭 `/proc` 中缺少参数判定代理没有生效。

**Chrome 应用升级可能覆盖 env.sh，升级后需复核并重新应用代理参数。** 原文件备份和变更位置记录在 NAS 的 `/root/vrc-chrome-proxy-change.json`；原 Mihomo 备份位置记录在 `/root/vrc-chrome-diag.json`。这两份记录及备份仅留在 NAS root 私有位置，未拷贝订阅、节点密码或 Cookie 到仓库。恢复 Chrome 环境时按记录将备份复制回原文件，再通过应用中心重启 Chrome；不要改浏览器的 profile 目录。

## 实测范围

- BOOTH：实际打开 Kikyo 搜索结果页。
- RipperStore：从素材库输入名称进入站点，显示登录页；Cloudflare 页面自行显示 Success，未人工代解验证，未登录账号。
- 闲鱼：实际打开带素材名的搜索地址并显示登录弹窗；未扫码、未输入手机号或登录信息。
- 素材详情：真实素材 `anaka_fairy`（Kikyo）出现三个商店入口，RipperStore 和闲鱼按钮均自动带入该名称；没有商品号时仍可粗查并编辑关键词。
- 未下载素材，未确认来源，未重命名或移动资源；没有验证 RipperStore / 闲鱼登录后的搜索结果和站内下载。

本地 Go 全量测试、go vet、56 项界面回归、Windows / Linux 编译、FPK 校验通过。另有真实本地 Chromium CDP 测试验证创建、复用、激活工作标签；普通构建不访问用户 NAS。

FPK 为 `dist/vrc-library_0.90.0_x86.fpk`（5,318,299 字节），SHA256：

```text
2516277161af630478f398d0891095ae3bca21c4480656f4b2ca5fd1bbe15831
```

实机截图位于忽略目录 `build/nas-chrome-20261025/`，包括素材详情入口、BOOTH 内嵌窗口、Chrome 参数核验和 RipperStore 登录页。站点登录仍需用户在这个 Chrome 中亲自完成。


## 0.91.0 原生 WebUI 升级（2026-10-25）

用户重新确认本版飞牛“未经验证应用”责任声明后，已从电脑上传并覆盖升级 0.91.0，管理员账号字段沿用，没有修改密码。FPK 5,337,887 字节，SHA256 `7a9d1aac5b825fc5ef1dc46d3d6c21211e128e7a43cc800471a6722077ee235e`。保留现有 Chrome / CDP 配置和 Mihomo，本次不调整代理、订阅或端口。

- 刷新素材库后侧栏显示「商店搜索」，默认进入原生卡片/详情，没有自动嵌入 Chrome、截图或视频连接。
- NAS 实测 BOOTH 搜索 Kikyo 返回 60 项；商品 3681787 的图片、名称、店铺、价格、版本和库内对应显示于原生详情。没有绑定、下载、购买或移动素材。
- RipperStore 实测准确返回“请先在 NAS Chrome 登录此网站，再返回重试”，显示「打开登录 / 验证」；未把登录页当成零结果，未输入账号或代过验证。
- 本地 Go 全量、go vet 和 59 项界面测试通过；模拟覆盖两站的结果与详情、登录弹窗、未知 DOM，不代表真实登录后站点结构已完全验证。

实机原生 BOOTH 截图：`build/nas-catalog-20261025/booth-native.png`；RipperStore 登录状态截图同目录。旧 0.90.0 嵌入 Chrome 的验证记录为历史，当前主入口已替换。


## 0.91.1 闲鱼登录识别修复（2026-10-25）

0.91.0 的 NAS 闲鱼首次英文关键词返回空列表、通用 VRChat 关键词超时。随后在原站只读查看可见 DOM，确认登录框是跨域 `passport.goofish.com/mini_login.htm` iframe，外层登录弹窗没有文字；旧的文字识别无法判断该登录状态。0.91.1 固定 DOM 读取器补充可见登录 iframe 的主机与路径判断（不读取框架内文档、输入值或 URL 查询），同时读取失败时保留登录入口。

完整 Go / vet / 59 项界面测试通过，包含真实 Chromium 中的该登录 iframe 合成回归。修复包 5,337,592 字节，SHA256 `12383b486146828da0ed5168a8d4af75e11b81a411c01b9348c076231e4a51d4`；用户已单独确认这次飞牛责任声明，NAS 已覆盖到 0.91.1。实测 VRChat 关键词返回“请先在 NAS Chrome 登录此网站，再返回重试”，登录入口可见，不再误报空结果；截图 build/nas-catalog-20261025/xianyu-login-fixed.png。未输入登录信息、未代过验证，真实登录后结果仍需账号实测。
