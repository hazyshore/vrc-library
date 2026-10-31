using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    // native instance ID 在脚本重载时保持不变；会话索引保留移动 / Save As 前的稳定标识。
    [InitializeOnLoad]
    internal static class WorkspaceObjectIdentity
    {
        sealed class Entry { internal WeakReference<GameObject> target; internal string origin; }
        [Serializable] sealed class PlayEntry { public string scene, path, names, key; }
        [Serializable] sealed class PlayMap { public List<PlayEntry> entries = new List<PlayEntry>(); }
        static readonly Dictionary<int,Entry> entries = new Dictionary<int,Entry>();
        static PlayMap play;
        const string Prefix = "vrclib.workspace.objectOrigin.";
        static WorkspaceObjectIdentity()
        {
            EditorSceneManager.sceneSaved += Promote;
            PrefabStage.prefabSaved += root => Promote(root.scene);
            EditorApplication.playModeStateChanged += state =>
            {
                if (state == PlayModeStateChange.ExitingEditMode) CapturePlay();
                if (state == PlayModeStateChange.EnteredEditMode) { play = null; entries.Clear(); }
            };
            ObjectChangeEvents.changesPublished += Changed;
        }
        static void Changed(ref ObjectChangeEventStream stream)
        {
            for (int i = 0; i < stream.length; i++) if (stream.GetEventType(i) == ObjectChangeKind.DestroyGameObjectHierarchy)
            {
                stream.GetDestroyGameObjectHierarchyEvent(i,out var data);
                // 跨场景移动也会报告旧场景的销毁事件，但 native 物体仍然存在。
                if (EditorUtility.InstanceIDToObject(data.instanceId) is GameObject alive && alive) continue;
                entries.Remove(data.instanceId); SessionState.EraseString(Prefix + data.instanceId);
            }
        }
        internal static string Origin(GameObject go, string current)
        {
            if (!go || EditorUtility.IsPersistent(go)) return current;
            int id = go.GetInstanceID();
            if (entries.TryGetValue(id,out var known) && known.target.TryGetTarget(out var target) && target == go) return known.origin;
            var old = SessionState.GetString(Prefix + id,"");
            if (string.IsNullOrEmpty(old)) old = current;
            entries[id] = new Entry { target = new WeakReference<GameObject>(go), origin = old }; SessionState.SetString(Prefix + id,old); return old;
        }
        internal static void Updated(GameObject go, string current)
        {
            if (!go || EditorUtility.IsPersistent(go)) return;
            entries[go.GetInstanceID()] = new Entry { target = new WeakReference<GameObject>(go), origin = current }; SessionState.SetString(Prefix + go.GetInstanceID(),current);
        }
        static void Promote(Scene scene)
        {
            if (!scene.IsValid() || EditorApplication.isPlayingOrWillChangePlaymode) return;
            var data = WorkspaceAppearanceData.instance; bool changed = false;
            foreach (var go in scene.GetRootGameObjects().SelectMany(r => r.GetComponentsInChildren<Transform>(true)).Select(t => t.gameObject))
            {
                string current = WorkspaceAppearanceStore.ObjectKey(go), origin = Origin(go,current);
                if (current == origin || current.StartsWith("session:")) continue;
                var mark = data.objectMarks.FirstOrDefault(m => m.key == origin);
                if (mark == null && data.hierarchyInScenes && GlobalObjectId.TryParse(origin,out var oldId))
                {
                    var previous = WorkspaceTeamStorage.SceneData(SceneManager.GetSceneByPath(AssetDatabase.GUIDToAssetPath(oldId.assetGUID.ToString())));
                    if (previous) mark = previous.Find(origin);
                }
                if (mark != null && data.objectMarks.All(m => m.key != current))
                {
                    if (!changed) data.Changed("保存物体外观标识"); var copy = mark.Copy(); copy.key = current; data.objectMarks.Add(copy); changed = true;
                }
                Updated(go,current);
            }
            if (changed) data.Persist(); else WorkspaceAppearance.Refresh();
        }
        internal static string PlayKey(GameObject go)
        {
            if (!EditorApplication.isPlaying || !go || !go.scene.IsValid()) return null;
            if (play == null) { try { play = JsonUtility.FromJson<PlayMap>(SessionState.GetString("vrclib.workspace.playMap","")); } catch { } play = play ?? new PlayMap(); }
            string guid = AssetDatabase.AssetPathToGUID(go.scene.path), path = HierarchyPath(go.transform);
            var exact = play.entries.FirstOrDefault(e => e.scene == guid && e.path == path); if (exact != null) return exact.key;
            var names = Names(go.transform); var candidates = play.entries.Where(e => e.names == names || (!string.IsNullOrEmpty(e.names) && e.names.EndsWith("/" + names,StringComparison.Ordinal))).ToArray();
            return candidates.Length == 1 ? candidates[0].key : null;
        }
        static string HierarchyPath(Transform t)
        {
            var parts = new List<string>(); for (; t; t = t.parent) parts.Add(t.GetSiblingIndex() + ":" + t.name.Replace("/","∕")); parts.Reverse(); return string.Join("/",parts);
        }
        static string Names(Transform t)
        {
            var names = new List<string>(); for (; t; t = t.parent) names.Add(t.name.Replace("(Clone)","").Trim().Replace("/","∕")); names.Reverse(); return string.Join("/",names);
        }
        internal static void CapturePlay()
        {
            play = new PlayMap();
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i); if (!scene.isLoaded) continue; string guid = AssetDatabase.AssetPathToGUID(scene.path);
                foreach (var go in scene.GetRootGameObjects().SelectMany(r => r.GetComponentsInChildren<Transform>(true)).Select(t => t.gameObject))
                    play.entries.Add(new PlayEntry { scene = guid, path = HierarchyPath(go.transform), names = Names(go.transform), key = WorkspaceAppearanceStore.ObjectKey(go) });
            }
            SessionState.SetString("vrclib.workspace.playMap",JsonUtility.ToJson(play));
        }
    }
}
