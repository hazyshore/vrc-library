using System.Collections.Generic;
using System.Reflection.Emit;
using HarmonyLib;
using UnityEngine;

namespace Hazyshore.AvatarBuilder
{
    internal static class PoseIconStorage
    {
        static readonly HashSet<Texture2D> icons = new HashSet<Texture2D>();
        static int packed;

        internal static void Install(Harmony harmony)
        {
            if (!LocalBuildOptimizations.MatchesSource("c1095b05ff5545b6b19f8f08e783eb6b",
                "b4c4f302545e1358c7dca872647213d49cd9dc0030424ca9c0b703a29c4d4100") ||
                !LocalBuildOptimizations.MatchesSource("bfe334047af23c04eab9cd8cb8706a49",
                "2e0f2aa3f141c3f827524c2336d6575c050f128b78165115525ab31ebf57e954")) return;
            var generator = AccessTools.TypeByName("com.hhotatea.avatar_pose_library.logic.ThumbnailGenerator");
            var settings = AccessTools.TypeByName("com.hhotatea.avatar_pose_library.component.CameraSettings");
            var capture = AccessTools.Method(generator, "Capture", new[] { typeof(AnimationClip), settings });
            harmony.Patch(capture, postfix: new HarmonyMethod(typeof(PoseIconStorage), nameof(Remember)));
            var saver = AccessTools.TypeByName("nadena.dev.ndmf.AssetSaver");
            harmony.Patch(AccessTools.Method(saver, "SaveAsset"), transpiler: new HarmonyMethod(typeof(PoseIconStorage), nameof(ShareContainer)));
        }

        static void Remember(Texture2D __result)
        {
            if (__result && __result.width <= 128 && __result.height <= 128 &&
                __result.format == TextureFormat.RGBA32 && __result.mipmapCount == 1) icons.Add(__result);
        }

        static IEnumerable<CodeInstruction> ShareContainer(IEnumerable<CodeInstruction> code)
        {
            foreach (var instruction in code)
            {
                if (instruction.opcode == OpCodes.Isinst && Equals(instruction.operand, typeof(Texture)))
                {
                    instruction.opcode = OpCodes.Call;
                    instruction.operand = AccessTools.Method(typeof(PoseIconStorage), nameof(SeparateTexture));
                }
                yield return instruction;
            }
        }

        // NDMF still serializes every icon as a distinct sub-asset and tracks its references.
        static Texture SeparateTexture(Object asset)
        {
            if (asset is Texture2D icon && icons.Remove(icon)) { packed++; return null; }
            return asset as Texture;
        }

        internal static void Clear()
        {
            if (packed > 0) Debug.Log($"[Avatar 构建] {packed} 张小图已写入 NDMF 共用的临时资产文件。");
            packed = 0;
            icons.Clear();
        }
    }
}
