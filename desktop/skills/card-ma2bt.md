---
name: card-ma2bt
title: MA2BT（把 MA 开关层合成 BlendTree）
when: FX 层太多、MA 开关很多、动画层性能
kind: card
packages: com.zhuozhi.ma2bt-pro
---
## 是什么
Modular Avatar 的 Object Toggle、Material Setter、Shape Changer 等，每个都会生成一个动画层。MA2BT 在 MA 处理完之后，把符合条件的这些层合成一个 Direct BlendTree 层，减少 FX 层数。上传时自动处理（NDMF），控制台里带「[MA2BT]」的日志就是它的结果。下面按免费版 MA2BT 的说明写，Pro 版多出来的设置以它的面板为准。

## 怎么用
- 在模型根物体加 MA2BT 组件（Add Component → MA2BT → MA2BT），照常上传。
- 能合并的层：名字以「MA Responsive:」开头（勾「Scan All Layers」可以扫所有层）、只有默认和一个条件两个状态（勾「Multi-State Layers」可以多状态）、每个入口过渡只看一个参数、过渡都是瞬间的（Duration 0、没有 Exit Time）。

## 配合
- 装了 AAO 等也会合并层的插件时，它生成的「MA_To_BlendTree_Layer」会被再合并一次，这是正常的；想单独看 MA2BT 的效果时暂时去掉别的优化器。
