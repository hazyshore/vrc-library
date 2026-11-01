# Live2D 固定看板娘

窗口内显示用户提供并确认获授权的 DeepSeek-chan（大肥鱼）。只加载随包附带的一个固定角色，没有任意模型导入、面捕或直播输出功能。

## 文件与构建

- `native/static/js/companion.js`：设置开关、加载取消、拖动、表情和动作控件、可见性与减少动态效果。
- `scripts/live2d/renderer.ts`：官方 Framework 上的模型加载、参数、动作、表情、物理及 WebGL 绘制。
- `native/static/live2d/renderer-v1.js`：已构建的离线运行库，正常 Go 构建不需要 Node。
- `native/static/live2d/deepseek-v1/`：模型运行文件，原始 PSD 不进入安装包。贴图保持比例、最大边长 2048；五张纹理解码约 37 MiB，不生成 mipmap。MOC3、物理、表情和动作数据保持原内容，运行清单重新连接所有引用。
- `third_party/live2d/`：官方 Cubism SDK for Web 5-r.4 的 Framework 源码与 Core。来源与校验见该目录的 `VENDORED.md`。

更新运行代码：

```powershell
npm ci --prefix scripts/live2d --ignore-scripts
npm run check --prefix scripts/live2d
npm run build --prefix scripts/live2d
```

更新固定模型（从已授权的原包读取，不改源包）：

```powershell
python scripts/prepare_live2d.py '模型压缩包的绝对路径'
```

脚本针对本固定模型，升级模型时需要人工检查文件引用、动作、表情、署名和授权。改变资产布局或内容时应更新目录版本及程序版本，防止长期缓存保留旧文件。入口从页面脚本读取统一内容指纹，将相同指纹附到动态导入及模型资源请求。

## 遮罩

这个模型有 49 组剪贴蒙版，官方默认的一张 256 像素遮罩纹理最多装 36 组，超出的图层不裁剪：腮红、鼻子高光、嘴内层全部露出来，看起来一直脸红、张嘴，表情的嘴型也被盖住。`createCompanion` 按实际组数创建遮罩纹理（每张 32 组），边长 1024。换模型时不用改，这段是按模型算的。

## 运行与资源释放

浏览器默认关闭；桌面标记窗口且宽度超过 700px 时首次默认开启。偏好用当前账号的本地存储，`store.set` 的 local 标志防止同步到服务器。未启用时只加载小体积控件脚本，不请求 SDK 和模型。

异步加载由一条 Promise 队列串行执行，避免重开时 Framework 全局状态冲突；关闭或重试会取消旧文件请求，旧结果不能覆盖新实例。每次加载创建新 canvas。释放模型、动作、表情、纹理、Shader、Framework 和 GL context。Core 的已加载模块／WASM 堆由浏览器保留以复用，关闭看板娘不会卸载 JavaScript 模块。

动画上限 30 FPS，DPR 上限 1.5。隐藏页面取消 RAF；恢复只推进小时间步，避免物理跳变。系统减少动态效果开启时停止连续动画、物理和跟随，仅绘制静态角色；表情控件仍可用。

## 反应系统

`companion.js` 顶部的 `COMPANION_REACTIONS` 是反应表：事件名 → 表情、程序动作、手部动作、气泡文字。`level` 高的打断低的，`gap` 是同一反应的最短间隔（秒）。页面脚本调全局的 `companionReact('事件名')`，看板娘没开时什么也不做；扫描期间 `companionBusy` 显示模型自带的加载图标。

已接的事件：打开页面问候、摸头、戳身体、连续戳生气、拖晕、上传成功 / 失败、下载、收藏、删除、搭配图导出、搜索无结果、新公告、扫描完成。闲置时偶尔自己动一下，5 分钟没操作会睡着，动一下鼠标醒来。控件面板「对操作做出反应」可以关闭，只存在这台设备。

