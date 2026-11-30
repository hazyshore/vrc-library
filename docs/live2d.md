# Live2D 本机模型

在「设置 → 常规 → Live2D 看板娘」选择 VTube Studio 模型 ZIP，或选择包含 `.model3.json` 的解压目录。如果有多个模型，先选要显示的模型。导入后可直接预览，在同一处更换或移除。模型和显示偏好按站点和素材库账号保存在当前浏览器。

## 格式与运行

导入读取 `.model3.json`、MOC3、PNG 贴图及模型使用的物理、姿势、表情和动作文件。VTS 包里放在同一模型目录下的独立表情和动作也可以出现在控件里。

同名的 `.vtube.json` 提供模型作者设置的表情开关、播放动作、切换待机和清除表情热键。在素材库窗口内使用原组合键，或从看板娘的「表情 / 动作 → 模型热键」点按对应按钮。输入文字时暂停键盘热键。旧版已经导入的模型需要重新选择原始 ZIP 或文件夹以读取热键。

ZIP 用 zip.js 按文件读取，只保存选中模型使用的资源到 IndexedDB。模型保留原始文件，渲染器根据设备和纹理数量缩小大型贴图，并按模型实际剪贴组数创建遮罩纹理。模型引用解析为用户选中文件中的本地相对路径。

首次打开时看板娘关闭，选好模型后可预览。重新打开素材库会恢复本机模型和开关。关闭看板娘会释放模型和图形资源，窗口隐藏时暂停。系统开启「减少动态效果」时可显示静态角色并切换表情。

`renderer.ts` 先应用模型动作，再叠加表情和程序手势，最后更新物理和姿势。表情、动作及手势的效果取决于所选模型的参数。

## 文件与构建

- `native/static/js/companion-model.js` 负责选择模型、匹配文件和本地存储。
- `native/static/js/companion.js` 负责显示、动画生命周期、操作反应及聊天。
- `scripts/live2d/model-zip.ts` 和 `renderer.ts` 构建为 `native/static/live2d/` 下的浏览器模块。Go 构建直接使用已生成的模块。
- `third_party/live2d/` 保存 Cubism Framework 源码及许可。公开版本包含 Framework，模型和 Cubism Core 由部署者或用户按各自许可提供。

管理员在「设置 → 常规 → Live2D Core 下载与安装」点击「前往 Live2D 官网下载」。在官网阅读并同意许可协议后，从「下载以前的版本」选择 Cubism 5 SDK for Web R4（5-r.4）。回到素材库点击「选择已下载的 Core」，直接选择 SDK ZIP 或原始的 `Core/live2dcubismcore.min.js`。选择 ZIP 时，浏览器只提取并传送 Core 文件。素材库校验后会保存到当前服务器的应用数据目录，并启用模型导入。连接 NAS 或 Docker 时步骤相同。

已手动放到应用数据目录 `live2d/live2dcubismcore.min.js` 的 Core 也可以继续使用。其他账号在管理员安装后可以点击「重新检测 Core」。

重建渲染和 ZIP 模块时，将同版 SDK 的 `Core/live2dcubismcore.d.ts` 放在 `scripts/live2d/`，供 TypeScript 本地检查使用。

```powershell
npm ci --prefix scripts/live2d --ignore-scripts
npm run check --prefix scripts/live2d
npm run build --prefix scripts/live2d
```

## 聊天

浏览器使用管理员在「设置 → AI 助手」配置的 Key。桌面版窗口里的素材库优先使用桌面版的 Key。可以从聊天面板控制是否发送最近的搜索、浏览等页面操作。导入模型所用的本地文件独立于聊天接口。

## 许可

导入模型的使用和署名按模型作者的条款执行。Core 适用 Live2D Proprietary Software License，Framework 和 Shader 适用 Live2D Open Software License。zip.js 适用 BSD 3-Clause License。公开发布支持导入模型的版本前，应向 Live2D 确认适用的[可扩展应用发行条款](https://www.live2d.com/en/sdk/license/expandable/)。

第三方组件的许可见[第三方许可说明](../THIRD-PARTY-NOTICES.md)。

## 验证

```powershell
python tests/ui/companion.py --exe build/vrc-library-preview.exe --core <本地官方 SDK ZIP 或 Core 文件> --model <DeepSeek 模型 ZIP> --second <雪女模型 ZIP>
```

用真实 VTS ZIP 在隔离素材库里检查导入、表情和动作、切换、刷新恢复、取消本地读取、重试和窄屏布局。
