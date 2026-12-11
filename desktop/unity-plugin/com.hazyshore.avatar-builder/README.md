# VRC 素材库 · Avatar 构建

在 Windows 桌面版打开「Unity 工程 → 管理 → Unity 插件」，点「一键安装」或「更新」。工程使用 Unity 2022.3 或更新版本并已安装 VRChat Avatars SDK 3.10.6 至 3.10.x 的正式版本时，桌面版会随「VRC 素材库工具」一起安装 Avatar 构建插件。也可以在 Unity Package Manager 点「+ → Add package from disk」，选择本目录的 `package.json`。已验证 Unity 2022.3.22f1、VRChat SDK 3.10.6 和 Windows x64 本地测试。

在 Unity 左侧的 Hierarchy（层级）选中场景中的 Avatar 或它的子物体，打开「VRC 素材库 → Avatar 测试与上传」。点「怎么用」可在 Unity 里查看简明说明。

- **本地试穿（Windows）** 用加速构建生成测试 Avatar，然后在 VRChat 的 Avatar 菜单里打开 **SDK Test Avatars** 试穿。试穿效果只有你自己能看到。构建沿用 SDK 的 LZMA 压缩。
- **上传到 VRChat…** 打开 SDK 的 Builder 页，选中当前 Avatar，并切换到在线发布模式。核对账号、Blueprint ID 对应的 Avatar、平台、缩略图和可见性后，在 SDK 中点击 **Build & Publish**。SDK 负责新建或更新 Avatar、版权确认、上传取消与错误提示。当前选中 Avatar 的 Windows 发布构建使用完整重拍和构建优化。发布其他平台或平台覆盖对象时按 SDK 的流程执行。
- **其他测试方式 → 只改姿势时测试（复用图标）** 适合在同一编辑器会话内连续调整 AvatarPoseLibrary 的姿势动画。第一次成功构建保存已拍图标的像素，后续按 Avatar、动画资源及修订、拍摄参数和图标尺寸复用。改动单独的姿势动画会重拍该姿势。快照上限为 64 MiB，超出部分继续正常拍摄。Console 会列出本次复用与拍摄数量。
- **其他测试方式 → 用原版 SDK 测试** 直接走 SDK 的 Build & Test，可用于核对外观或比较耗时。

复用的图标保留上次拍到的外观，包括动态材质在拍摄瞬间的状态。改动衣服、材质、灯光或场景构建工具后，运行一次「本地试穿（Windows）」可刷新所有图标并清除快照。切换 Avatar、重载脚本或进入 Play Mode 也会清除快照。各模式都保留 SDK 的本地打包与校验流程。

在已验证的 Fuwa Shadow 实现上，加速构建会批量写入动画曲线。在已验证的 Avatar Optimizer 实现上，加速构建会省去内容相同的转场数组写回。

在匹配的 AvatarPoseLibrary 与 NDMF 版本中，快速构建会把生成的小缩略图存入 NDMF 共用的临时资产文件。每张图仍是独立纹理，菜单引用、分辨率及 SDK 压缩设置保持原值。Console 会报告本次共用文件的图标数量。

本地构建可以在 Unity 的 Background Tasks 中查看进度，Console 会显示分段耗时和本地文件路径。SDK 校验失败时以报错为准。VRChat 客户端可在测试 Avatar 列表中读取本地结果。在线发布进度和最终结果见 SDK 面板。从插件菜单发布 Windows Avatar 时，SDK 确认上传成功后，Unity 会响一声，并在 Console 中记录 Avatar 名称和 ID。
