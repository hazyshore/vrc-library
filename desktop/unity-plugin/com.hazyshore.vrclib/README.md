# VRC 素材库工具 · 风场

在 Unity 2022.3 的 **Window → Package Manager** 点 **＋ → Add package from tarball**，选择发来的 `.tgz`。如果之前通过 VRC 素材库桌面版安装了插件，在桌面版「Unity 工程 → 管理」更新即可。

## VRChat 模型风源

用于把风源随自己的 Avatar 上传到 VRChat。工程需要 VRChat Avatars SDK 和 Modular Avatar，接触感应自然风使用 SDK 3.10.6 或以上。

1. 在场景中选中 Avatar，打开「VRC 素材库 → PhysBone 风场 → Avatar 风源 → VRChat 模型」。
2. 检查受风的头发和衣摆，应用到 Avatar 后用 SDK 构建上传。
3. 游戏里打开表情轮盘「拍照自然风」，可开关风、调风力和风向，也可把风源固定到地图。默认勾选「不同步参数」，占 0 bit 同步预算，风力、风向等控制在本地生效。需要同步这些控制时可取消勾选，再更新并上传。

## Unity 拍照风源

打开「VRC 素材库 → PhysBone 风场 → Avatar 风源 → Unity 拍照」，选择场景里的 Avatar，点「进入 Play 并试吹」。可以边构图边调风向、风力、阵风；展开「选择受风骨链」可修正自动推荐，展开「精调发束和衣摆」可调起风、回落时间、分组强度及衣摆延迟。结束预览、切换页签或退出 Play 会释放临时控制。此模式需要 VRChat Avatars SDK。
