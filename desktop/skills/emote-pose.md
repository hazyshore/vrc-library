---
name: emote-pose
title: 加动作、姿势和表情，并测试
when: 用户要加拍照姿势、动作、舞蹈、表情，或者测试表情 / 手势 / 菜单 / 开关有没有效果
---
## 先查清楚
1. vrc_avatar info：装了哪些插件（APL、FaceEmo、Gesture Manager、MA）。
2. vrc_avatar menu：现有菜单和参数位数（加动作会占参数）。
3. vrc_avatar animator：Action、Gesture、FX 层有没有 WD 混用（动作和表情最容易因为 WD 卡住）。

## 加姿势、动作（拍照姿势、舞蹈）
- 装了 AvatarPoseLibrary（APL）时用它，做法见 card-avatar-pose-library：
  - 买来的「APL対応」姿势包：请用户把 prefab 拖到模型根物体下面，就装好了。
  - 自己的动画：在模型下面建一个空物体（manage_gameobject create），加 Avatar Pose Library 组件；拖动画进 Drop Area、点 Generate 这一步 AI 做不了，请用户点。
  - 参数紧张时关掉高度 / 速度 / 镜像（省 17 位）。
- 没装 APL：很多动作包是 MA prefab，拖到模型下面即可；不是 MA 的老式包用 Avatars 3.0 Manager 合并（card-av3manager）。都不合适时告诉用户 APL 可以在「Unity 工程 → 管理」装。

## 表情
- 换表情、做表情菜单：装了 FaceEmo 时建议用户用它的窗口做（AI 点不了它的窗口）。
- 表情卡住、不回正：多半是 WD 问题，按技能 animator 处理。
- 想改默认的脸型（不是表情）：用技能 face。

## 测试
- 装了 Gesture Manager（card-gesture-manager）：请用户 Tools → Gesture Manager Emulator，进 Play 模式，用轮盘点开关和动作，按钮试手势；Debug 页能看参数和各层当前状态。
- 没装时建议装（VRChat 精选仓库里就有），或上传后在游戏里测。

## 检查
- vrc_avatar menu 看参数有没有超 256 位；vrc_avatar check。

## 不要做的
- 不要直接改模型原来的 Action / FX 动画控制器去加动作，用 APL 或 MA。
- 不要保存场景。
