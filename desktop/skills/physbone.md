---
name: physbone
title: 调 PhysBone（头发、裙子、尾巴的晃动和碰撞）
when: 用户说头发 / 裙子 / 尾巴乱飞、太硬、太软、穿进身体、穿模、抓不了，或 PhysBone 太多影响性能
---
## 先查清楚
1. vrc_avatar physbones：每个 PhysBone 的路径、带动多少骨骼、主要参数和碰撞体；colliders 里每个碰撞体的形状大小、被几个 PhysBone 用。
2. 对上用户说的那一串：按路径找（头发多在 Head 下面，裙子多在 Hips 下面或衣服自己的骨架里，尾巴在 Hips 后面）。拿不准就把候选列给用户。
3. 一样的问题常在左右成对或好几串上，一起改，改成一样的值。

## 常见问题怎么调（manage_components set_property，componentType 写 VRCPhysBone）
- 乱甩、太软：Pull 调高（0.2～0.4），Stiffness 调高（0.2～0.5）；走路时晃太多就调高 Immobile（0.3～0.7）。
- 太硬、像木头：Pull、Stiffness 调低。
- 不往下垂：Gravity 调高一点（0.05～0.2）。
- 甩过头、翻到头顶：用角度限制，limitType 设 Angle，maxAngle 30～60。
- 穿进身体（裙子穿腿、头发穿脸）：
  - 先看 colliders 里有没有现成的碰撞体（头、胸、大腿常有），把它加进这个 PhysBone 的碰撞体列表。
  - 这个 PhysBone 的碰撞半径（Radius）是 0 时设成 0.02～0.05，不然碰不到。
  - 没有合适的碰撞体时：在骨骼下面建一个子物体（manage_gameobject create），加 VRCPhysBoneCollider（裙子用大腿上的 Capsule，头发用头上的 Sphere），再加进列表。
  - 碰撞体列表是对象引用的数组，set_property 设不进去时，请用户把碰撞体拖进 Inspector 的 Colliders 列表，说清楚拖哪个到哪里。
- 抓不了 / 不想被抓：allowGrabbing、allowPosing。
- 参数值的写法照 physbones 里显示的（枚举是名字，如 True / False、Angle）。

## 性能
- 电脑版 PhysBone 组件 Good ≤8、Medium ≤16、Poor ≤32，受影响骨骼 Good ≤64、Medium ≤128、Poor ≤256（physbones 的 totals 能看到）。
- 省的办法：几串分开的头发可以用一个放在共同父骨骼上的 PhysBone 带动（问用户，效果会变）；不需要晃的小饰品的 PhysBone 停用；碰撞体只加给真的会碰到的那几串。
- 别为了等级把所有 PhysBone 都删掉，先告诉用户代价。

## 检查
- 再看一次 physbones，确认改到了。
- 告诉用户进 Play 模式走两步、甩甩头看效果；改的值 Ctrl+Z 能撤销。

## 不要做的
- 不要删除 PhysBone 和碰撞体，要停用就停用。
- 不要改衣服 / 头发 prefab 资源本身（改场景里的实例）。
- 不要保存场景。
