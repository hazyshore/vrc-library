# 让素材库经 Mihomo 访问商店

「设置 → 识别与分类 → BOOTH → 商店访问代理」适用于 BOOTH、Gumroad、Payhip、itch.io 和 Jinxxy。已启用内置 Clash 时优先走所选节点，无需重复填写外部代理。以下介绍使用独立 Mihomo 作为外部代理的方式。
NAS 上现成的 Mihomo 在搜图组件的 Compose 项目里，但它只在 Docker 内部网络里，素材库（直接跑在 NAS 上，不在 Docker 里）连不到。
要给它加一个**只绑在 NAS 本机回环地址**的端口：外网、局域网都访问不到，只有 NAS 自己的程序能用。

## 1. 改 Compose

飞牛 → Docker → Compose → `vrc-source-worker` 项目 → 编辑 `compose.yaml`，在 `mihomo:` 服务里加一段 `ports`（其他不动）：

```yaml
  mihomo:
    image: vrc-source-proxy:mihomo-v1.19.30
    pull_policy: never
    restart: unless-stopped
    ports:
    - 127.0.0.1:7890:7890
    volumes:
    - mihomo-data:/root/.config/mihomo
    - ./mihomo-config.yaml:/run/mihomo-config.yaml:ro
    # ……下面保持原样
```

- 一定要写成 `127.0.0.1:7890:7890`，**不要**写成 `7890:7890`（那样整个局域网都能用这个代理）。
- 如果 NAS 上 7890 已经被别的程序占用，左边换一个，比如 `127.0.0.1:17890:7890`，下面第 3 步就填 `http://127.0.0.1:17890`。
- 订阅、`mihomo-config.yaml`、`.env` 都不用改。

## 2. 重建

保存后「停止」项目，再点「构建」（只「启动」不会加上新端口）。不需要重新下载镜像。

### 停用旧的搜图容器

如果原项目仍有 `source-worker` 服务，可以移除这个服务及相关 `depends_on`。可沿用现有 Mihomo 配置、网络和数据卷。

## 3. 在素材库里填代理

设置 → 识别与分类 → BOOTH →「商店访问代理」填 `http://127.0.0.1:7890`，点「保存」，再点「对比直连和代理」：

- 会分别经代理和直连读取 BOOTH 商品资料和商品图，并请求 Gumroad、Payhip、itch.io、Jinxxy 首页。页面列出每个样本的耗时、跳转或失败状态。
- 经代理失败时检查第 1、2 步；直连失败而代理成功，说明代理确实有用。

之后从 BOOTH 补资料、「在 BOOTH 上找」、批量找 Booth 号、下载商品图都先走代理。代理连不上、超时或返回 502/503/504 时自动改为直连，5 分钟后再试代理；设置页会显示正在走哪条路和原因。

Gumroad、Payhip、Jinxxy 和 itch.io 的公开商店页也使用该代理，重定向仅限同一平台。自定义来源仍然直连，由素材库解析域名并拦截非公网地址。
