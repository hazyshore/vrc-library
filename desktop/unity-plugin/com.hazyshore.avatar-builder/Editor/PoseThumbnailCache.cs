using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using HarmonyLib;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;

namespace Hazyshore.AvatarBuilder
{
    // A session-local snapshot of an explicitly chosen appearance. The ordinary fast build always renders afresh.
    internal static class PoseThumbnailCache
    {
        const long MaxBytes = 64 * 1024 * 1024;
        // Clip revisions include unsaved edits; sub-assets sharing a file retain distinct identities.
        internal readonly struct Key
        {
            internal readonly AnimationClip Clip;
            readonly int revision, width, height;
            readonly Hash128 dependency;
            readonly string camera;
            internal Key(AnimationClip clip, string path, string settings, RenderTexture rt)
            {
                Clip = clip;
                revision = EditorUtility.GetDirtyCount(clip);
                dependency = AssetDatabase.GetAssetDependencyHash(path);
                camera = settings;
                width = rt.width;
                height = rt.height;
            }
        }

        static Dictionary<Key, byte[]> saved, next;
        static HashSet<string> dependencies, posePaths;
        static GameObject source;
        static bool building;
        static long bytes;
        static int hits, renders;

        static PoseThumbnailCache()
        {
            EditorApplication.playModeStateChanged += _ => Forget();
            EditorSceneManager.sceneClosed += s => { if (!building && (!source || source.scene == s)) Forget(); };
            EditorSceneManager.sceneDirtied += s => { if (!building && source && source.scene == s) Forget(); };
            Undo.undoRedoPerformed += Forget;
            Undo.postprocessModifications += changes =>
            {
                if (!building && saved != null)
                {
                    foreach (var change in changes)
                    {
                        var obj = change.currentValue?.target;
                        if (obj == null || obj is AnimationClip) continue;
                        if (obj is GameObject || obj is Component || dependencies.Contains(AssetDatabase.GetAssetPath(obj)))
                        { Forget(); break; }
                    }
                }
                return changes;
            };
        }

        static void Forget()
        {
            saved = null;
            dependencies = null;
            posePaths = null;
            source = null;
        }

        internal static void Imported(string[] paths)
        {
            if (building || saved == null) return;
            foreach (var path in paths)
                if (dependencies.Contains(path) && !posePaths.Contains(path)) { Forget(); return; }
        }

        internal static void Begin(GameObject avatar, bool enabled)
        {
            if (!enabled || source != avatar) Forget();
            building = true;
            hits = renders = 0;
            bytes = 0;
            next = enabled ? new Dictionary<Key, byte[]>() : null;
        }

        internal static void Install(Harmony harmony)
        {
            if (!LocalBuildOptimizations.MatchesSource("bfe334047af23c04eab9cd8cb8706a49",
                "2e0f2aa3f141c3f827524c2336d6575c050f128b78165115525ab31ebf57e954")) return;
            var generator = AccessTools.TypeByName("com.hhotatea.avatar_pose_library.logic.ThumbnailGenerator");
            var camera = AccessTools.TypeByName("com.hhotatea.avatar_pose_library.component.CameraSettings");
            var capture = AccessTools.Method(generator, "Capture", new[] { typeof(AnimationClip), camera });
            harmony.Patch(capture, prefix: new HarmonyMethod(typeof(PoseThumbnailCache), nameof(Read)),
                postfix: new HarmonyMethod(typeof(PoseThumbnailCache), nameof(Store)));
        }

        static bool Read(AnimationClip __0, object __1, RenderTexture ___renderTexture, ref Texture2D __result, out Key __state)
        {
            __state = default;
            if (!__0 || !___renderTexture || next == null) return true;
            var path = AssetDatabase.GetAssetPath(__0);
            if (string.IsNullOrEmpty(path)) { renders++; return true; }
            __state = new Key(__0, path, JsonUtility.ToJson(__1), ___renderTexture);
            if (saved == null || !saved.TryGetValue(__state, out var pixels)) { renders++; return true; }
            __result = new Texture2D(___renderTexture.width, ___renderTexture.height, TextureFormat.RGBA32, false);
            __result.LoadRawTextureData(pixels);
            __result.Apply();
            hits++;
            return false;
        }

        static void Store(Key __state, Texture2D __result)
        {
            if (!__state.Clip || !__result || next == null || next.ContainsKey(__state)) return;
            var length = (long)__result.width * __result.height * 4;
            if (bytes + length > MaxBytes || __result.format != TextureFormat.RGBA32) return;
            if (saved == null || !saved.TryGetValue(__state, out var pixels))
                pixels = __result.GetRawTextureData<byte>().ToArray();
            next.Add(__state, pixels);
            bytes += pixels.Length;
        }

        internal static void Commit(GameObject avatar)
        {
            if (next == null || next.Count == 0 || !avatar || string.IsNullOrEmpty(avatar.scene.path))
            { Forget(); return; }
            // Scanning all dependencies of a large scene is costly. Forget() drops this
            // set whenever the snapshot is invalidated, including after a scene edit.
            if (dependencies == null)
                dependencies = new HashSet<string>(AssetDatabase.GetDependencies(avatar.scene.path, true));
            posePaths = new HashSet<string>(next.Keys.Select(k => AssetDatabase.GetAssetPath(k.Clip))
                .Where(p => Path.GetExtension(p).Equals(".anim", StringComparison.OrdinalIgnoreCase)));
            saved = next;
            source = avatar;
            Debug.Log($"[Avatar 构建] 姿势缩略图复用 {hits} 张，重拍 {renders} 张。");
        }

        internal static void End()
        {
            building = false;
            next = null;
        }
        internal static void Discard() => Forget();
    }

    internal sealed class PoseThumbnailImports : AssetPostprocessor
    {
        static void OnPostprocessAllAssets(string[] imported, string[] deleted, string[] moved, string[] movedFrom)
        {
            PoseThumbnailCache.Imported(imported);
            PoseThumbnailCache.Imported(deleted);
            PoseThumbnailCache.Imported(moved);
            PoseThumbnailCache.Imported(movedFrom);
        }
    }
}
