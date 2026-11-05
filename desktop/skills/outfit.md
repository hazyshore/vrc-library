---
name: outfit
title: 给模型穿衣服（Modular Avatar）
when: 用户要穿衣服、换衣服、装衣服、衣服穿不上、衣服跟着动不对
---
## 先查清楚
1. vrc_avatar info：一次看清模型名、装了哪些插件（plugins 里要有 Modular Avatar）、下面已经有哪些衣服和头发（children）。场景里有多个模型时它会列出来，问用户是哪一个。
2. 没装 Modular Avatar 就停下，请用户在桌面版「Unity 工程 → 管理」里装（VPM 包不要用 manage_packages 装）。
3. 找衣服：manage_asset search 搜衣服的 prefab（名字里常带模型名，如 xxx_Manuka.prefab）。同一件衣服常有给不同模型的几个 prefab，选名字里带当前模型名的；拿不准就列出来问用户。
4. 看衣服是不是给这个模型做的：商品名、prefab 名、文件夹名里有没有当前模型名。不是给这个模型的衣服直接穿会对不上体型，告诉用户需要「もちふぃった～」之类的转换工具，不要硬穿。

## 穿上
1. 衣服 prefab 要在场景里、放在模型根物体下面（作为直接子物体）。不在场景里时请用户把 prefab 拖到模型上（拖到 Hierarchy 里的模型根物体上），等用户说好了再继续。
2. 最稳的装法：请用户在 Hierarchy 里右键衣服物体 → Modular Avatar → Setup Outfit。这一步会自动加 MA Merge Armature 并对好骨骼。这个菜单需要先选中物体，execute_menu_item 做不到选中，所以让用户点。
3. 用户点完后检查：vrc_avatar info 看这件衣服的 components 里有没有 MA ModularAvatarMergeArmature。

## 处理穿模
- 衣服盖住的身体部位会从衣服里穿出来：先看身体网格（通常叫 Body）有没有收缩用的形态键（名字里带 shrink、Shrink、縮小、隠し、hide、胸、腕 之类）。
- 衣服 prefab 里常已经带了 MA Shape Changer 或 MA Mesh Settings 处理收缩，先 get_info 看有没有，有就不用再加。
- 没有时把要收缩的形态键列给用户，说明可以在衣服上加 MA Shape Changer 设置，问用户要不要。
- 原来模型自带的衣服要脱掉时，把那件衣服的网格物体停用（manage_gameobject modify，setActive false），不要删除。

## 检查
- vrc_avatar check：有没有 MA Merge Armature 没设目标、丢骨骼、粉材质（程序在你做完后也会自动检查一次）。
- read_console 看有没有报错。
- 告诉用户：进 Play 模式看一下衣服有没有跟着动、有没有穿模；MA 是在上传和进 Play 时才合并骨骼的，编辑模式下骨骼还是分开的，这是正常的。

## 不要做的
- 不要删除原来的衣服和身体网格，只停用。
- 不要手动把衣服的骨骼一根根拖到身体骨骼下面（MA 会做）。
- 不要保存场景。
