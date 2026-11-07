---
name: outfit
title: 给模型穿衣服（从素材库挑 → 导入 → 穿上 → 拍照检查）
when: 用户要穿衣服、换衣服、装衣服、找件衣服穿上、衣服穿不上、衣服跟着动不对
---
## 先查清楚
1. vrc_avatar info：模型名、装了哪些插件（plugins 里要有 Modular Avatar）、下面已经有哪些衣服和头发（children）。场景里有多个模型时它会列出来，问用户是哪一个。
2. 没装 Modular Avatar 就停下，请用户在桌面版「Unity 工程 → 管理」里装（VPM 包不要用 manage_packages 装）。

## 衣服还不在工程里：从素材库挑
1. 用 search_assets 搜（关键词写用户说的样式，如「女仆」「泳装」，能按模型筛选时带上当前模型名）。
2. 挑 3～5 件合适的列给用户：每件写成链接 [素材名](vrclib:item/素材编号)，有 BOOTH 号的写上「BOOTH 号」，说明为什么合适（适配这个模型、风格对得上）。没有适配当前模型的就直说，并提醒非对应衣服要用转换工具。
3. 请用户点链接打开详情页，点「导入到当前工程」（缺的依赖它会一起装）。导入在 Unity 里完成后让用户回来说一声。
4. 用户说好了：recent_imports 看导入的是哪个包，再用 manage_asset search 在 Assets 里按包名 / 素材名找 .prefab。
   - 同一件衣服常有给不同模型的几个 prefab，选名字里带当前模型名的；拿不准就列出来问用户。
   - 导入方式是「弹了导入窗口」时，用户可能还没点 Import，找不到就请用户确认。

## 穿上
1. vrc_avatar add_prefab：prefab 写找到的 Assets/… 路径，放到模型下面；记下返回的 path。
2. 返回里 next 说「接着用 setup_outfit」时：vrc_avatar setup_outfit，outfit 写上一步的 path。它会自动加 MA Merge Armature 并对好骨骼（和右键 → Modular Avatar → Setup Outfit 一样）。prefab 里已经有 MA 组件的一般不用再做。
3. setup_outfit 失败（找不到 Hips、不是人形）多半是衣服不是给这个模型 / 人形做的，告诉用户原因，不要硬穿。

## 处理穿模
- 衣服盖住的身体部位会从衣服里穿出来：先看身体网格（通常叫 Body）有没有收缩用的形态键（名字里带 shrink、縮小、隠し、hide 之类）。
- 衣服 prefab 里常已经带了 MA Shape Changer 或 MA Mesh Settings 处理收缩，先 get_info 看有没有，有就不用再加。
- 装了 AAO 时可以建议在身体上加 AAO Remove Mesh By BlendShape（见 card-aao）。
- 原来模型自带的衣服要脱掉时，用 vrc_avatar add_toggle 做成开关（默认关），或停用那件衣服的物体；不要删除。

## 拍照检查
1. vrc_avatar capture 拍正面（front），再拍背面（back）；照片会作为下一条消息发来。
2. 看：衣服有没有穿上、有没有身体从衣服里穿出来、裙子有没有插进腿里、有没有多出来或漏掉的部件。编辑模式下骨骼还没合并，衣服和身体略有错位是正常的；明显穿模时按上面的办法处理后再拍一次。
3. vrc_avatar check：有没有 MA Merge Armature 没设目标、丢骨骼、粉材质（程序做完也会自动检查一次）。
4. 告诉用户：进 Play 模式（装了 Gesture Manager 可以用它）看衣服有没有跟着动；MA 是在上传和进 Play 时才合并骨骼的。

## 不要做的
- 不要删除原来的衣服和身体网格。
- 不要手动把衣服的骨骼一根根拖到身体骨骼下面（MA 会做）。
- 不要保存场景。
