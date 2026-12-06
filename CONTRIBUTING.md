# 参与 VRC 素材库

欢迎报告问题、改进翻译和文档，或提交代码。参与讨论前，请阅读[社区行为准则](CODE_OF_CONDUCT.md)。

## 报告问题或提出建议

先在 [GitHub Issues](https://github.com/hazyshore/vrc-library/issues) 搜索相同现象。已有相关 Issue 时，可以在原帖补充版本、复现条件或截图。

- **报告故障**：写明应用版本、运行方式（Windows 本地库、桌面版连接服务器、飞牛或 Docker）、操作步骤、预期结果和实际结果。如果桌面端连着 NAS，请分别注明两端版本。可在「设置 → 关于 → 诊断与支持」填写问题描述并导出日志，发布前检查其中的私人信息。
- **反馈素材识别错误**：提供最小示例。例如精简标题有误时，贴出原始商品名、当前显示名和期望显示名；适配识别有误时，附上 BOOTH 官方商品页和误报的模型名。通常无需上传素材原包。
- **建议新功能**：说说你在什么设备上、准备完成什么操作，以及现在卡在哪一步。安装和日常使用问题也可以先查阅[使用指南](GUIDE.md)。

涉及账号凭据、他人隐私或未经授权的素材时，请勿把原始文件发到公开 Issue。社区事件可使用[行为准则里的私下反馈渠道](CODE_OF_CONDUCT.md#遇到问题时)。

## 修改与验证

推送到 `main` 或向 `main` 提交 PR 会触发 [Tests 工作流](.github/workflows/tests.yml)。它在 Windows 上运行服务端、桌面端和浏览器回归。反馈 BOOTH 批量匹配问题时，可以用相同的输入在本机复现，再把失败用例附在 Issue 里。[BOOTH 匹配样本与复测命令](docs/booth-match-samples.md)

从自己的 fork 创建分支，在仓库根目录工作。服务端和网页界面在 `native/`，Windows 客户端和 Unity 插件在 `desktop/`，飞牛打包配置在 `fnos/`，文档站在 `website/`。

| 改动范围 | 建议运行的检查 |
| --- | --- |
| Go 服务端 | 使用 Go 1.24.6，运行 `go -C native test ./...` 和 `go -C native vet ./...`。 |
| 网页界面 | Windows 下运行 `.\build.ps1`，它会构建预览服务并用 Edge 或 Chrome 跑 `tests/ui/` 回归。已有对应改动的预览程序时，可单独运行 `node tests/ui/run.mjs build/vrc-library-preview.exe`。 |
| 桌面端或 Unity 插件 | Windows 下运行 `go -C desktop test -tags production .`。用 `.\build-desktop.ps1 -OutputDir build/my-preview` 构建试用包。改动 Unity 编辑器功能时，在测试工程安装更新后的插件，验证相关菜单或操作。 |
| 网站或说明文档 | 网站改动运行 `npm ci --prefix website` 和 `npm run build --prefix website`。Markdown 改动请预览排版，检查图片、相对链接及相关语言版本。 |

使用临时素材目录和测试工程验证会写入文件的功能。Go 代码使用 `gofmt`，网页 JavaScript 沿用两空格缩进，飞牛 shell 脚本保留 LF 换行。构建依赖和飞牛测试包的独立版本约定见[仓库开发说明](AGENTS.md)和[飞牛测试包指南](GUIDE.md#飞牛日常测试包)。

## 提交 Pull Request

一次 PR 聚焦一个问题，提交标题用简短的中文动词短语，例如「修复精简素材名时残留的促销词」。在 PR 中说明用户能看到什么变化、怎样复现或验证，并列出实际运行的检查。有相关 Issue 时请关联；改动界面时附上截图。

提交前用 `git diff --staged` 核对范围，排除构建产物、个人配置、密钥和私人素材。自有代码采用 [MIT 许可](LICENSE)，引入第三方组件时请核对其许可并保留必要署名。[第三方许可说明](THIRD-PARTY-NOTICES.md)
