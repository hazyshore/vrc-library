---
name: card-poiyomi
title: Poiyomi 材质
when: 改 Poiyomi 材质、Poiyomi 粉了、锁定后动画不生效
kind: card
packages: com.poiyomi.toon, com.poiyomi.pro
---
## 是什么
Poiyomi 着色器，功能很多；材质面板是 ThryEditor（见 card-thryeditor）。

## AI 改材质
- 各版本属性名不一样，一定先 manage_material get_material_info 看实际属性。常见：_Color，色相 _MainHueShift（配合 _MainHueShiftToggle），_Saturation，_MainBrightness。
- 锁定了的材质要先请用户解锁再改；想被动画控制的属性锁定前要标 Animated。
- 粉材质：多半是 Poiyomi 版本不对或锁定的着色器丢了，请用户在材质面板解锁再锁一次，或者重装 Poiyomi；vrc_avatar check 会列出粉材质。

## 配合
- d4rkAvatarOptimizer 推荐的着色器之一，但锁定的材质不能被它合并。
