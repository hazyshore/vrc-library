---
name: card-liltoon
title: lilToon 材质
when: 改 lilToon 材质颜色、描边、阴影、发光、换着色器
kind: card
packages: jp.lilxyzw.liltoon
---
## 是什么
lilxyzw 做的卡通着色器，日系模型和衣服大多用它。

## AI 常改的属性（manage_material，属性名以 get_material_info 为准）
- 主色调整：_MainTexHSVG（色相、饱和度、明度、伽马，默认 0,1,1,1），只改色相最自然；_Color 是乘在贴图上的颜色。
- 阴影：_ShadowColor、_Shadow2ndColor（改主色后阴影不搭时一起调）。
- 描边：_OutlineColor、_OutlineWidth。
- 发光：_EmissionColor。
- 改颜色的完整做法见技能 recolor。

## 注意
- lilToon 有不同的着色器变体（透明、描边、简化版等），换着色器会改材质外观，先问用户。
- 换过着色器的材质常残留旧贴图引用，装了 lilAvatarUtils 时可以用它的材质清理。
