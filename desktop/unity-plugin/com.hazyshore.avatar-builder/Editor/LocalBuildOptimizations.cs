using System;
using System.Collections.Generic;
using System.IO;
using System.Reflection;
using System.Reflection.Emit;
using System.Security.Cryptography;
using System.Text;
using HarmonyLib;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.AvatarBuilder
{
    internal sealed class LocalBuildOptimizations : IDisposable
    {
        const string Owner = "com.hazyshore.avatar-builder.local";
        const string FuwaGuid = "d82983fa31c4f2a4ea094120c11297f6";
        const string FuwaSourceHash = "86ec82c5cc114ea328e02eec0875ea198fc9e43da4131bd265558247da53ffb6";
        readonly Harmony harmony = new Harmony(Owner);
        static readonly List<EditorCurveBinding> bindings = new List<EditorCurveBinding>();
        static readonly List<AnimationCurve> curves = new List<AnimationCurve>();
        static AnimationClip pending;

        internal static LocalBuildOptimizations Install(bool fixedAppearance)
        {
            var scope = new LocalBuildOptimizations();
            try
            {
                scope.InstallFuwa();
                AnimatorTransitions.Install(scope.harmony);
                PoseIconStorage.Install(scope.harmony);
                if (fixedAppearance) PoseThumbnailCache.Install(scope.harmony);
            }
            catch (Exception ex)
            {
                scope.Dispose();
                Debug.LogWarning("[Avatar 构建] 快速处理未能启用，本次使用 SDK 标准流程。" + ex.Message);
            }
            return scope;
        }

        static HarmonyMethod Hook(string name) => new HarmonyMethod(typeof(LocalBuildOptimizations), name);

        internal static bool MatchesSource(string guid, string hash)
        {
            // These adapters target specific editor method bodies; leave other revisions alone.
            var path = AssetDatabase.GUIDToAssetPath(guid);
            if (!File.Exists(path)) return false;
            using (var sha = SHA256.Create())
            {
                var bytes = Encoding.UTF8.GetBytes(File.ReadAllText(path).Replace("\r\n", "\n"));
                return BitConverter.ToString(sha.ComputeHash(bytes)).Replace("-", "").ToLowerInvariant() == hash;
            }
        }

        void InstallFuwa()
        {
            if (!MatchesSource(FuwaGuid, FuwaSourceHash)) return;
            var processor = AccessTools.TypeByName("FUKA.FuwaShadow.FuwaShadowAutoSetupProcessor");
            foreach (var name in new[] { "CreateConstantClip", "CreateLightIdClip" })
                harmony.Patch(AccessTools.Method(processor, name), transpiler: Hook(nameof(BatchCurveWrites)));
            Debug.Log("[Avatar 构建] 已启用 Fuwa Shadow 动画曲线批量写入。");
        }

        static IEnumerable<CodeInstruction> BatchCurveWrites(IEnumerable<CodeInstruction> source)
        {
            var setCurve = AccessTools.Method(typeof(AnimationUtility), nameof(AnimationUtility.SetEditorCurve),
                new[] { typeof(AnimationClip), typeof(EditorCurveBinding), typeof(AnimationCurve) });
            var setDirty = AccessTools.Method(typeof(EditorUtility), nameof(EditorUtility.SetDirty), new[] { typeof(UnityEngine.Object) });
            foreach (var instruction in source)
            {
                if (instruction.Calls(setCurve))
                    instruction.operand = AccessTools.Method(typeof(LocalBuildOptimizations), nameof(AddCurve));
                // Flush before the saver observes the clip. SetDirty also covers a null saver.
                if (instruction.operand is MethodInfo method && (method.Name == "SaveAsset" || method == setDirty))
                {
                    var flush = new CodeInstruction(OpCodes.Call, AccessTools.Method(typeof(LocalBuildOptimizations), nameof(Flush)));
                    flush.labels.AddRange(instruction.labels);
                    instruction.labels.Clear();
                    yield return flush;
                }
                yield return instruction;
            }
        }

        static void AddCurve(AnimationClip clip, EditorCurveBinding binding, AnimationCurve value)
        {
            if (pending && pending != clip) Flush();
            pending = clip;
            bindings.Add(binding);
            curves.Add(value);
        }

        static void Flush()
        {
            if (!pending) return;
            try { AnimationUtility.SetEditorCurves(pending, bindings.ToArray(), curves.ToArray()); }
            finally { Clear(); }
        }

        static void Clear()
        {
            pending = null;
            bindings.Clear();
            curves.Clear();
        }

        public void Dispose()
        {
            try { harmony.UnpatchAll(Owner); }
            finally { Clear(); PoseIconStorage.Clear(); }
        }
    }
}
