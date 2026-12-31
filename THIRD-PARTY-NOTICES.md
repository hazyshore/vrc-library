# Third-party notices / 第三方许可说明

VRC 素材库的自有代码和文档采用 [MIT 许可](LICENSE)。下列第三方组件沿用各自的许可和署名。商标、文档截图里的第三方商品图，以及用户导入的 VRChat、BOOTH 和 Live2D 素材，授权以各自权利人发布的条款为准。

Third-party components retain their original licenses and copyright notices. Trademarks, third-party artwork in screenshots, and user-imported assets are subject to their respective rights holders' terms.

| 组件 / Component | 许可与出处 / License and source |
| --- | --- |
| @trimjs/web-app 0.7.0 | 飞牛内嵌窗口读取界面语言并接收切换通知。[官方 SDK](https://www.npmjs.com/package/@trimjs/web-app/v/0.7.0) · [随包模块](native/static/js/vendor/trim-web-app.js) |
| js-sha256 0.11.1 | 迁入时在本机分块校验原件。 [MIT 许可](native/static/js/vendor/js-sha256/LICENSE.txt) · [上游源码](https://github.com/emn178/js-sha256/tree/v0.11.1) |
| Live2D Cubism SDK for Web 5-r.4 | 随包提供的 Framework 和着色器适用 Live2D Open Software License。部署者自行配置的 Core 适用 Live2D Proprietary Software License。[许可与来源](native/static/live2d/THIRD-PARTY-NOTICES.txt) · [发行条款](https://www.live2d.com/en/sdk/license/expandable/) |
| zip.js 2.25.0 | BSD-3-Clause。[上游](https://github.com/gildas-lormeau/zip.js) · [随包 JavaScript 开头的版权和许可](native/static/live2d/model-zip-v1.js) |
| Mozilla PDF.js 6.5.438 | Apache-2.0。CMap、ICC 色彩配置、字体和图像解码器的许可随资源提供。[上游](https://github.com/mozilla/pdf.js/releases/tag/v6.5.438) · [许可与资源目录](native/static/pdfjs/6.5.438/) |
| vrc-get 1.9.2、ALCOM 工程模板 | MIT。桌面包内含 vrc-get 官方二进制和改编的 ALCOM 工程模板。[上游](https://github.com/vrc-get/vrc-get) · [vrc-get 许可](desktop/third_party/vrc-get-LICENSE.txt) · [工程模板](desktop/third_party/alcom-templates/) |
| MCP for Unity 10.3.1-beta.7 | MIT。Unity 端代码已改编，内含 Tommy（MIT），Tommy 源文件保留原署名和许可。[MCP 许可](desktop/third_party/unity-mcp/LICENSE) · [改动说明](desktop/third_party/unity-mcp/VENDORED.md) · [Tommy 许可](desktop/third_party/unity-mcp/Editor/External/Tommy.cs) |
| RATS 1.3.2 | MIT。Animator 信息显示代码已改编，改动和原署名见插件文档。[许可](desktop/unity-plugin/com.hazyshore.vrclib/ThirdParty-RATS-LICENSE.txt) · [改动说明](docs/animator-info.md) |
| Microsoft Playwright 1.63.0 | Apache-2.0。独立的源站助手通过依赖安装 Playwright，所附 seccomp 配置基于 Playwright 的版本并增加了兼容规则。[上游](https://github.com/microsoft/playwright) · [许可](source-worker/LICENSE-Playwright) |
| Mihomo 1.19.35 | GPL-3.0。飞牛包和 Docker 镜像包含未修改的上游程序、对应源码归档和许可文件。[发行版](https://github.com/MetaCubeX/mihomo/releases/tag/v1.19.35) · [对应源码](https://github.com/MetaCubeX/mihomo/tree/v1.19.35) |
| Go 标准库及 Go 模块（含 Wails） | 使用各自的上游条款。[版权与许可全文](third_party/go/NOTICES.txt) · [服务端版本](native/go.mod) · [桌面端版本](desktop/go.mod) |
| 爱发电 / Afdian | README 和关于页的赞助按钮来自[爱发电品牌素材](https://ifdian.net/p/010ff078177211eca44f52540025c377)。 |

服务端二进制含以下未修改的 MPL-2.0 组件。对应源码可从上游获取。

- [HashiCorp errwrap v1.0.0](https://github.com/hashicorp/errwrap/tree/v1.0.0)
- [HashiCorp go-multierror v1.1.1](https://github.com/hashicorp/go-multierror/tree/v1.1.1)
- [HashiCorp golang-lru v2.0.7](https://github.com/hashicorp/golang-lru/tree/v2.0.7)

随 Windows、飞牛和 Docker 分发的本文件使用仓库相对路径指向源码。Windows 包另附 `THIRD-PARTY-NOTICES.txt`，其中列出捆绑的 Unity 工具和许可。应用内嵌的 Live2D 和 PDF.js 许可资源保存在 `/live2d/` 和 `/pdfjs/`。更新依赖时请同步核对这里的版本及所附许可。
