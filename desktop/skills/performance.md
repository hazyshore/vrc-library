---
name: performance
title: 上传前性能检查与优化
when: 用户问性能等级、Very Poor、模型太重、下载太大、显存太大、上传前检查、怎么优化
---
## 先数一数
1. vrc_avatar info：counts（网格、材质槽、三角面、骨骼、PhysBone、碰撞体、Contact、灯光、声音、粒子、Cloth）、performancePC（每项在哪个等级）、shaders、plugins（装了哪些优化插件）。
2. 这是编辑模式下的数，MA / AAO 等上传时会合并、删掉一部分。SDK 面板的等级在用了非破坏性工具时也不准；要看真实结果，请用户进 Play 模式看 AAO 作者的 Actual Performance 窗口（com.anatawa12.gists），或上传后看游戏里的等级。
3. 找出最拖后腿的那一项，优化就对准它。

## VRChat 电脑版性能等级（Excellent / Good / Medium / Poor，超过 Poor 就是 Very Poor）
- 三角面：32,000 / 70,000 / 70,000 / 70,000
- 蒙皮网格：1 / 2 / 8 / 16
- 普通网格：4 / 8 / 16 / 24
- 材质槽：4 / 8 / 16 / 32
- 骨骼：75 / 150 / 256 / 400
- PhysBone 组件：4 / 8 / 16 / 32；PhysBone 碰撞体：4 / 8 / 16 / 32
- 贴图显存：40MB / 75MB / 110MB / 150MB
手机版（Quest / Android）的线更严。

## 优化插件怎么分工（先看这个工程装了哪些，对应的资料卡用 load_skill 读）
- 网格、材质槽、骨骼、形态键、没用的物体：AAO 的 Trace And Optimize（card-aao）。用 MA 的模型首选它，几乎不用调。
- 还想再压材质槽、合并不同开关状态的网格：d4rkAvatarOptimizer（card-d4rk-optimizer）。和 AAO 都会合并网格材质，官方没说能叠加，只用一个当主力，试 d4rk 时单独测。
- 贴图显存、下载大小：Avatar Compressor（card-avatar-compressor），和 AAO 是推荐搭配。没装时可以改贴图导入设置的 Max Size（改导入设置要用户确认）。
- FX 动画层太多（MA 开关很多）：MA2BT（card-ma2bt）；AAO 的 Optimize Animator 也会合并简单的层，两个一起用没问题。
- 衣服盖住的身体面：AAO Remove Mesh By BlendShape。
- 换过着色器的材质残留旧贴图：lilAvatarUtils 的材质清理（card-lilavatarutils）。
- 没装的插件：告诉用户能省什么、在「Unity 工程 → 管理」怎么装（Hazyshore 镜像里大多有），等用户装好再继续。

## 其他省法（按省力程度）
1. 停用的衣服、配件：编辑模式下停用但菜单里没开关的，上传时还会算进去；问用户是不是不要了，AAO 会去掉停用且没被动画打开的物体。
2. PhysBone 太多：见技能 physbone 的「性能」一节。
3. 面数太高：多半是衣服 / 头发本身面多，AI 没法减面；告诉用户哪件最多（info 的 children），由用户决定换不换。

## 汇报
列一张表：每项现在多少、在哪个等级、最拖后腿的是哪一项、建议先做哪一步（用哪个插件、加在哪、选什么设置）。只做用户同意的那几步；加组件用 manage_components add，加在模型根物体上。
