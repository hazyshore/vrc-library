// Hierarchy / Project 的信息增强：问题标记、面数和材质数、文件夹大小、素材来源。
// 这些都在每行重绘时要用，所以全部先算好缓存：层级按根物体扫一次，文件夹大小在后台线程算，来源读桌面版写的文件。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceHierarchyInsight
    {
        internal sealed class Row
        {
            internal int triangles, materials, subtreeTriangles;
            internal bool mesh, root;
            internal string problem = "", childProblem = "";
            internal string Stats => mesh ? ShortCount(triangles) + " · " + materials + " 材质" : root && subtreeTriangles > 0 ? "共 " + ShortCount(subtreeTriangles) : null;
        }
        static readonly Dictionary<int,Row> rows = new Dictionary<int,Row>();
        static bool dirty;
        static double nextRefresh;
        internal static string ShortCount(int value) => value < 1000 ? value.ToString() : value < 1000000 ? (value / 1000f).ToString("0.#") + "k" : (value / 1000000f).ToString("0.#") + "M";
        internal static void Clear() { rows.Clear(); dirty = false; }
        // 拖滑块改属性时事件很密，最多半秒重算一次。
        internal static void MarkDirty() => dirty = true;
        internal static Row Get(GameObject go)
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode) return null; // Play 时物体一直在变，也不是修问题的时候
            if (dirty && EditorApplication.timeSinceStartup >= nextRefresh) { nextRefresh = EditorApplication.timeSinceStartup + .5; Clear(); }
            if (!rows.TryGetValue(go.GetInstanceID(),out var row)) { Scan(go.transform.root,true); rows.TryGetValue(go.GetInstanceID(),out row); }
            return row;
        }
        static Row Scan(Transform transform, bool root)
        {
            var go = transform.gameObject; var row = new Row { root = root }; var problems = new List<string>();
            int missing = GameObjectUtility.GetMonoBehavioursWithMissingScriptCount(go);
            if (missing > 0) problems.Add(missing + " 个丢失的脚本");
            var skinned = go.GetComponent<SkinnedMeshRenderer>(); var filter = go.GetComponent<MeshFilter>(); var plain = go.GetComponent<MeshRenderer>();
            Renderer renderer = skinned ? skinned : (Renderer)plain;
            if (skinned || filter)
            {
                var mesh = skinned ? skinned.sharedMesh : filter.sharedMesh;
                if (!mesh) problems.Add("没有 Mesh");
                else
                {
                    row.mesh = true;
                    for (int i = 0; i < mesh.subMeshCount; i++) row.triangles += (int)(mesh.GetIndexCount(i) / 3);
                }
            }
            if (renderer)
            {
                var materials = renderer.sharedMaterials; row.materials = materials.Length;
                int empty = materials.Count(m => !m); if (empty > 0) problems.Add(empty + " 个丢失的材质");
            }
            row.problem = string.Join("，",problems); row.subtreeTriangles = row.triangles;
            var below = new List<string>();
            for (int i = 0; i < transform.childCount; i++)
            {
                var child = transform.GetChild(i); var info = Scan(child,false); row.subtreeTriangles += info.subtreeTriangles;
                if (info.problem.Length > 0) below.Add(child.name + "：" + info.problem);
                if (info.childProblem.Length > 0) below.Add(child.name + " 的子物体有问题");
            }
            if (below.Count > 0) row.childProblem = string.Join("\n",below.Take(6)) + (below.Count > 6 ? "\n还有 " + (below.Count - 6) + " 处" : "");
            rows[go.GetInstanceID()] = row; return row;
        }
    }

    internal static class WorkspaceFolderSizes
    {
        static Dictionary<string,long> sizes = new Dictionary<string,long>(); // 整张换掉，后台线程不改正在读的字典
        static bool dirty = true, running, finished;
        static double nextScan;
        internal static void MarkDirty() { dirty = true; nextScan = Math.Max(nextScan,EditorApplication.timeSinceStartup + 3); }
        internal static long Get(string path) => sizes.TryGetValue(path,out var size) ? size : -1;
        internal static string Format(long bytes)
        {
            if (bytes < 1024) return bytes + " B";
            if (bytes < 1 << 20) return (bytes / 1024f).ToString("0") + " KB";
            if (bytes < 1 << 30) return (bytes / (1024f * 1024)).ToString("0.#") + " MB";
            return (bytes / (1024f * 1024 * 1024)).ToString("0.##") + " GB";
        }
        internal static void Tick()
        {
            if (finished) { finished = false; EditorApplication.RepaintProjectWindow(); }
            if (!dirty || running || EditorApplication.timeSinceStartup < nextScan) return;
            dirty = false; running = true;
            string root = Directory.GetCurrentDirectory();
            Task.Run(() =>
            {
                try { sizes = Scan(root); }
                finally { running = false; finished = true; }
            });
        }
        internal static Dictionary<string,long> Scan(string root)
        {
            var result = new Dictionary<string,long>();
            foreach (var top in new[] { "Assets","Packages" }) Walk(new DirectoryInfo(Path.Combine(root,top)),top,result);
            return result;
        }
        static long Walk(DirectoryInfo directory, string path, Dictionary<string,long> result)
        {
            long total = 0;
            try
            {
                foreach (var entry in directory.EnumerateFileSystemInfos())
                {
                    if (entry is FileInfo file) { if (!file.Name.EndsWith(".meta",StringComparison.OrdinalIgnoreCase)) total += file.Length; continue; }
                    // Unity 不导入的隐藏文件夹不算；链接不跟进去，避免绕回来
                    if (entry.Name.StartsWith(".") || entry.Name.EndsWith("~") || (entry.Attributes & FileAttributes.ReparsePoint) != 0) continue;
                    total += Walk((DirectoryInfo)entry,path + "/" + entry.Name,result);
                }
            }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
            result[path] = total; return total;
        }
    }

    internal static class WorkspaceSources
    {
        [Serializable] sealed class Item { public string id, title, booth; public string[] guids = Array.Empty<string>(); }
        [Serializable] sealed class Data { public string server; public long time; public Item[] items = Array.Empty<Item>(); }
        internal sealed class Source { internal string id, title, booth; }
        static Data data = new Data();
        static Dictionary<string,List<Source>> folders;
        static DateTime loaded;
        static string FilePath => Path.Combine("Library","VrcLibrary","sources.json");
        internal static void Forget() => folders = null; // 资源移动后路径变了
        internal static void Tick()
        {
            var time = File.Exists(FilePath) ? File.GetLastWriteTimeUtc(FilePath) : default;
            if (time == loaded) return;
            loaded = time; Load();
        }
        static void Load()
        {
            try { data = File.Exists(FilePath) ? JsonUtility.FromJson<Data>(File.ReadAllText(FilePath)) ?? new Data() : new Data(); }
            catch (IOException) { return; }
            catch (ArgumentException) { data = new Data(); }
            folders = null; EditorApplication.RepaintProjectWindow();
        }
        internal static void Reload() { loaded = default; Tick(); Load(); }
        internal static List<Source> Of(string guid)
        {
            if (folders == null) Build();
            return folders.TryGetValue(guid,out var list) ? list : null;
        }
        // 只标每个素材最上层的文件夹。unitypackage 里没带文件夹条目时退回到这个素材所有文件的共同父文件夹。
        static void Build()
        {
            folders = new Dictionary<string,List<Source>>();
            foreach (var item in data.items)
            {
                var paths = item.guids.Select(AssetDatabase.GUIDToAssetPath).Where(p => !string.IsNullOrEmpty(p)).ToArray(); if (paths.Length == 0) continue;
                var owned = new HashSet<string>(paths.Where(AssetDatabase.IsValidFolder));
                var tops = owned.Where(p => !Parents(p).Any(owned.Contains)).ToList();
                if (tops.Count == 0) { var common = Common(paths); if (common != null) tops.Add(common); }
                var source = new Source { id = item.id, title = item.title, booth = item.booth };
                foreach (var top in tops)
                {
                    var guid = AssetDatabase.AssetPathToGUID(top);
                    if (!folders.TryGetValue(guid,out var list)) folders[guid] = list = new List<Source>();
                    list.Add(source);
                }
            }
        }
        static IEnumerable<string> Parents(string path)
        {
            for (var p = WorkspaceAppearanceStore.Parent(path); !string.IsNullOrEmpty(p); p = WorkspaceAppearanceStore.Parent(p)) yield return p;
        }
        static string Common(string[] paths)
        {
            var common = WorkspaceAppearanceStore.Parent(paths[0]);
            while (common != null && !paths.All(p => p.StartsWith(common + "/",StringComparison.Ordinal))) common = WorkspaceAppearanceStore.Parent(common);
            return common == null || common == "Assets" || common == "Packages" ? null : common;
        }
        internal static string Url(Source source)
        {
            if (data.server == null || !(data.server.StartsWith("http://") || data.server.StartsWith("https://"))) return null;
            return data.server + "?item=" + Uri.EscapeDataString(source.id);
        }
        internal static void Open(List<Source> sources)
        {
            if (sources.Count == 1) { var url = Url(sources[0]); if (url != null) Application.OpenURL(url); return; }
            var menu = new GenericMenu();
            foreach (var source in sources) { var url = Url(source); if (url != null) menu.AddItem(new GUIContent(source.title.Replace("/","／")),false,() => Application.OpenURL(url)); }
            menu.ShowAsContext();
        }
    }
}
