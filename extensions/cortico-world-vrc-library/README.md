# VRC 素材库 · Coopanion World

这个插件把素材库查询、BOOTH 核对和受控素材分享接到 Coopanion。包名为 `cortico-world-vrc-library`，使用 Cortico World API 6。

[安装与连接](../../native/static/docs/qq-robot.md) · [素材库 HTTP API](../../native/static/docs/bot-api.md) · [使用边界与免责声明](../../native/static/docs/usage-notice.md)

## 构建和安装

需要 Node.js 22+，以及已初始化 Cortico 子模块并安装依赖的 [Coopanion 源码](https://github.com/Pal-AI-Lab/Coopanion/blob/main/docs/DEVELOPMENT.md)。构建工具与 SDK 来自指定的 Coopanion 源码目录。可以将这两个项目放在不同的磁盘或目录。

```powershell
# 从本插件目录运行，按实际路径设置。
$env:COOPANION_ROOT = 'C:\Projects\Coopanion'
npm run typecheck
npm test
npm run build
```

产物是 `dist/index.js` 和 `dist/webui.js`。在 Coopanion 的「World 扩展 → 从本机目录安装」选择这个插件目录。重启后，到「VRC 素材库 → 连接设置」填写服务地址和专用 Token。

网页查询可以直接验证连接。QQ 使用前要在宿主配置 QQ / NapCat 通道，再在插件中选择允许查询和接收素材的群或私聊。自然素材请求、QQ 发文件和群收件等功能依赖与本插件桥接兼容的 QQ World，具体可用能力会显示在「连接设置」里。

## 修改和测试

- `src/index.ts` 和 `src/world.ts` 定义 World 入口、面板和工具。
- `src/client.ts` 和 `src/protocol.ts` 处理 HTTP 请求与响应。
- `src/permissions.ts`、`src/sharing.ts` 和 `src/material-inbox.ts` 处理会话权限、文件和咒语分享、QQ群收件。

`npm test` 运行 API、权限、返回值及网页面板的本地测试。已有配套 QQ 适配器的开发者可以额外运行：

```powershell
$env:VRC_QQ_ECONOMY_ROOT = 'C:\Projects\cortico-world-qq-economy'
$env:VRC_QQ_PACED_ROOT = 'C:\Projects\cortico-world-qq-paced'
npm run test:qq
```

两个适配器都需要先在各自的项目里生成 `dist/index.js`。测试使用模拟素材库和 OneBot 服务。

插件源码沿用 [MIT 许可](LICENSE)。构建会引用选定的宿主源码，分发构建包时也要遵守相应上游组件的许可。
