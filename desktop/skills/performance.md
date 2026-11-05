---
name: performance
title: 上传前性能检查与优化
when: 用户问性能等级、Very Poor、模型太重、上传前检查、怎么优化
---
## 先数一数
用 find_gameobjects（searchMethod by_component，includeInactive true）在模型下面数：
- SkinnedMeshRenderer、MeshRenderer 的个数
- 材质槽总数（manage_gameobject / get_info 看每个渲染器的材质数）
- VRCPhysBone、VRCPhysBoneCollider 的个数
- 有没有 Light、AudioSource、ParticleSystem、Cloth

## VRChat 电脑版性能等级（Excellent / Good / Medium / Poor，超过 Poor 就是 Very Poor）
- 三角面：32,000 / 70,000 / 70,000 / 70,000
- 蒙皮网格：1 / 2 / 8 / 16
- 普通网格：4 / 8 / 16 / 24
- 材质槽：4 / 8 / 16 / 32
- 骨骼：75 / 150 / 256 / 400
- PhysBone 组件：4 / 8 / 16 / 32；PhysBone 碰撞体：4 / 8 / 16 / 32
- 贴图显存：40MB / 75MB / 110MB / 150MB
以 SDK 构建面板（VRChat SDK → Show Control Panel → Builder）显示的为准，这里是大概的线；手机版（Quest / Android）线更严。

## 优化建议（按省力程度）
1. Avatar Optimizer（AAO，anatawa12 的仓库）：在模型根物体加 Trace And Optimize 组件（Anatawa12.AvatarOptimizer.TraceAndOptimize），上传时自动合并网格、删掉没用的骨骼和形态键，不改原文件。没装就请用户在「Unity 工程 → 管理」装（Hazyshore 镜像里有）。
2. 停用的衣服、配件：编辑模式下停用但菜单里没开关的，上传时还会算进去，问用户是不是不要了，不要的停用并且 AAO 会去掉；真不要的建议移出模型。
3. 贴图太大：头发、衣服 4K 贴图改成 2K 一般看不出来，告诉用户在贴图的导入设置里改 Max Size（改导入设置要用户确认）。
4. PhysBone 太多：同一束头发拆成很多个 PhysBone 的，可以合并成一个带多根骨骼的；这个改动大，先说明再问。

## 汇报
列一张表：每项现在多少、在哪个等级、最拖后腿的是哪一项、建议先做哪一步。只做用户同意的那几步。
