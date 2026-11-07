# MCP for Unity（改过的副本）

来源：https://github.com/CoplayDev/unity-mcp ，版本 10.3.1-beta.7，MIT 许可（见 LICENSE）。
只用它的 Unity 端（C#），不用 Python 服务；桌面版直接连它的本机 TCP 桥。

改动：

1. `EditorConfigurationCache`：固定走 TCP 桥，不走 HTTP。
2. `TelemetryHelper.IsEnabled`：恒为 false，不上报遥测。
3. 去掉 `SetupWindowService`、`StartupConfigRewrite`、`StdIoVersionMigration`、`LegacyServerSrcMigration` 的 `[InitializeOnLoad]`：不弹向导、不改其它 AI 客户端的配置。
4. 新增 `VrcLibraryToolAllowlist`，`TransportCommandDispatcher` 只执行名单里的工具。名单要和 `desktop/aifix_tools.go` 一致。
5. 新增 `Editor/Tools/VrcFace.cs`（工具名 `vrc_face`，0.148.6）：AI 捏脸用，读写模型脸部的形态键、从正面拍一张脸。白名单里改了，桌面版按白名单文件是否一致判断工程里装的是不是旧版（`mcpOutdated`）。
6. 新增 `Editor/Tools/VrcAvatar.cs`（工具名 `vrc_avatar`，0.148.14）：只读。`info` 一次给出模型报告（描述符、动画层、菜单参数、装了的插件、子物体、数量和电脑版性能等级、着色器），`check` 改完检查（丢失脚本、粉材质、丢骨骼、参数超限、菜单参数没定义、动画路径断了、MA Merge Armature 没目标、性能 Very Poor）。白名单同步加了。
7. `VrcAvatar.cs` 加 `fix_pose`（0.148.15）：把身体骨骼的旋转和 Hips 位置恢复成 Avatar 资源里的导入姿势，记 Undo；和插件的「修复 T-Pose」同一做法。
8. `VrcFace.cs`（0.148.23）：`list` 给每个形态键加 `hint`（按网格位移算的部位、哪侧、往哪动 / 变大变小、幅度；动画里用到的标「动画里有」），`capture` 另外返回眼睛在图里的高度 `eyeY` 和脸的范围 `faceBox`，桌面版拼参考图和截图的对比图用。白名单文件加了一行版本注释，桌面版据此提示工程里的 AI 工具要更新。
9. `VrcAvatar.cs`（0.148.25）：加只读的 `menu`、`animator`、`physbones`，会改的 `add_toggle`（用 MA Menu Item + Object Toggle 加开关，记 Undo）和 `set_wd`（统一动画控制器的 Write Defaults，VPM 包里的拒绝）。白名单文件的版本注释改成 0.148.25。
10. `VrcAvatar.cs`（0.148.26）：加 `add_prefab`（放 prefab 到模型下，记 Undo）、`setup_outfit`（调 MA 的 SetupOutfit.SetupOutfitUI）、`capture`（全身照）。白名单版本注释改成 0.148.26。
