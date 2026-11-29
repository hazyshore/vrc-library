// Project / Hierarchy 增强的独立数据；不向场景挂组件，不引用第三方插件。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] public sealed class WorkspaceMark
    {
        public string key, icon = "";
        public Color color = Color.clear;
        public bool recursive;
        public bool iconRecursive, colorRecursive;
        public int colorIndex;
        internal bool colorInherited, iconInherited;
        internal int colorDepth;
        public WorkspaceMark Copy() => new WorkspaceMark { key = key, icon = icon, color = color, recursive = recursive, iconRecursive = iconRecursive, colorRecursive = colorRecursive, colorIndex = colorIndex };
        internal bool HasColor => colorIndex > 0 || color.a > 0;
    }

    [Serializable] internal sealed class WorkspaceBookmark
    {
        public string key, label, scene;
        public bool hierarchy;
    }

    [FilePath("ProjectSettings/VrcLibraryWorkspace.asset", FilePathAttribute.Location.ProjectFolder)]
    internal sealed class WorkspaceAppearanceData : ScriptableSingleton<WorkspaceAppearanceData>
    {
        public bool folders = true, hierarchy = true, automaticIcons = true, lines = true, zebra = true;
        public bool backgrounds = true, contentMap = true, componentMap = true, activeToggle = true;
        public bool navigation = true, shortcuts = true, twoLineNames, minimal;
        public List<WorkspaceMark> folderMarks = new List<WorkspaceMark>(), objectMarks = new List<WorkspaceMark>();
        public List<WorkspaceBookmark> bookmarks = new List<WorkspaceBookmark>();
        public List<string> bookmarkedScenes = new List<string>();
        public WorkspacePaletteDefinition folderPalette, hierarchyPalette;
        public WorkspaceFeatureOptions folderOptions, hierarchyOptions;
        public bool foldersInMeta, hierarchyInScenes;
        public int optionsVersion;
        internal WorkspacePaletteDefinition Palette(bool h)
        {
            if (h) { if (hierarchyPalette == null || hierarchyPalette.schemaVersion == 0 && hierarchyPalette.colors.Count == 0 && hierarchyPalette.rows.Count == 0) hierarchyPalette = WorkspacePaletteDefinition.Defaults(true); hierarchyPalette.hierarchy = true; hierarchyPalette.schemaVersion = 1; return hierarchyPalette; }
            if (folderPalette == null || folderPalette.schemaVersion == 0 && folderPalette.colors.Count == 0 && folderPalette.rows.Count == 0) folderPalette = WorkspacePaletteDefinition.Defaults(false);
            folderPalette.schemaVersion = 1; folderPalette.hierarchy = false; return folderPalette;
        }
        internal WorkspaceFeatureOptions Options(bool h)
        {
            if (optionsVersion == 0) { folderOptions = LegacyOptions(false); hierarchyOptions = LegacyOptions(true); optionsVersion = 1; }
            if (h) return hierarchyOptions ?? (hierarchyOptions = LegacyOptions(true));
            return folderOptions ?? (folderOptions = LegacyOptions(false));
        }
        WorkspaceFeatureOptions LegacyOptions(bool h) => new WorkspaceFeatureOptions { navigation = navigation, twoLineNames = twoLineNames, automaticIcons = automaticIcons, lines = lines, zebra = zebra, backgrounds = backgrounds, minimal = minimal, activation = activeToggle, minimap = h ? componentMap : contentMap };
        internal void Persist() { Save(true); WorkspaceAppearance.Refresh(); }
        internal void Changed(string name) => Undo.RecordObject(this, name);
    }

    internal static class WorkspaceAppearanceStore
    {
        internal static readonly string[] Icons = { "", "Folder Icon", "Prefab Icon", "Material Icon", "Texture Icon", "Mesh Icon", "AnimationClip Icon", "AnimatorController Icon", "AudioClip Icon", "SceneAsset Icon", "ScriptableObject Icon", "Camera Icon", "Light Icon", "Favorite Icon", "GameObject Icon", "cs Script Icon" };
        internal static readonly string[] IconLabels = { "默认", "文件夹", "预制体", "材质", "贴图", "网格", "动画", "控制器", "音频", "场景", "配置", "相机", "灯光", "收藏", "物体", "脚本" };
        internal static readonly Color[] Colors = { Color.clear, new Color(.95f,.39f,.35f), new Color(1,.65f,.29f), new Color(.94f,.82f,.36f), new Color(.42f,.76f,.46f), new Color(.27f,.75f,.77f), new Color(.39f,.61f,.94f), new Color(.68f,.49f,.89f), new Color(.9f,.49f,.72f) };
        static string Session
        {
            get
            {
                var key = SessionState.GetString("vrclib.workspace.session", "");
                if (key.Length == 0) { key = Guid.NewGuid().ToString("N"); SessionState.SetString("vrclib.workspace.session", key); }
                return key;
            }
        }
        static WorkspaceAppearanceStore()
        {
            EditorSceneManager.sceneSaved += scene =>
            {
                var data = WorkspaceAppearanceData.instance; bool changed = false;
                foreach (var mark in data.objectMarks.Where(m => m.key.StartsWith("session:" + Session + ":")).ToArray())
                {
                    var go = ResolveObject(mark.key);
                    if (!go || go.scene != scene) continue;
                    var stable = ObjectKey(go);
                    if (!stable.StartsWith("session:")) { if (!changed) data.Changed("保存物体外观标识"); mark.key = stable; changed = true; }
                }
                if (changed) data.Persist();
                WorkspaceAppearance.Refresh();
            };
            var stale = WorkspaceAppearanceData.instance.objectMarks.RemoveAll(m => m.key.StartsWith("session:") && !m.key.StartsWith("session:" + Session + ":"));
            if (stale > 0) WorkspaceAppearanceData.instance.Persist();
        }
        internal static string ObjectKey(GameObject go)
        {
            if (!go || (!EditorUtility.IsPersistent(go) && !go.scene.IsValid())) return "";
            var play = WorkspaceObjectIdentity.PlayKey(go); if (!string.IsNullOrEmpty(play)) return play;
            var id = GlobalObjectId.GetGlobalObjectIdSlow(go);
            if (EditorUtility.IsPersistent(go)) return id.targetObjectId == 0 ? "" : id.ToString();
            var stage = PrefabStageUtility.GetPrefabStage(go);
            if (stage != null && id.targetObjectId != 0)
            {
                ulong local = (id.targetObjectId ^ id.targetPrefabId) & 0x7fffffffffffffffUL;
                return "GlobalObjectId_V1-1-" + AssetDatabase.AssetPathToGUID(stage.assetPath) + "-" + local + "-0";
            }
            return string.IsNullOrEmpty(go.scene.path) || id.targetObjectId == 0 ? "session:" + Session + ":" + go.GetInstanceID() : id.ToString();
        }
        internal static GameObject ResolveObject(string key)
        {
            if (string.IsNullOrEmpty(key)) return null;
            if (key.StartsWith("session:" + Session + ":") && int.TryParse(key.Substring(key.LastIndexOf(':') + 1), out var instanceId)) return EditorUtility.InstanceIDToObject(instanceId) as GameObject;
            if (!GlobalObjectId.TryParse(key,out var id)) return null;
            var result = GlobalObjectId.GlobalObjectIdentifierToObjectSlow(id) as GameObject;
            if (!result && id.identifierType == 1)
            { AssetDatabase.LoadMainAssetAtPath(AssetDatabase.GUIDToAssetPath(id.assetGUID.ToString())); result = GlobalObjectId.GlobalObjectIdentifierToObjectSlow(id) as GameObject; }
            return result;
        }
        internal static WorkspaceMark OwnFolder(string guid)
        {
            if (WorkspacePaletteSession.TryGet(false,guid,out var preview)) return preview;
            var data = WorkspaceAppearanceData.instance;
            return (data.foldersInMeta ? WorkspaceTeamStorage.ReadFolder(guid) : null) ?? data.folderMarks.FirstOrDefault(x => x.key == guid);
        }
        internal static WorkspaceMark Folder(string path)
        {
            var result = new WorkspaceMark(); bool own = true, found = false; int depth = 0;
            for (var p = path; !string.IsNullOrEmpty(p); p = Parent(p))
            {
                var mark = OwnFolder(AssetDatabase.AssetPathToGUID(p));
                if (mark != null) Merge(result, mark, own, ref found,depth);
                own = false; depth++;
            }
            Merge(result,WorkspaceRules.Folder(AssetDatabase.AssetPathToGUID(path)),true,ref found);
            if (found) ResolveColor(result, false);
            return found ? result : null;
        }
        internal static string Parent(string path)
        {
            if (string.IsNullOrEmpty(path)) return null; path = path.Replace('\\','/'); int slash = path.LastIndexOf('/'); return slash > 0 ? path.Substring(0,slash) : null;
        }
        internal static WorkspaceMark OwnObject(GameObject go)
        {
            var key = ObjectKey(go);
            var origin = WorkspaceObjectIdentity.Origin(go,key);
            if (WorkspacePaletteSession.TryGet(true, key, out var preview)) return preview;
            if (WorkspaceAppearanceData.instance.hierarchyInScenes)
            {
                var component = WorkspaceTeamStorage.SceneData(go.scene);
                var mark = component ? component.Find(key) : null;
                if (mark == null && origin != key && GlobalObjectId.TryParse(origin,out var previousId))
                {
                    var previousScene = UnityEngine.SceneManagement.SceneManager.GetSceneByPath(AssetDatabase.GUIDToAssetPath(previousId.assetGUID.ToString()));
                    var previous = WorkspaceTeamStorage.SceneData(previousScene); if (previous) mark = previous.Find(origin);
                }
                if (mark != null) return mark;
            }
            var records = WorkspaceAppearanceData.instance.objectMarks;
            var own = key.Length > 0 ? records.FirstOrDefault(x => x.key == key) ?? records.FirstOrDefault(x => x.key == origin) : null;
            return own;
        }
        internal static WorkspaceMark Object(GameObject go)
        {
            var result = new WorkspaceMark(); bool own = true, found = false; int depth = 0;
            for (var t = go.transform; t; t = t.parent)
            {
                var mark = OwnObject(t.gameObject);
                if (mark != null) Merge(result, mark, own, ref found,depth);
                var source = PrefabUtility.GetCorrespondingObjectFromSource(t.gameObject);
                if (source && source != t.gameObject)
                {
                    var inherited = Object(source); if (inherited != null) Merge(result,inherited,own,ref found,depth);
                }
                own = false; depth++;
            }
            Merge(result,WorkspaceRules.Object(go),true,ref found);
            if (found) ResolveColor(result, true);
            return found ? result : null;
        }
        static void Merge(WorkspaceMark result, WorkspaceMark mark, bool own, ref bool found, int depth = 0)
        {
            if (string.IsNullOrEmpty(result.icon) && !string.IsNullOrEmpty(mark.icon) && (own || mark.recursive || mark.iconRecursive))
            { result.icon = mark.icon; result.iconRecursive = mark.recursive || mark.iconRecursive; result.iconInherited = !own; found = true; }
            if (!result.HasColor && mark.HasColor && (own || mark.recursive || mark.colorRecursive))
            { result.color = mark.color; result.colorIndex = mark.colorIndex; result.colorRecursive = mark.recursive || mark.colorRecursive; result.colorInherited = !own; found = true; }
            if (!own && mark.HasColor && (mark.recursive || mark.colorRecursive)) { result.colorDepth = Math.Max(result.colorDepth,depth); result.colorInherited = true; }
        }
        static void ResolveColor(WorkspaceMark mark, bool hierarchy)
        {
            if (mark.colorIndex > 0) mark.color = WorkspaceAppearanceData.instance.Palette(hierarchy).ColorAt(mark.colorIndex);
        }
        internal static void SetFolders(IEnumerable<string> guids, WorkspaceMark value)
        {
            var data = WorkspaceAppearanceData.instance;
            if (data.foldersInMeta)
            {
                foreach (var guid in guids.Distinct()) if (AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(guid))) WorkspaceTeamStorage.WriteFolder(guid,value);
                WorkspaceAppearance.Refresh(); return;
            }
            data.Changed("设置文件夹外观");
            foreach (var guid in guids.Distinct())
            {
                if (!AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(guid))) continue;
                data.folderMarks.RemoveAll(x => x.key == guid);
                if (value == null) continue;
                var mark = value.Copy(); mark.key = guid; data.folderMarks.Add(mark);
            }
            data.Persist();
        }
        internal static void SetObjects(IEnumerable<GameObject> objects, WorkspaceMark value)
        {
            var data = WorkspaceAppearanceData.instance;
            data.Changed("设置物体外观");
            foreach (var go in objects.Where(g => g))
            {
                var key = ObjectKey(go);
                if (key.Length == 0) continue;
                var old = OwnObject(go)?.Copy();
                if (old != null && data.objectMarks.All(m => m.key != key)) { old.key = key; data.objectMarks.Add(old); }
                var component = data.hierarchyInScenes ? WorkspaceTeamStorage.SceneData(go.scene) : null;
                if (component)
                {
                    Undo.RecordObject(component,"设置物体外观"); component.Put(key,value); EditorUtility.SetDirty(component); EditorSceneManager.MarkSceneDirty(go.scene);
                    data.objectMarks.RemoveAll(x => x.key == key); WorkspaceObjectIdentity.Updated(go,key); continue;
                }
                data.objectMarks.RemoveAll(x => x.key == key);
                if (value != null) { var mark = value.Copy(); mark.key = key; data.objectMarks.Add(mark); }
                WorkspaceObjectIdentity.Updated(go,key);
            }
            data.Persist();
        }
        internal static void ToggleBookmark(UnityEngine.Object target, bool onlyAdd = false)
        {
            if (!target) return;
            var go = target as GameObject;
            bool hierarchy = go && !EditorUtility.IsPersistent(go);
            var key = hierarchy ? ObjectKey(go) : AssetDatabase.AssetPathToGUID(AssetDatabase.GetAssetPath(target));
            if (string.IsNullOrEmpty(key) || key.StartsWith("session:")) return;
            var data = WorkspaceAppearanceData.instance;
            bool exists = data.bookmarks.Any(x => x.key == key && x.hierarchy == hierarchy);
            if (exists && onlyAdd) return;
            data.Changed("设置工作区书签");
            if (exists) data.bookmarks.RemoveAll(x => x.key == key && x.hierarchy == hierarchy);
            else data.bookmarks.Add(new WorkspaceBookmark { key = key, hierarchy = hierarchy, label = target.name, scene = hierarchy ? go.scene.path : "" });
            data.Persist();
        }
        internal static bool OriginalActive(bool hierarchy)
        {
            string type = hierarchy ? "VHierarchy.VHierarchy" : "VFolders.VFolders";
            string pref = hierarchy ? "vHierarchy-pluginDisabled" : "vFolders-pluginDisabled";
            foreach (var assembly in AppDomain.CurrentDomain.GetAssemblies())
            {
                if (assembly.GetType(type,false) == null) continue;
                var menu = assembly.GetType(hierarchy ? "VHierarchy.VHierarchyMenu" : "VFolders.VFoldersMenu",false);
                var property = menu?.GetProperty("pluginDisabled",System.Reflection.BindingFlags.Static | System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.NonPublic);
                try { if (property?.GetValue(null) is bool disabled) return !disabled; } catch { }
                return !EditorPrefs.GetBool(pref,false);
            }
            return false;
        }
    }
}