`renderer.ts` 的三层互不打断：动作（idle、手部动作）→ 表情和 `FACES`（权重淡入淡出，在 `saveParameters` 之后叠加，不会累积）→ `GESTURES` 程序动作，再进物理。动作主要靠 `Position*` 和 `LeanInput` 带动全身，头发衣服跟着物理走。手部动作是姿势切换，要成对播放（举手 6→0、狗尾草 2→1、竖手指 3→4）。

画布平时不接鼠标。鼠标进入画布范围时读这一点的透明度，只有在角色身上才接点击，透明的地方照常点到页面。

## 聊天

底部这栏一直有输入框，还不能聊时输入框里写明原因。「聊天」按钮打开完整的对话框。

用谁的 Key：

| 位置 | 用的 Key | 代码 |
|---|---|---|
| 浏览器里的素材库 | 管理员在「设置 → AI 助手」填的 DeepSeek Key，存在 NAS | `native/assistant.go` |
| 桌面版窗口里的素材库 | 桌面版自己的 Key；没填时用 NAS 的 | `desktop/companion.go`，没 Key 时同上 |
| AI 改模 | 只用桌面版的 Key | `desktop/aifix_agent.go` |

页面 `talkStatus` 决定走哪边，`talkFetch` 发请求，两边接口一样（status、chat、job、stop、reset）。

NAS 的 Key 大家共用：单独存在 `assistant.json`（0600），不进 settings.json 和备份，接口不返回；每个账号每天有次数上限，管理员不限，计数在内存里，重启后重新开始；访客默认不能用。

AI 能用的工具只有两类：`react`（从固定的表情、动作、手势里选，页面按 `COMPANION_MOODS` 做出来，选项之外的值会被丢掉）和素材库的只读工具，范围按当前账号，成人内容不出现。搜到的素材列在聊天框里，点一下打开详情。碰不到 Unity 工具。一次回答最多 6 轮工具调用，最长 3 分钟，记住最近 8 轮对话，都在内存里。

AI 改模页（`desktop/ai.html`）也显示看板娘，在对话框左边，跟着 AI 的进度做表情；Alt+滚轮缩放，点击的反应和素材库相同。运行文件和模型由 `build-desktop.ps1` 放到程序旁边的 `live2d/`，桌面程序从 `/live2d/` 提供；没有这些文件时不显示。

「最近的操作」由页面记录（`companionNote`、`companionViewing`）：搜索词、进入的分类、打开的素材和看了多久、上传、下载、收藏、删除、导出搭配图。只存在页面内存里，最多 14 条，发消息时才带给 AI，加上现在打开的素材、分类和当前改模工程。成人素材的名字不发。聊天框里可以取消勾选「让她知道我最近的操作」，「新对话」会把对话和记录都清掉。

## 署名与许可

模型名称：DeepSeek-chan（大肥鱼）。原画及拆分：神宫凉子。Live2D 建模：霓虹猫_NeonNeko。来源：神宫凉子免费配布模型。用户在本次接入会话确认已获得授权；原配布包使用须知完整保留在 `MODEL-NOTICE.txt`，界面控件面板显示署名。不将此模型视为项目自创或项目代码许可下的素材。

Core 适用 Live2D Proprietary Software License；Framework 与 Shader 适用 Live2D Open Software License。SDK 的开发与公开发行规则独立于模型授权，详见随包许可文件和 [官方发行许可](https://www.live2d.com/en/sdk/license/)。如后续新增任意模型导入等扩展能力，应重新核对适用类别。

## 验证

`python tests/ui/companion.py --exe build/desktop-0.145.0/vrc-library-server.exe` 使用真实模型，自动创建临时素材库并直接管理临时服务进程，在无界面 Edge 中检查离线加载、表情及动作列表、反复重开、取消加载、错误恢复、偏好、减少动态效果、无 WebGL 和窄屏边界，并输出截图。不要指向真实素材库或 NAS。
