---
name: card-lilavatarutils
title: lilAvatarUtils（查看贴图 / 材质 / 动画，清理材质）
when: 查哪些贴图占显存、材质用了什么、清理材质残留、删丢失的组件、看光照效果
kind: card
packages: jp.lilxyzw.avatar-utils
---
## 是什么
lilxyzw（lilToon 作者）做的编辑器窗口，不是上传时自动处理的。菜单 Tools → lilAvatarUtils，把模型拖进去，按页查看和编辑。

## 各页
- Textures、Materials、Animation、Renderers、PhysBone、PB Colliders：列出模型用到的这些东西，方便找大贴图、看谁用了哪个材质。
- Lighting：看各种光照下的样子，以及别人屏蔽着色器时的样子。
- Tools：
  - 材质清理：删掉当前着色器用不到的属性（换过着色器的材质常残留旧贴图引用，会让模型变大），推荐做。
  - 动画控制器清理：删没被引用的子资源。
  - 删除丢失的组件（Missing）。

## 什么时候提
- 性能 / 下载大小优化时，建议用户先用 Tools 页做材质清理。
- vrc_avatar check 报丢失脚本时，用户想一键清掉可以用这里（先确认那些丢失的脚本确实不要了）。
