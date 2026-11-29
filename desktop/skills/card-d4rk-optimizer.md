---
name: card-d4rk-optimizer
title: d4rkAvatarOptimizer
when: 进一步减少网格和材质槽数、合并材质、合并 FX 开关层
kind: card
packages: d4rkpl4y3r.d4rkavataroptimizer
---
## 是什么
d4rkpl4y3r 做的优化器，目标是把蒙皮网格和材质槽数压到最少：合并网格和材质、删或烘焙没用的形态键 / 骨骼 / 组件、把 FX 的开关层合成 Direct BlendTree、删没用的动画参数。

## 怎么用
- 在模型上加 `d4rkAvatarOptimizer` 组件，勾「Apply on Upload」，照常上传：上传前自动优化，场景里的模型不改。
- 不要用旧的「Create Optimized Copy」按钮：作者说它和 MA、VRCFury 这类非破坏性工具配合不好。
- 预设：Standard（保守，15 万面以上或材质很多时用）；Shader Toggles（15 万面以下推荐，用着色器里的开关合并不同开关状态的网格，GPU 稍贵、draw call 更少；被别人屏蔽着色器时开关的网格会显示出来）；Aggressive（实验性，要多测）。

## 常见坑
- 合并后变粉：换 Standard 预设，或用 Poiyomi 等它支持的着色器。锁定（Lock In）了的材质不能合并；Poiyomi 用了「Rename Animated」的材质要保持锁定。
- NaNimation Toggles 可能把名牌 / 聊天框位置弄乱。
- 它的预览、调试面板在用了 MA / VRCFury 时可能不准（那些工具上传时才改模型）。
- SPS / DPS、Real Kiss、VirtualLens 会自动排除。

## 和别的优化插件
- 官方文档没提和 AAO 一起用的情况，两个都会合并网格材质。建议只用一个当主力：用 MA 的模型先用 AAO；想再压材质槽时单独试 d4rk，上传后对比 SDK 面板和实际效果，有问题就只留一个。
