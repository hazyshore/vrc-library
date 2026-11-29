---
name: toggles-menu
title: 加开关、整理菜单、省参数
when: 用户要给衣服 / 配件加开关、菜单里加按钮、菜单太乱、参数不够（超 256 位）、开关不生效
---
## 先查清楚
1. vrc_avatar menu：看现在的菜单树、参数各占几位、MA 菜单项，以及 estimatedBits（MA 上传时自动加的参数也算上的估算）。
2. 要开关的物体在哪：vrc_avatar info 的 children，或 find_gameobjects。路径从模型根物体下一层写起，如 `Outfit/Skirt`。
3. 已经有开关的不要重复加：看 menu 里的 maMenuItems，也看 info 里那个物体有没有 MA ObjectToggle / VRCFury 组件。

## 加普通开关（显示 / 隐藏）
- vrc_avatar add_toggle：name 写菜单里显示的名字，objects 写要一起开关的物体（一套衣服的上衣和裙子可以放在一个开关里）。
- 开 = 显示。物体在场景里会先被关掉，由开关决定显示不显示，这是正常的。MA 的预览会按默认值显示。
- default_on：平时穿着的写 true，平时不显示的配件写 false。不写时按物体现在是否显示。
- saved：一般 true（换模型、重进游戏后记住）。
- synced：别人也要看到效果的写 true（占 1 位）；只给自己看的东西（比如自己视角的提示）写 false，不占位。
- 不要拿骨架（Armature）、身体、脸的网格做开关；工具会拒绝。
- 一次加好几个开关时，一个一个调用。

## 工具做不到的，告诉用户怎么做
- 几套衣服多选一（换装）：请用户在 Inspector 里做，几个 MA Menu Item 用同一个参数名、Toggle 各自不同的 Value（1、2、3…），每个下面配自己的 MA Object Toggle；这样整组只占一个 Int（8 位），比每套一个开关省。
- 调颜色 / 调大小的滑条（Radial）、改材质、改形态键的开关：MA 有 Material Setter、Shape Changer 这些组件，说明做法让用户在 Inspector 里加。
- 菜单分子菜单：在「开关（VRC素材库）」下面再建子物体，挂 MA Menu Item（类型 SubMenu、来源选子物体）；每层最多 8 个，MA 超出会自动分页。

## 参数不够（超 256 位）
按先后试：
1. menu 里看哪些参数没在菜单和动画里用（检查 check 的 menu_param 也能看出对不上的），没用的请用户确认后去掉。
2. 只影响自己的参数改成不同步（synced false）。
3. 互斥的几个 Bool（几套衣服、几种发型）合成一个 Int：8 个以上 Bool 才划算。
4. 装了 VRCFury 时，它的参数压缩（Parameter Compressor）能在超出时自动压缩，代价是开关同步变慢一点。
5. 再不够就是要做取舍：问用户哪些开关不常用，可以拿掉。

## 检查
- vrc_avatar menu 再看一次：新开关在不在、estimatedBits 有没有超 256。
- vrc_avatar check（程序做完也会自动检查）。
- 告诉用户：进 Play 模式用 Gesture Manager 或直接在游戏里试开关；MA 的开关是上传、进 Play 时才生成动画的。

## 不要做的
- 不要直接改描述符的 FX 动画控制器、表情参数、表情菜单资源来加开关（容易和 MA / VRCFury 冲突），用 add_toggle。
- 不要删除用户原有的菜单和参数，只在用户同意后改。
- 不要保存场景。
