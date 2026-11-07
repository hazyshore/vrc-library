---
name: card-thryeditor
title: ThryEditor（Poiyomi 的材质面板、锁定）
when: 改 Poiyomi 材质、锁定 / 解锁着色器、材质预设、动画改 Poiyomi 属性不生效
kind: card
packages: com.poiyomi.thryeditor
---
## 是什么
Poiyomi 着色器用的材质面板（Inspector 界面）。Poiyomi 的「锁定（Lock In）」也是它做的：把材质编译成只含用到的功能的专用着色器，性能更好；上传时会自动锁定。

## 和 AI 改材质有关的
- 锁定了的材质，很多属性改不了或改了没用：要改时请用户先在材质面板顶上点解锁（Unlock），改完再锁或让上传时自动锁。
- 想用动画改的属性（比如开关颜色），要在锁定前右键这个属性标成 Animated（需要不同材质用不同值时选 Rename Animated），不然锁定后动画不生效。
- 材质预设、拷贝属性等都在这个面板里，讲给用户点。

## 注意
- d4rkAvatarOptimizer 不能合并已锁定的材质；用了 Rename Animated 的要保持锁定。
