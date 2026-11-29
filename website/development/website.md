# 文档网站

## 启动本地预览

在仓库根目录运行以下命令，然后打开终端显示的预览地址。

```sh
cd website
npm ci
npm run dev
```

文档在 `website/` 下以 Markdown 编写。新增导航入口时，在 `website/.vitepress/config.mts` 中链接对应的 Markdown 页面。

## 构建和发布

在 `website/` 目录运行 `npm run build`，再用 `npm run preview` 检查构建结果。将 `.vitepress/dist/` 交给静态站点托管。若网站挂在域名子路径下，构建前设置 `VRC_LIBRARY_SITE_BASE`，例如 `/vrc-library/`。
