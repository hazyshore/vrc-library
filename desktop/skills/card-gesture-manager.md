---
name: card-gesture-manager
title: Gesture Manager（Play 模式里测试菜单和手势）
when: 改完要测试开关、表情、手势、动作、PhysBone、Contact
kind: card
packages: vrchat.blackstartx.gesture-manager
---
## 是什么
BlackStartx 做的测试工具：在 Unity 的 Play 模式里模拟 VRChat 的手势、表情菜单（轮盘）、移动和各种状态，不用上传就能测。

## 怎么用（讲给用户）
1. 菜单 Tools → Gesture Manager Emulator，会在场景里放一个 GestureManager。
2. 进 Play 模式，在 Hierarchy 选中 GestureManager：上面的按钮测左右手手势，下面的轮盘就是表情菜单，可以点开关、调滑条。
3. 轮盘里还能测走跑蹲趴、AFK、坐下、T-Pose、追踪点数、VR 模式等；灰掉的按钮是模型没用到的参数。
4. Tools 页：「Scene Camera」让游戏画面跟着 Scene 视角，方便看 PhysBone；「Clickable Contacts」能用鼠标点触发 Contact。
5. Debug 页能看参数值、各层权重和当前状态；双击某个动画层可以在 Animator 窗口里看实时流转，查「开关不生效」很好用。

## 配合
- AI 改完开关、动画、PhysBone 后，请用户用它测一遍，再说结果。
- MA、VRCFury 的东西在进 Play 时生成，所以要在 Play 模式里测。
