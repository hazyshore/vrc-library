---
name: fix-errors
title: 排查和修复报错
when: 用户说报错、红字、编译不过、打不开、SDK 面板不能上传、进不了 Play
---
## 顺序
1. 先看编译错误：read_compile_errors（连不上 Unity 也能用），再 read_console。编译错误不解决，别的报错都不可信，也别的工具都用不了。
2. 只看第一个报错和它的文件位置，后面一大串常常是它引起的。
3. 每改一处就 refresh_unity，再读一次 Console 确认，不要一次改很多处。
4. 编译没问题、但模型显示不对或不能上传时：vrc_avatar check 一次查出丢失的脚本、粉材质、丢骨骼、参数超 256 位、动画路径断了这些。

## 常见原因和做法
- 同一个插件有两份（Assets 里放了一份旧版，Packages 里又装了一份新版）：报 duplicate、already defines、ambiguous。告诉用户哪两份重复了，建议删掉 Assets 里旧的那份（删除要用户确认，或请用户自己删）。
- 缺包：报 namespace 'VRC' / 'nadena' / 'lilToon' could not be found。用 read_packages 看装了什么，请用户在桌面版「Unity 工程 → 管理」里装缺的包；不要改用户脚本去绕过。
- SDK 版本太旧或太新：VRChat SDK Base 和 Avatars 两个包版本要一样，不一样就请用户在「管理」里升到同一版本。
- 脚本小错误（拼写、少分号、旧 API）：read_file 看上下文，用 edit_script 改（会自动备份），改完 refresh_unity。
- Missing Script（物体上的脚本丢了）：通常是插件没装或被删了，不是代码问题。查是哪个物体、原来大概是什么组件，告诉用户装回对应插件。
- 模型停在奇怪的姿势（不是 T-Pose / A-Pose，手臂弯着、腿蹲着）：通常是预览动画、Gesture Manager 留下的。先 vrc_avatar fix_pose 带 dry_run: true 看差多少，再 fix_pose 恢复（可以 Ctrl+Z）；用户也可以自己点 Unity 菜单「VRC 素材库 → 修复 T-Pose」。
- 着色器粉红（材质变成纯粉色）：着色器没装或编译失败。看材质用的着色器名（get_material_info），lilToon / Poiyomi 没装就请用户装。

## 不要做的
- 不要删除用户的文件、不要大段注释掉别人插件的代码来「消掉」报错。
- 改第三方插件（Packages 里的）的代码要先说明原因、问用户。
- 不要保存场景。
