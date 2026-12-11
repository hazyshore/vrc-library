using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Threading.Tasks;
using UnityEditor;
using UnityEngine;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3A.Editor;
using VRC.SDKBase.Editor;
using Debug = UnityEngine.Debug;

namespace Hazyshore.AvatarBuilder
{
    public static class LocalAvatarBuild
    {
        static bool running;
        internal static bool IsRunning => running;

        [MenuItem(AvatarBuildMenu.Root + "本地试穿（Windows）", false, 1000)]
        static void RunFast() => RunSelection(true);
        [MenuItem(AvatarBuildMenu.OtherTests + "用原版 SDK 测试", false, 1041)]
        static void RunStandard() => RunSelection(false);
        [MenuItem(AvatarBuildMenu.OtherTests + "只改姿势时测试（复用图标）", false, 1040)]
        static void RunPoses() => RunSelection(true, true);

        static async void RunSelection(bool fast, bool fixedAppearance = false)
        {
            if (!AvatarBuildMenu.TrySelectTarget(true, out var avatar)) return;
            try { await BuildAvatar(avatar, fast, fixedAppearance); }
            catch (Exception e) { Debug.LogError("[Avatar 构建] " + e.Message); }
        }

        public static Task<string> BuildLocalAsync(GameObject selection, bool fast) => Build(selection, fast, false);
        public static Task<string> BuildPoseIterationAsync(GameObject selection) => Build(selection, true, true);

        static Task<string> Build(GameObject selection, bool fast, bool fixedAppearance)
        {
            var reason = AvatarBuildMenu.CheckTarget(selection, true, out var avatar);
            if (reason != null) return Task.FromException<string>(new InvalidOperationException(reason));
            return BuildAvatar(avatar, fast, fixedAppearance);
        }

        static async Task<string> BuildAvatar(VRCAvatarDescriptor avatar, bool fast, bool fixedAppearance)
        {
            var panel = VRCSdkControlPanel.window ? VRCSdkControlPanel.window : EditorWindow.GetWindow<VRCSdkControlPanel>();
            if (panel.PanelState != SdkPanelState.Idle || !VRCSdkControlPanel.TryGetBuilder<IVRCSdkAvatarBuilderApi>(out var sdk))
                throw new InvalidOperationException("请确认 VRChat SDK 的 Avatar Builder 已就绪并处于空闲状态。");

            running = true;
            var clock = Stopwatch.StartNew();
            var times = new List<string>();
            long previous = 0;
            string stage = "准备", path = null;
            int progress = Progress.Start("本地构建 " + avatar.name, stage);
            void Record(object sender, string next)
            {
                var now = clock.ElapsedMilliseconds;
                times.Add($"{stage} {(now - previous) / 1000.0:F2}s");
                previous = now;
                stage = next;
                Progress.Report(progress, -1, next);
            }
            void Success(object sender, string result)
            {
                path = result;
                Record(sender, "SDK 成功事件后");
            }
            void Finish(object sender, string _) => Record(sender, "SDK 结束事件后");
            var priorType = VRC_SdkBuilder.ActiveBuildType;
            sdk.OnSdkBuildProgress += Record;
            sdk.OnSdkBuildSuccess += Success;
            sdk.OnSdkBuildFinish += Finish;
            try
            {
                PoseThumbnailCache.Begin(avatar.gameObject, fixedAppearance);
                using (fast ? LocalBuildOptimizations.Install(fixedAppearance) : null)
                    await sdk.BuildAndTest(avatar.gameObject);
                if (string.IsNullOrEmpty(path) || !System.IO.File.Exists(path))
                    throw new InvalidOperationException("SDK 没有返回可读取的本地测试文件。");
                PoseThumbnailCache.Commit(avatar.gameObject);
                Record(null, "完成");
                Debug.Log($"[Avatar 构建] {avatar.name} · {clock.Elapsed.TotalSeconds:F2}s\n{string.Join("\n", times)}\n{path}", avatar);
                Progress.Finish(progress);
                return path;
            }
            catch
            {
                PoseThumbnailCache.Discard();
                Progress.Finish(progress, Progress.Status.Failed);
                throw;
            }
            finally
            {
                sdk.OnSdkBuildProgress -= Record;
                sdk.OnSdkBuildSuccess -= Success;
                sdk.OnSdkBuildFinish -= Finish;
                if (VRC_SdkBuilder.ActiveBuildType == VRC_SdkBuilder.BuildType.Test)
                    VRC_SdkBuilder.ActiveBuildType = priorType;
                running = false;
                PoseThumbnailCache.End();
            }
        }
    }
}
