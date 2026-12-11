using System;
using UnityEditor;
using UnityEngine;
using UnityEngine.UIElements;
using VRC.SDK3A.Editor;
using VRC.SDKBase.Editor;

namespace Hazyshore.AvatarBuilder
{
    internal static class PublishAvatarBuild
    {
        const string PublishChoice = "Build & Publish Your Avatar Online";
        static GameObject target;
        static VRCSdkControlPanel panel;
        static IVRCSdkAvatarBuilderApi builder;
        static IDisposable optimization;
        static bool requestedTab, requestedAvatar, waitingForLogin, publishing;
        static double deadline, nextCheck;

        [MenuItem(AvatarBuildMenu.Root + "上传到 VRChat...", false, 1001)]
        static void Prepare()
        {
            if (!AvatarBuildMenu.TrySelectTarget(false, out var avatar)) return;
            Release();
            target = avatar.gameObject;
            panel = VRCSdkControlPanel.window;
            if (panel) panel.Focus();
            else if (!EditorApplication.ExecuteMenuItem("VRChat SDK/Show Control Panel"))
            {
                Fail("无法打开 VRChat SDK 控制面板。");
                return;
            }
            deadline = EditorApplication.timeSinceStartup + 60;
            EditorApplication.update += ConfigurePanel;
            VRCSdkControlPanel.OnSdkPanelDisable += PanelClosed;
            AssemblyReloadEvents.beforeAssemblyReload += Release;
            EditorApplication.quitting += Release;
        }

        static void ConfigurePanel()
        {
            try
            {
                if (!target || !target.activeInHierarchy || EditorApplication.isPlayingOrWillChangePlaymode)
                { Release(); return; }
                var now = EditorApplication.timeSinceStartup;
                if (now < nextCheck) return;
                nextCheck = now + .1;
                panel = VRCSdkControlPanel.window;
                if (panel && panel.PanelState != SdkPanelState.Idle) { Release(); return; }
                var root = panel ? panel.rootVisualElement : null;
                var tab = root?.Q<Button>("tab-builder");
                if (tab != null && !tab.enabledInHierarchy)
                {
                    if (!waitingForLogin)
                        panel.ShowNotification(new GUIContent("请先在 VRChat SDK 内登录，再核对发布信息。"));
                    waitingForLogin = true;
                    deadline = now + 60;
                    return;
                }
                if (now > deadline)
                { Fail("SDK 发布界面未就绪。请检查 Builder 页后重试。"); return; }
                if (tab == null) return;
                if (!tab.ClassListContains("active"))
                {
                    if (requestedTab) return;
                    requestedTab = true;
                    using (var e = NavigationSubmitEvent.GetPooled()) { e.target = tab; tab.SendEvent(e); }
                    return;
                }
                var modes = root.Q<PopupField<string>>("build-type-dropdown");
                if (modes == null || !modes.enabledInHierarchy ||
                    !VRCSdkControlPanel.TryGetBuilder<IVRCSdkAvatarBuilderApi>(out var sdk)) return;
                if (!modes.choices.Contains(PublishChoice))
                { Fail("当前 SDK 的构建类型列表中没有在线发布选项。"); return; }
                if (sdk.SelectedAvatar != target)
                {
                    if (!sdk.SelectedAvatar) return;
                    if (!requestedAvatar) { requestedAvatar = true; sdk.SelectAvatar(target); }
                    return;
                }
                modes.value = PublishChoice;
                if (modes.value != PublishChoice || sdk.SelectedAvatar != target)
                { Fail("SDK 发布目标未确认。"); return; }
                EditorApplication.update -= ConfigurePanel;
                builder = sdk;
                builder.OnSdkBuildStart += BuildStarted;
                builder.OnSdkBuildFinish += BuildFinished;
                builder.OnSdkBuildError += Ended;
                builder.OnSdkUploadSuccess += Uploaded;
                builder.OnSdkUploadError += Ended;
                builder.OnSdkUploadFinish += Ended;
                Debug.Log($"[Avatar 构建] 已选择 {target.name}。请在 SDK 核对账号、目标、名称、缩略图及可见性，再确认 Build & Publish。", target);
            }
            catch (Exception e) { Fail("准备 SDK 发布界面失败：" + e.Message); }
        }

        static void BuildStarted(object sender, object builtAvatar)
        {
            if (publishing || !target || !(builtAvatar is GameObject go) || go != target ||
                VRC_SdkBuilder.ActiveBuildType != VRC_SdkBuilder.BuildType.Publish ||
                EditorUserBuildSettings.activeBuildTarget != BuildTarget.StandaloneWindows64)
            { Release(); return; }
            publishing = true;
            optimization = LocalBuildOptimizations.Install(false);
            Debug.Log("[Avatar 构建] SDK 发布构建已开始：" + target.name);
        }

        static void BuildFinished(object sender, string _) => StopOptimization();
        static void Uploaded(object sender, string id)
        {
            var notify = publishing && target;
            var avatar = target;
            Release();
            if (!notify) return;
            Debug.Log($"[Avatar 构建] SDK 已确认上传成功：{avatar.name} ({id})", avatar);
            EditorApplication.Beep();
        }
        static void StopOptimization()
        {
            optimization?.Dispose();
            optimization = null;
        }

        static void Ended(object sender, string message) => Release();
        static void PanelClosed(object sender, EventArgs e) => Release();
        static void Fail(string reason) { Release(); Debug.LogWarning("[Avatar 构建] " + reason); }
        static void Release()
        {
            EditorApplication.update -= ConfigurePanel;
            VRCSdkControlPanel.OnSdkPanelDisable -= PanelClosed;
            AssemblyReloadEvents.beforeAssemblyReload -= Release;
            EditorApplication.quitting -= Release;
            if (builder != null)
            {
                builder.OnSdkBuildStart -= BuildStarted;
                builder.OnSdkBuildFinish -= BuildFinished;
                builder.OnSdkBuildError -= Ended;
                builder.OnSdkUploadSuccess -= Uploaded;
                builder.OnSdkUploadError -= Ended;
                builder.OnSdkUploadFinish -= Ended;
            }
            builder = null;
            target = null;
            panel = null;
            requestedTab = requestedAvatar = waitingForLogin = publishing = false;
            nextCheck = 0;
            StopOptimization();
        }
    }
}
