---
name: card-aao
title: Avatar Optimizer（AAO）
when: 优化模型、合并网格、删掉衣服盖住的身体、性能等级
kind: card
packages: com.anatawa12.avatar-optimizer
---
## 是什么
anatawa12 做的非破坏性优化插件：进 Play 模式或上传时才处理，场景里的模型和原文件不改。

## 最常用：Trace And Optimize
- 在模型根物体（有 VRC Avatar Descriptor 的那个）加 `AAO Trace And Optimize`（类型 Anatawa12.AvatarOptimizer.TraceAndOptimize），然后照常上传。
- 它的原则是不改变外观：自动删没用的物体、形态键、骨骼，合并网格，整理 PhysBone 设置，把简单的动画层合成 BlendTree，能处理的着色器还会压贴图。
- 选项一般保持默认。出现外观或机关坏掉，先关掉对应的选项（如 Merge Skinned Meshes、Optimize Animator、Optimize Texture）定位，再告诉用户可以向 AAO 报 bug。

## 其他常用组件
- `AAO Remove Mesh By BlendShape`：加在身体网格上，按「收缩」形态键把衣服盖住的身体面删掉（省面数、防穿模）；删多删少调 Tolerance。
- `AAO Merge Skinned Mesh`：手动指定合并哪些网格。合并后要设 Root Bone / Anchor Override，或在根物体用 MA Mesh Settings，不然可能消失或亮度不一致。
- 还有 Freeze BlendShape、Remove Mesh By Mask / Box、Merge Material、Merge Bone、Merge PhysBone、Max Texture Size 等，用到时让用户在 Inspector 里看说明。

## 注意
- SDK 面板显示的性能等级在用了非破坏性工具时不准；要看真实结果，进 Play 模式用 anatawa12 的 Gist Pack（com.anatawa12.gists）里的 Actual Performance 窗口。
- 只给 OSC 外部工具用的 PhysBone / Contact 可能被删：告诉用户用 Asset Description 标「Parameters Read By External Tools」。
- 动画里换材质槽的物体，Merge Materials 里取消勾选 Merge。
- 和 Avatar Compressor（LAC）是推荐搭配；和 d4rkAvatarOptimizer 都会合并网格材质，官方没说能叠加，见 card-d4rk-optimizer。
