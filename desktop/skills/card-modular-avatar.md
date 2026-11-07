---
name: card-modular-avatar
title: Modular Avatar（MA）常用组件
when: 穿衣服、加开关、装小道具、合并动画、菜单、参数（几乎所有改模都会用到）
kind: card
packages: nadena.dev.modular-avatar
---
## 是什么
bd_ 做的非破坏性改模框架：上传、进 Play 时才把衣服、菜单、动画合进模型，原文件不改。很多小道具做成「MA 对应」的 prefab，拖到模型下面就装好。

## 常用组件（Add Component → Modular Avatar）
- 穿衣服：Merge Armature（衣服骨骼合到身体骨骼；右键衣服 → Modular Avatar → Setup Outfit 自动加），Bone Proxy（把物体挂到某根骨骼上，如头饰挂 Head）。
- 菜单：Menu Installer（把菜单装进模型）、Menu Item（一个按钮 / 开关 / 滑条 / 子菜单）、Menu Group。
- 参数：Parameters（声明参数、同步、保存、默认值）。
- 开关类（Reactive）：Object Toggle（开关物体）、Shape Changer（开关时改形态键 / 删面）、Material Setter / Material Swap（换材质）、Mesh Cutter。
- 动画：Merge Animator（把小道具的动画控制器合到某个层，可勾 Match Avatar Write Defaults）、Merge Blend Tree。
- 其他：Mesh Settings（统一 Anchor Override / Root Bone、亮度一致）、Blendshape Sync（衣服跟身体的形态键同步）、Visible Head Accessory（第一人称能看到的头饰）、World Fixed Object、Scale Adjuster、Platform Filter（只在电脑 / Quest 上生效）。

## 注意
- AI 加开关用 vrc_avatar add_toggle（MA Menu Item + Object Toggle）。
- 编辑模式下骨骼还是分开的、菜单没合进去，这是正常的；进 Play 或上传后才合并。
- 版本 1.10 以上才有 Object Toggle 等开关组件；用户的 MA 太旧时请在「Unity 工程 → 管理」更新。
