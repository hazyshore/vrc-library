---
name: hair
title: 换头发、拼头发
when: 用户要换发型、装头发、拼几款头发（A 的前发 + B 的马尾）、去掉原来的头发
---
## 先查清楚
1. read_packages 确认装了 Modular Avatar；没装请用户在桌面版「Unity 工程 → 管理」里装。
2. find_gameobjects（by_component VRCAvatarDescriptor）找到模型根物体。
3. 找原来的头发：manage_scene get_hierarchy 看模型下面的网格物体，头发通常叫 Hair、hair、髪、Bangs、Front、Back、Side、Tail 之类。
   - 头发是单独的网格物体：之后可以停用它。
   - 头发和身体在同一个网格里（只有 Body 一个大网格）：没法单独去掉，告诉用户，可以看身体网格有没有隐藏头发的形态键。
4. 找新头发的 prefab（manage_asset search）。BOOTH 上的头发大多自带一套只有头部骨骼的 Armature，有的分成前发、后发、侧发、马尾几个网格物体。

## 装上
1. 新头发 prefab 放到模型根物体下面（不在场景里时请用户拖进来）。
2. 带 Armature 的头发：和穿衣服一样，请用户右键头发物体 → Modular Avatar → Setup Outfit，会把头发骨骼合并到 Head 骨骼。
3. 没有 Armature、只是一个网格的头发：需要 MA Bone Proxy 挂到 Head 骨骼，请用户在头发物体上加 MA Bone Proxy 组件，Target 拖 Head 骨骼。
4. 停用原来的头发网格（manage_gameobject modify，setActive false），不要删除。原来头发的 PhysBone 跟着网格所在的骨骼，停用网格不影响别的东西。

## 拼头发（几款各取一部分）
- 每款头发只留需要的那部分：把不要的网格子物体停用（setActive false）。比如 A 只留 Front / 前髪，B 只留 Tail / ツイン。
- 拼之前先确认每款要的部分是单独的网格物体；不是单独的（前发后发在同一个网格里）就拆不出来，告诉用户换一款分件的。
- 几款头发的发色不一样时要统一颜色，先问用户以哪一款为准（或者要什么颜色），然后按技能 recolor 里「把几个部位的颜色统一」的做法：装了 Texture Color Adjuster 就用它（按参考部位的色彩分布重新上色，发丝明暗不变，效果比调色相好得多）；没装就用 lilToon 的色相调整凑近。

## 检查
- 拼好后头发之间可能有缝或重叠：请用户在 Scene 里转着看，告诉用户可以微调各部分物体的位置（manage_gameobject modify position，数值很小，0.001 量级）。
- read_console 看报错；提醒用户进 Play 模式看头发跟着头动、PhysBone 摆动正常。
