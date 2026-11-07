# Animator 节点内信息

桌面端 **0.148.23**，Unity 插件 **0.23.0**。直接显示在原生 Animator 中。

## 显示位置

| 位置 | 内容 |
|---|---|
| 节点底部 | 动画片段 / Blend Tree 的图标与名称；长名称省略，悬停可读全名 |
| 节点右侧 | **WD**：Write Defaults；**B**：状态行为；**S**：速度参数；**M**：动画时间参数。亮色表示启用，淡色表示未启用 |
| 节点左上 | 动画循环图标、空动画 / 未指定 Motion 提示 |
| 图层列表 | WD On、WD 混用警告、空图层 E；包含子状态机，支持同步层 |
| 参数列表 | Bool / Int / Float / Trigger 类型 |
| 悬停提示 | 动画路径、时长、FPS、行为名称及启用的速度 / 时间参数；Blend Tree 类型、子项数和参数 |

按住 **Alt** 可查看全部标记。图上不显示连线间条件长文、节点外长串参数或时长数字。

更新插件后自动生效。总开关在 **VRC 素材库 → Animator 信息 → 原生图显示信息**；细项在 **显示设置**，打开 Unity 原生偏好设置页。

独立报表窗口、画布「信息」按钮及资源右键报表入口已移除。旧布局中的 0.19.0 报表窗口会在更新后自动关闭，避免留下缺失窗口。

## RATS 复用

本版直接改编 [RATS 1.3.2](https://github.com/rrazgriz/RATS/tree/384b3f3bc1d5b8389ed8c27fb3268b19593a5c9d) 的显示代码：

- `PatchAnimatorLabels`：角标、启用 / 淡化状态、循环 / 空动画提示、居中的动画图标与名称。
- `PatchLayerWriteDefaultsIndicator`：图层 WD、混用与空层。
- `PatchAnimatorParameterVisuals`：参数类型。

保留 Razgriz 的 MIT 署名与完整许可，位于插件根 `ThirdParty-RATS-LICENSE.txt`，桌面包 `THIRD-PARTY-NOTICES.txt` 中也有同份许可和来源。上游还注明其 AnimatorExtensions 来源为 Dj Lukis.LT（MIT）。

接入改为原生画布和列表回调，本模块不需要新增 Harmony 包；位置跟随原生节点变换，并在每个节点内裁剪。同步 / Override 动画使用当前层实际的 Motion，不修改控制器或新建状态的默认值。

如果已安装并启用原版 RATS 的显示补丁，检测其实际 Harmony 拥有者后分别让出节点、图层和参数绘制。原版 RATS 的设置仍在它自己的菜单管理，素材库不改写原版偏好设置。

## 验证

测试只在带专用标记的可丢弃工程运行，包括节点标记、图层递归、同步 / Override、原生回调恢复、旧报表自动关闭和 Play 显示。兼容测试使用真实上游的三个显示补丁及独立偏好键，确认素材库会让位。正式源码包另验证脚本重载和 Play 进出后的恢复。

临时工程还建立了两侧多状态、Any State 多连线的密集手势图，实际检查节点内排版与缩放。验证环境为 Windows / Unity 2022.3.22f1。

本版验证：26 项独立显示、28 项真实 RATS 显示补丁共存、29 项正式包生命周期检查通过；正式 C# 编译、Go 测试 / vet 及构建通过。
