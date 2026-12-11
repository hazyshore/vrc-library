# 本地 Avatar 构建入口与性能基线

## 插件接入

桌面版通过 [`desktop/plugin.go`](../desktop/plugin.go) 将 `com.hazyshore.vrclib` 安装为 Unity 嵌入式包。当前包的编辑器程序集可以在未安装 VRChat SDK 的项目里加载，`SdkPerf` 也沿用 SDK 可选的方式。接入 Avatar 构建时，可以让构建部分单独依赖 Avatars SDK，让现有工具继续用于普通 Unity 工程。

SDK 3.10.6 的面板 Build & Test 操作调用 `IVRCSdkAvatarBuilderApi.BuildAndTest(GameObject)`。Unity 菜单或选中 Avatar 后的快捷键可以直接调用此入口。通过 `VRCSdkControlPanel.TryGetBuilder` 获取 builder 仍需要已打开的 SDK 面板。初次使用可以打开面板，后续构建可以从层级视图触发。API 会运行构建请求回调、Avatar 预处理、对处理后 Avatar 的 SDK 验证、打包和本地测试文件复制。单独导出包可用 `Build`，上传与多平台发布各有独立入口。 [VRChat Public SDK API](https://creators.vrchat.com/sdk/public-sdk-api/) · [构建回调](https://creators.vrchat.com/sdk/build-pipeline-callbacks-and-interfaces/) · [本地测试 Avatar](https://creators.vrchat.com/avatars/#local-avatar-testing)

SDK 的公开事件可记录请求后的 SDK 开始、进度、成功、结束与失败。3.10.6 的实现会在开始事件之后运行对处理后 Avatar 的校验，所以开始事件不能用来标记校验结束。临时工程中的面板基线以测试控制件触发 SDK 原有的按钮处理函数，用于计量点击之后的路径。账号登录、切换标签、手工选择 Avatar 的耗时未计入。

## 耗时和优化范围

Unity 2022.3.22f1、Windows x64、SDK Base / Avatars 3.10.6，使用 SDK 自带 Robot Avatar PC 场景。在一个临时工程内交替调用 SDK 原面板处理函数和公开 API。用同一套事件标记打包区间，入口恢复时间分别取面板控件恢复可用和 API 任务返回。

| 最终复跑的热构建中位数，剔除首轮 | 面板（3 次） | API（4 次） |
| --- | ---: | ---: |
| AssetBundle 构建区间 | 1.08 秒 | 1.14 秒 |
| 触发到 SDK 报告成功 | 1.48 秒 | 1.53 秒 |
| 触发到面板可用 / API 返回 | 2.05 秒 | 1.64 秒 |

无第三方扩展的各个新建工程中，首个 AssetBundle 耗时 10.74–15.64 秒，最终复跑为 12.00 秒。最早的构建日志在这段区间记录了 Unity Player 脚本编译（8.51 秒）和实际 shader variant 编译。单看 Mobile Standard Lite 的 Forward 顶点阶段，首次构建编译了 47 个变体，热构建的 48 个变体全部命中本地缓存。实际加速应优先减少不必要的目标切换和缓存失效。大型工程可继续测量第三方构建处理、shader variant 编译和包序列化的占比。

SDK 的面板在成功后另外等待约 500 毫秒才恢复按钮。菜单入口可以减少手工操作并省掉这段面板等待。AssetBundle 仍由 Unity 构建。构建产物缓存需要能纳入 SDK、目标平台、资源依赖和第三方回调的全部输入，当前实验保留每次完整构建。SDK 的资源复制、预处理与校验继续由原路径执行。

## 校验与产物

八次成功构建的 `.vrca` 均能由 Unity 加载，探针检查了 Avatar 描述组件、渲染器数量与表达参数。拒绝构建的回调能在预处理前阻止 SDK 继续。缺少表达菜单时，SDK 会报告校验错误，任务以失败结束。本机的 SDK 3.10.6 仍在这个失败用例里写出了同名测试文件，因此入口必须用 SDK 事件和任务结果判定成功，仅检查文件存在会误报。此轮检验范围为 Windows 编辑器的本地构建，VRChat 客户端内试穿、移动端和发布需要各自的验证。

装入 NDMF 1.14.8、Modular Avatar 1.18.7、Avatar Optimizer 1.9.22 后，两条路径各通过四次构建。每个包都包含 Modular Avatar 注入的布尔参数，八份 Avatar Optimizer 日志均记录了 GameObject 从 146 个减到 128 个、PhysBone 组件从 5 个减到 4 个。热构建中，从预处理回调开始到 AssetBundle 开始的中位数约为 0.58 秒，包含第三方处理和 SDK 的打包准备。同一组内面板与 API 的 AssetBundle 中位数都约为 1.26 秒。

## 复现

在仓库根目录运行以下命令。脚本从本机 VPM 缓存解包 SDK，使用 Unity 随 SDK 提供的 Robot Avatar，并在 `build/` 下创建新工程及 `comparison.log`。加上 `--with-ndmf` 可运行 NDMF、Modular Avatar 与 Avatar Optimizer 的组合。探针会把 SDK 的本地测试目录定位到临时工程内，避免混入 VRChat 客户端的测试 Avatar 列表。

```powershell
python scripts/test_avatar_build.py --unity 'C:/Program Files/Unity/Hub/Editor/2022.3.22f1/Editor/Unity.exe'
python scripts/test_avatar_build.py --unity 'C:/Program Files/Unity/Hub/Editor/2022.3.22f1/Editor/Unity.exe' --with-ndmf
```
