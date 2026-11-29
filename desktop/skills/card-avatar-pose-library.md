---
name: card-avatar-pose-library
title: AvatarPoseLibrary（APL 姿势 / 动作菜单）
when: 加姿势、拍照动作、动作菜单、舞蹈动作
kind: card
packages: com.hhotatea.avatar-pose-library
---
## 是什么
HhotateA 做的姿势库：把很多姿势动画做成菜单，所有姿势共用一个 Int 参数；上传时生成（以 Modular Avatar 为前提，没有 MA 不行）。

## 怎么用
- 在模型下面建一个空物体，加 `Avatar Pose Library` 组件；或者把现成的 APL 姿势包 prefab 直接放到模型根物体下面（很多 BOOTH 姿势包写着「APL対応」）。
- 加姿势：把动画（AnimationClip）拖到组件的 Drop Area，点 Generate。每个姿势可设名字、图标（或自动截图 Auto Thumbnail）、追踪设置（比如只动手指）、循环、速度。
- Library Name 是菜单名；同名的几个组件上传时合成一个菜单。想放到别的子菜单里，把 APL 物体放在一个 MA Menu Item（Submenu）下面。
- 参数：姿势共用一个 Int；Mode Settings 里的「高度」「速度」各约 8 位、「镜像」1 位，不需要就关掉能省 17 位。

## 常见坑
- 用了以后口型或表情卡住：Write Defaults 不一致，试预设「ポーズのみ」（只有姿势）；WD 一般由 MA 自动匹配，也能在它的 DebugMenu 里改。
- 全身追踪时站着发僵：开 locomotion 动画。
