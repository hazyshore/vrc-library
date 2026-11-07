---
name: card-avatar-compressor
title: Avatar Compressor（LAC 贴图压缩）
when: 贴图显存太大、下载大小太大、Quest 版贴图要压
kind: card
packages: dev.limitex.avatar-compressor
---
## 是什么
Limitex 做的非破坏性贴图压缩（NDMF）：按每张贴图的复杂度自动选压缩程度，上传时生成压缩后的副本，原贴图不改。电脑版用 DXT/BC，Quest 用 ASTC。

## 怎么用
- 在模型根物体（有 VRC Avatar Descriptor 的）加 `LAC Texture Compressor`（Add Component → Avatar Compressor → LAC Texture Compressor），选预设后照常上传。
- 预设：HighQuality / Quality / Balanced（推荐）/ Aggressive（Quest、显存紧张）/ Maximum（可能看得出画质下降）/ Custom；还有带 + 的中间档。
- 「Preview Compression Results」能看压缩前后的显存和每张贴图的复杂度；某张不想压就「冻结」它（Skip 或指定倍率、格式）。
- 法线、发光贴图有专门处理；不认识的属性上没压过的贴图默认跳过（保护遮罩、SPS 烘焙数据）。

## 配合
- 在 MA 之后、AAO 之前处理；作者推荐和 AAO 一起用。
- 用户要选预设时，先用 Balanced，上传后看效果再决定要不要更狠。
