using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.SDK3.Avatars.Components;
using VRC.SDKBase.Editor;

namespace Hazyshore.AvatarBuilder
{
    internal static class AvatarBuildMenu
    {
        const string Title = "Avatar 测试与上传";
        internal const string Root = "VRC 素材库/" + Title + "/";
        internal const string OtherTests = Root + "其他测试方式/";

        [MenuItem(Root + "怎么用", false, 1002)]
        static void ShowHelp()
        {
            EditorUtility.DisplayDialog(Title,
                "先在 Unity 左侧的 Hierarchy（层级）选中场景中的 Avatar。\n\n" +
                "本地试穿（Windows）\n构建后，在 VRChat 的 Avatar 菜单里选 SDK Test Avatars。试穿效果只有你自己能看到。\n\n" +
                "上传到 VRChat\n打开 SDK 发布页。核对角色、封面和可见性后，点击 Build & Publish。",
                "知道了");
        }

        internal static bool TrySelectTarget(bool localTest, out VRCAvatarDescriptor avatar)
        {
            var reason = CheckTarget(Selection.activeGameObject, localTest, out avatar);
            if (reason == null) return true;
            EditorUtility.DisplayDialog(Title, reason, "知道了");
            return false;
        }

        internal static string CheckTarget(GameObject selection, bool localTest, out VRCAvatarDescriptor avatar)
        {
            avatar = selection ? selection.GetComponentInParent<VRCAvatarDescriptor>(true) : null;
            if (!avatar || !avatar.gameObject.scene.isLoaded ||
                StageUtility.GetStageHandle(avatar.gameObject) != StageUtility.GetMainStageHandle())
                return "请在 Unity 左侧的 Hierarchy（层级）选中场景中的 Avatar 或它的子物体，然后再点此菜单。";
            if (!avatar.gameObject.activeInHierarchy)
                return "这个 Avatar 已停用。请在 Inspector（检视面板）顶部启用它，再重试。";
            if (EditorApplication.isPlayingOrWillChangePlaymode)
                return "请先退出 Play 模式，再重试。";
            if (LocalAvatarBuild.IsRunning || EditorApplication.isCompiling || EditorApplication.isUpdating ||
                BuildPipeline.isBuildingPlayer ||
                (VRCSdkControlPanel.window && VRCSdkControlPanel.window.PanelState != SdkPanelState.Idle))
                return "Unity 或 VRChat SDK 正在处理任务。请等当前任务结束，再重试。";
            if (localTest && EditorUserBuildSettings.activeBuildTarget != BuildTarget.StandaloneWindows64)
                return "本地试穿需要 Windows x64。请在 Unity 的 Build Settings（构建设置）切换到该平台，再重试。";
            return null;
        }
    }
}
