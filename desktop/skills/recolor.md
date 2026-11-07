---
name: recolor
title: 改颜色（lilToon / Poiyomi 材质）
when: 用户要改发色、衣服颜色、瞳色，或者把几样东西的颜色调成一样
---
## 先查清楚
1. 找到要改的物体和它的材质：manage_gameobject / find_gameobjects 找物体，manage_material get_material_info 看材质用的着色器和属性。
2. 先问用户要什么颜色（可以说「参考图那样的银白」），改之前说明要改哪几个材质。
3. 同一个材质常被几个物体共用（比如头发和眉毛），改材质会一起变；只想改其中一个时先告诉用户。

## 把几个部位的颜色统一（拼头发、拼衣服时最常用）
首选 Texture Color Adjuster（nekoare，MIT 免费）：把一个部位的贴图按另一个部位的色彩分布重新上色，明暗和质感不变。
1. read_packages 看有没有 dev.nekoare.tex-col-adjuster。没有就告诉用户：在桌面版「Unity 工程 → 仓库」添加 `https://nekoare.github.io/texture-color-adjuster/index.json`，再在「管理」里装 Texture Color Adjuster（它要 NDMF，装了 Modular Avatar 就有）。用户 Assets 里放着旧版 1.x 的，建议换成新版。
2. 这个插件是窗口操作，AI 的工具点不了，请用户照着做：
   - 菜单 Tools → TexColAdjuster 打开窗口，选「パーツで指定」（按部位）。
   - 「要改的部位」拖要改色的那款头发（比如 B 的马尾），「参考部位」拖颜色正确的那款（比如 A 的前发）；有好几个材质时选头发那个。
   - 模式选「LABヒストグラムマッチング（推奨）」，在 Scene 里看实时预览，不满意调亮度、饱和度。
   - 保持 NDMF 开着，点「パーツごとに適用」：给模型加一个组件，上传时才生成新贴图，原贴图、原材质都不改。
   - 只想调某种颜色（比如只调发梢挑染）时用吸管（スポイト）在 Scene 里点那块颜色。
3. 用户做完后，AI 用 find_gameobjects（by_component，searchTerm TextureColorAdjustmentComponent）确认组件加上了；有几款要统一就每款各做一次。
4. 提醒：黑发改成很亮的颜色（比如黑 → 粉）这类明暗差很大的，贴图会出现色带，插件会警告；这种情况换一款浅色的头发更好。
没装、也不想装时，用下面 lilToon 的色相调整凑近。

## lilToon
- 有贴图的部分（头发、衣服大多有）：调色相用 _MainTexHSVG（四个数：色相 -0.5～0.5、饱和度、明度、伽马，默认 0,1,1,1）。只改色相保留贴图的明暗和花纹，效果最自然。
  - 例：蓝发改粉发，色相大约挪 0.3～0.4；改之后拍一张给用户看，不对再调。
  - 要变白、银色：饱和度调低（0.1～0.3），明度调高（1.1～1.4）。
  - 要变黑：明度调低（0.3～0.5）。
- 整体染一层颜色：_Color（主颜色，和贴图相乘，只能变暗变色，不能变亮）。
- 阴影颜色：_ShadowColor、_Shadow2ndColor，改了主色后阴影颜色不搭时一起调。
- 发光：_EmissionColor。
- 用 manage_material set_material_shader_property 改，属性名照 get_material_info 里的写。

## Poiyomi
- 各版本属性名不一样，一定先 get_material_info 看实际有哪些属性。
- 常见的是主颜色 _Color，色相 _MainHueShift（0～1）配合开关 _MainHueShiftToggle，饱和度 _Saturation，亮度 _MainBrightness。
- Poiyomi 的材质常是「锁定」状态（材质面板顶上有锁），锁定后改属性没用：请用户先在材质面板解锁再改，上传时会自动重新锁（见 card-thryeditor）。
- 颜色要被开关 / 动画改的，锁定前要右键属性标 Animated，不然上传后动画不生效。

## 换过着色器之后
- 材质换过着色器常残留旧贴图引用，模型会变大；装了 lilAvatarUtils 时建议用户用它 Tools 页的材质清理（card-lilavatarutils）。

## 注意
- 很多材质是商品自带的原件，改了会影响所有用这个材质的工程物体。用户在意时，先复制一份材质（manage_asset duplicate，要确认）再改副本、换到物体上（manage_material assign_material_to_renderer）。
- 一次只改一两个属性，改完让用户看效果，不要一口气改一堆。
- 改错了可以用 Unity 的 Ctrl+Z 撤销；告诉用户每次改了什么、原来的值是多少。
