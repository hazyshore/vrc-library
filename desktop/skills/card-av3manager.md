---
name: card-av3manager
title: Avatars 3.0 Manager（VRLabs，合并动画控制器）
when: 手动合并小道具的动画控制器、同步参数（不用 MA 的老式小道具）
kind: card
packages: dev.vrlabs.av3manager
---
## 是什么
VRLabs 的编辑器工具（不是上传时自动处理的）：把别的动画控制器合并进模型的动画层控制器，并把它的参数同步到表情参数里。适合没有做成 MA prefab 的老式小道具。

## 怎么用（窗口操作，AI 点不了，讲给用户）
1. 菜单 VRLabs → Avatars 3.0 Manager，把模型拖进 Avatar 栏。
2. 展开要合并的层（一般是 FX），点「Add animator to merge」，Controller 选小道具的控制器。
3. 参数名和现有的重名时会自动加后缀，按需要改或去掉。
4. 「Merge on current」直接改模型的控制器；「Merge on new」合并到一份副本（更安全，推荐）。然后同步参数。

## 注意
- 能用 MA（Merge Animator）装的小道具优先用 MA，不改模型原来的控制器。
- 合并后用 vrc_avatar animator 看 WD 有没有混用、vrc_avatar menu 看参数位数。
