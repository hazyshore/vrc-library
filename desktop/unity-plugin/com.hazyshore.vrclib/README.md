# VRC 素材库工具

在 Unity 2022.3 的 **Window → Package Manager** 点 **＋ → Add package from tarball**，选择发来的 `.tgz`。如果之前通过 VRC 素材库桌面版安装了插件，在桌面版「Unity 工程 → 管理」更新即可。

## MMD 本地播放器

在编辑模式中选中带 Humanoid Animator 的角色，打开 **VRC 素材库 → MMD 本地播放器**。选择舞蹈 VMD 或已转换的 AnimationClip，按需添加镜头 VMD 和项目中的 AudioClip，点「载入预览」后播放。VMD 可从磁盘选择或直接拖入。底部支持暂停、循环和拖动进度。

要看头发、衣摆和尾巴的物理效果，选择 Hierarchy 里的角色后点 **进入 Play 并跳舞**，在 Game 视图观看。默认勾选「随 Unity Play 开始」，选好角色和动作后也可以直接点 Unity 顶部的 Play。场景播放使用角色现有的 PhysBone 等组件和临时摄像机，播放器窗口仍可暂停、拖动和循环。点「结束场景播放」可留在 Play 模式继续调试，退出 Play 会清理播放会话。

「播放倍速」可在编辑预览和 Play 模式下随时调整。动作、镜头和音乐会从当前进度一起变速，音乐音调也会随倍速变化。

编辑模式预览使用临时场景中的角色副本。VMD 按标准日文骨名映射躯干、四肢、手指和足 IK，表情使用同名 BlendShape。需要自定义骨骼或表情映射时，可先将动作转换为 AnimationClip。

## VRChat 模型风源

用于把风源随自己的 Avatar 上传到 VRChat。工程需要 VRChat Avatars SDK 和 Modular Avatar，接触感应自然风使用 SDK 3.10.6 或以上。

1. 在场景中选中 Avatar，打开「VRC 素材库 → PhysBone 风场 → Avatar 风源 → VRChat 模型」。
2. 检查受风的头发和衣摆，应用到 Avatar 后用 SDK 构建上传。
3. 游戏里打开表情轮盘「拍照自然风」，可开关风、调风力和风向，也可把风源固定到地图。默认勾选「不同步参数」，占 0 bit 同步预算，风力、风向等控制在本地生效。需要同步这些控制时可取消勾选，再更新并上传。

## Unity 拍照风源

打开「VRC 素材库 → PhysBone 风场 → Avatar 风源 → Unity 拍照」，选择场景里的 Avatar，点「进入 Play 并试吹」。可以边构图边调风向、风力、阵风；展开「选择受风骨链」可修正自动推荐，展开「精调发束和衣摆」可调起风、回落时间、分组强度及衣摆延迟。结束预览、切换页签或退出 Play 会释放临时控制。此模式需要 VRChat Avatars SDK。
