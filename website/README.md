# VRC 素材库网站

在此目录使用 Node.js 22.12+ 或 24+ 安装依赖并启动 VitePress。

```sh
npm ci
npm run dev
```

运行 `npm run build` 生成 `.vitepress/dist/`，用 `npm run preview` 预览构建结果。将输出目录作为静态站点托管。部署到子路径时，构建前把 `VRC_LIBRARY_SITE_BASE` 设为相应路径，例如 `/vrc-library/`。

首页使用 `.vitepress/theme/HomePage.vue`。教程和更新日志通过 Markdown include 引用仓库内的使用指南、专题文档和更新记录，构建须保留原有仓库目录结构。

## 发布到 vrclib.hazyshore.com

[Deploy Website](../.github/workflows/deploy-website.yml) 使用 GitHub Actions 构建网站，将静态文件上传到官网专用的腾讯云 COS 桶，再通过 EdgeOne 提供 HTTPS 访问。工作流将 VitePress 的站点根路径设为 `/`。

### 首次配置

1. 在腾讯云创建官网专用的私有 COS 桶。在 EdgeOne 中新增 `vrclib.hazyshore.com`，将源站设为该 COS 桶并开启私有访问授权。
2. 在 EdgeOne 规则引擎中添加两条回源 URL 重写，仅匹配 `vrclib.hazyshore.com`。这样目录页保留对外网址，回源时读取相应的 `index.html`。

   | URL Path 条件 | 回源路径 |
   | --- | --- |
   | 等于 `/` | 替换完整路径为 `/index.html` |
   | 正则匹配 `^/(.+)/$` | 正则替换 `^/(.+)/$` 为 `/$1/index.html` |

   上传脚本会为每个目录页创建不带末尾斜杠的同内容对象。例如 `/guide` 直接读取 `guide`，而 `/guide/` 由 EdgeOne 回源到 `guide/index.html`。EdgeOne 的缓存规则应遵循源站的 `Cache-Control`，保留未经改写的静态文件内容。

3. 在 Cloudflare 为 `vrclib` 添加 EdgeOne 分配的 CNAME，代理状态选「仅 DNS」，并在 EdgeOne 为该域名配置 HTTPS。使用腾讯云控制台给出的实际 CNAME 地址。
4. 在 `hazyshore/vrc-library` 的 GitHub Actions 设置里填入下面两项变量和两项密钥。上传身份只需要对官网专用桶有 `cos:PutObject` 权限。

   | GitHub Actions 配置 | 用途 |
   | --- | --- |
   | Variable `VRCLIB_COS_BUCKET` | 官网桶完整名称，包含末尾的 APPID。 |
   | Variable `VRCLIB_COS_REGION` | 官网桶所在地域。 |
   | Secret `VRCLIB_TENCENT_SECRET_ID` | 腾讯云上传身份的 SecretId。 |
   | Secret `VRCLIB_TENCENT_SECRET_KEY` | 同一上传身份的 SecretKey。 |

### 发布与验收

配置 COS 桶变量后，推送到 `main` 的网站相关变更会自动发布。也可以在 Actions 手动运行，勾选 `Publish to the production COS bucket`。默认的手动运行仅检查构建。

工作流先上传资源文件，再上传页面。随后通过自定义域名逐一请求首页、两种形式的目录网址、独立文档页和关键静态文件，比对返回内容与当前构建。上线后可在浏览器直接打开并刷新 `/guide/`、`/install/` 和 `/development/`。
