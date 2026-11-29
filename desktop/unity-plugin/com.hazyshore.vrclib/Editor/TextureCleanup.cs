// 工程瘦身：从场景和保护根追踪完整依赖，未使用的内容资源可以成组回收。
// 场景 / 保护根和最终仍保留文件的引用不可绕过；组回收先完整备份，失败回滚。
// 扫描只读；清理前重新扫描，先备份图片和 .meta，再让 AssetDatabase 移除；回收区在工程外。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class TextureFolderRule { public string path, guid; public bool enabled = true; }
    [Serializable] internal sealed class TextureCleanupSettings { public List<TextureFolderRule> folders = new List<TextureFolderRule>(); }
    internal sealed class TextureCleanupRow
    {
        public string path, guid, reason, kind;
        public long bytes, modified, metaModified;
        public int groupId, groupSize;
        public bool candidate, avatarUsed, sceneUsed, otherReferenced;
    }
    internal sealed class TextureCleanupReport
    {
        public List<TextureCleanupRow> rows = new List<TextureCleanupRow>();
        public bool complete;
        public string error;
        public bool avatarMode;
        public GameObject avatar;
        public int avatarTextureCount;
        public bool sceneMode;
        public string sceneKey, sceneNames;
        public int sceneResourceCount;
        public bool allResources, grouped;
        public int groupCount;
        public CleanupDependencyGraph graph;
    }
    [Serializable] internal sealed class TextureTrashEntry
    {
        public string path, guid, imageHash, metaHash, state;
    }
    [Serializable] internal sealed class TextureTrashBatch
    {
        public int version = 1;
        public bool atomicGroup;
        public string project, time, id;
        public List<TextureTrashEntry> entries = new List<TextureTrashEntry>();
    }
    internal sealed class TextureCleanupResult
    {
        public int done, skipped;
        public string directory;
        public List<string> errors = new List<string>();
    }

    internal static partial class TextureCleanup
    {
        internal static string TestTrashRoot; // 仅临时工程测试使用，界面不接受任意回收路径。
        internal static string Project => Path.GetFullPath(Path.Combine(Application.dataPath, "..")).TrimEnd(Path.DirectorySeparatorChar);
        internal static string SettingsPath => Path.Combine(Project, "ProjectSettings", "VrcLibraryTextureCleanup.json");
        internal static readonly string[] DefaultFolders = { "Assets/_PoiyomiShaders", "Assets/lilToon", "Assets/VRCSDK", "Assets/Plugins", "Assets/GoGo", "Assets/vHierarchy" };
        static readonly HashSet<string> SpecialFolders = new HashSet<string>(StringComparer.OrdinalIgnoreCase) { "Editor", "Resources", "StreamingAssets", "Gizmos" };
        static readonly HashSet<string> LiteralFiles = new HashSet<string>(StringComparer.OrdinalIgnoreCase) { ".cs", ".shader", ".cginc", ".hlsl", ".json", ".uxml", ".uss" };
        static readonly Regex Literal = new Regex("[\"']([^\"'\\r\\n]{1,1024})[\"']", RegexOptions.Compiled);

        internal static TextureCleanupSettings LoadSettings()
        {
            try
            {
                var s = JsonUtility.FromJson<TextureCleanupSettings>(File.ReadAllText(SettingsPath));
                if (s == null || s.folders == null || s.folders.Any(r => r == null)) throw new IOException("保护配置损坏，未开始清理");
                return s;
            }
            catch (FileNotFoundException) { }
            catch (DirectoryNotFoundException) { }
            // 其他读取错误不能悄悄取消原来的保护。
            var defaults = new TextureCleanupSettings();
            foreach (var p in DefaultFolders) if (AssetDatabase.IsValidFolder(p)) defaults.folders.Add(new TextureFolderRule { path = p, guid = AssetDatabase.AssetPathToGUID(p) });
            return defaults;
        }

        internal static void SaveSettings(TextureCleanupSettings s)
        {
            ResolveRules(s);
            AtomicWrite(SettingsPath, JsonUtility.ToJson(s, true));
        }
        static void ResolveRules(TextureCleanupSettings s)
        {
            if (s == null || s.folders == null) throw new IOException("保护配置无效");
            foreach (var r in s.folders.Where(r => r.enabled))
            {
                var p = string.IsNullOrEmpty(r.guid) ? r.path : AssetDatabase.GUIDToAssetPath(r.guid);
                if (Normalize(p) == null || !AssetDatabase.IsValidFolder(p)) throw new IOException("保护文件夹找不到了，请重新选择或明确取消保护：" + r.path);
                r.path = p; r.guid = AssetDatabase.AssetPathToGUID(p);
            }
        }

        // 只接受 Assets 内的相对路径，拒绝绝对路径、父路径、目录链接和文件链接。
        internal static string Normalize(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return null;
            var p = raw.Replace('\\', '/').TrimEnd('/');
            if (p != "Assets" && !p.StartsWith("Assets/", StringComparison.Ordinal)) return null;
            if (p.Split('/').Any(x => x == "." || x == ".." || x.Length == 0 || x.IndexOfAny(new[] { ':', '\0' }) >= 0)) return null;
            return p;
        }
        internal static bool Under(string p, string folder) => string.Equals(p, folder, StringComparison.OrdinalIgnoreCase) || p.StartsWith(folder + "/", StringComparison.OrdinalIgnoreCase);
        internal static string AssetFile(string path)
        {
            var p = Normalize(path);
            if (p == null || p == "Assets") throw new IOException("不是有效的工程资源路径");
            var file = Path.GetFullPath(Path.Combine(Project, p));
            for (var at = file; at != Project; at = Path.GetDirectoryName(at))
            {
                if (string.IsNullOrEmpty(at) || !at.StartsWith(Project + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase)) throw new IOException("路径超出工程");
                if ((File.Exists(at) || Directory.Exists(at)) && (File.GetAttributes(at) & FileAttributes.ReparsePoint) != 0) throw new IOException("链接目录或链接文件自动保留");
            }
            return file;
        }
        internal static void RequireEditMode()
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode || EditorApplication.isCompiling || EditorApplication.isUpdating) throw new IOException("请等 Unity 完成导入、退出运行模式后再操作");
            for (int i = 0; i < SceneManager.sceneCount; i++) if (SceneManager.GetSceneAt(i).isDirty) throw new IOException("请先保存所有打开的场景，再检查或清理资源");
            var stage = PrefabStageUtility.GetCurrentPrefabStage();
            if (stage != null && stage.scene.isDirty) throw new IOException("请先保存正在编辑的预制体，再检查或清理资源");
        }
        static void Progress(string text, int n, int total, bool interactive)
        {
            if (interactive && EditorUtility.DisplayCancelableProgressBar("检查未使用资源", text, total == 0 ? 0 : (float)n / total)) throw new OperationCanceledException("已取消扫描，不能使用未完成的结果清理");
        }

        internal static string SceneKey()
        {
            var scenes = new List<string>();
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i);
                if (scene.isLoaded) scenes.Add(scene.handle + ":" + scene.path);
            }
            return SceneManager.GetActiveScene().handle + "|" + string.Join("|", scenes.OrderBy(p => p));
        }

        // 仅检查能按文件完整备份/恢复的内容资源。模型内的子网格不单独删除。
        internal static string ResourceKind(string path)
        {
            var importer = AssetImporter.GetAtPath(path);
            if (importer is TextureImporter) return "贴图";
            if (importer is ModelImporter) return "模型 / 网格";
            var type = AssetDatabase.GetMainAssetTypeAtPath(path);
            if (type == null) return null;
            if (typeof(Material).IsAssignableFrom(type)) return "材质";
            if (typeof(Mesh).IsAssignableFrom(type)) return "模型 / 网格";
            if (typeof(GameObject).IsAssignableFrom(type) && Path.GetExtension(path).Equals(".prefab", StringComparison.OrdinalIgnoreCase)) return "预制体";
            // 单独存成 .asset 的 BlendTree 也是动画内容：不再当成「不参与清理的配置」把它引用的动画整条留住（0.129.0）
            if (typeof(AnimationClip).IsAssignableFrom(type) || typeof(RuntimeAnimatorController).IsAssignableFrom(type) || typeof(AvatarMask).IsAssignableFrom(type) || typeof(Avatar).IsAssignableFrom(type) || typeof(UnityEditor.Animations.BlendTree).IsAssignableFrom(type)) return "动画";
            // VRChat 的 Expression 菜单 / 参数：被 Avatar 或 Modular Avatar 用到的照样由引用保留，没人用的可以回收（按类型名认，不引用 SDK）
            if (type.FullName == "VRC.SDK3.Avatars.ScriptableObjects.VRCExpressionsMenu" || type.FullName == "VRC.SDK3.Avatars.ScriptableObjects.VRCExpressionParameters") return "VRChat 菜单 / 参数";
            if (typeof(AudioClip).IsAssignableFrom(type)) return "音频";
            if (typeof(UnityEngine.Video.VideoClip).IsAssignableFrom(type)) return "视频";
            if (typeof(Texture).IsAssignableFrom(type) || typeof(TerrainData).IsAssignableFrom(type)) return "其它内容资源";
            return null; // 脚本、着色器、场景、自定义配置和工具资源始终保留。
        }

        internal static TextureCleanupReport Scan(TextureCleanupSettings settings, bool interactive = true, GameObject avatar = null, bool avatarMode = false, bool sceneMode = false, bool allResources = false, bool grouped = false)
        {
            var report = new TextureCleanupReport { avatar = avatar, avatarMode = avatarMode, sceneMode = sceneMode, sceneKey = SceneKey(), allResources = allResources, grouped = grouped && allResources && sceneMode };
            try
            {
                RequireEditMode();
                ResolveRules(settings);
                var avatarUsage = avatarMode ? AvatarTextureUsage.Collect(avatar) : null;
                if (avatarUsage != null) report.avatarTextureCount = avatarUsage.textures.Count;
                var all = AssetDatabase.GetAllAssetPaths().Where(p => (p.StartsWith("Assets/") || p.StartsWith("Packages/")) && !AssetDatabase.IsValidFolder(p)).ToArray();
                var kinds = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
                if (allResources)
                    for (int i = 0; i < all.Length; i++)
                    {
                        if (i % 64 == 0) Progress("识别内容资源类型 " + i + " / " + all.Length, i, all.Length, interactive);
                        var p = all[i];
                        if (!p.StartsWith("Assets/")) continue;
                        var kind = ResourceKind(p);
                        if (kind != null) kinds[p] = kind;
                    }
                var paths = allResources ? kinds.Keys.ToArray() : AssetDatabase.FindAssets("t:Texture", new[] { "Assets" }).Select(AssetDatabase.GUIDToAssetPath).Distinct().Where(p => AssetImporter.GetAtPath(p) is TextureImporter).ToArray();
                var textures = new HashSet<string>(paths, StringComparer.OrdinalIgnoreCase);
                var used = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                var graph = report.grouped ? new CleanupDependencyGraph() : null;
                var required = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                // 场景内存里已有的引用也保留，覆盖自定义工具未正确标记 dirty 的临时材质等。
                var live = new List<UnityEngine.Object>();
                var loadedNames = new List<string>();
                var sceneUsed = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                for (int i = 0; i < SceneManager.sceneCount; i++)
                {
                    var scene = SceneManager.GetSceneAt(i);
                    if (!scene.isLoaded) continue;
                    if (sceneMode && string.IsNullOrEmpty(scene.path)) throw new IOException("请先保存所有已加载场景，再进行场景整体反选");
                    loadedNames.Add(scene.name);
                    live.AddRange(scene.GetRootGameObjects()); // 包含所有模型、隐藏/非激活物体、相机和灯光。
                    if (!string.IsNullOrEmpty(scene.path)) sceneUsed.UnionWith(AssetDatabase.GetDependencies(scene.path, true));
                }
                // 天空盒等设置不在场景层级里，必须显式收集当前环境的内存引用。
                if (RenderSettings.skybox != null) live.Add(RenderSettings.skybox);
                if (RenderSettings.customReflectionTexture != null) live.Add(RenderSettings.customReflectionTexture);
                if (RenderSettings.sun != null) live.Add(RenderSettings.sun);
                if (LightmapSettings.lightProbes != null) live.Add(LightmapSettings.lightProbes);
                foreach (var map in LightmapSettings.lightmaps)
                {
                    if (map == null) continue;
                    if (map.lightmapColor != null) live.Add(map.lightmapColor);
                    if (map.lightmapDir != null) live.Add(map.lightmapDir);
                    if (map.shadowMask != null) live.Add(map.shadowMask);
                }
                var stage = PrefabStageUtility.GetCurrentPrefabStage();
                if (stage != null && stage.prefabContentsRoot != null)
                {
                    live.Add(stage.prefabContentsRoot);
                    if (!string.IsNullOrEmpty(stage.assetPath)) sceneUsed.Add(stage.assetPath);
                }
                sceneUsed.UnionWith(EditorUtility.CollectDependencies(live.ToArray()).Select(AssetDatabase.GetAssetPath).Where(p => !string.IsNullOrEmpty(p)));
                used.UnionWith(sceneUsed);
                report.sceneNames = string.Join("、", loadedNames);
                report.sceneResourceCount = paths.Count(sceneUsed.Contains);
                // 每个文件的直接依赖合并即工程全部引用；排除自身，不能把所有材质/模型都当成已引用。
                // 未打开的场景、未使用的材质/预制体、Packages 及不参与清理的配置也作为引用来源。
                for (int i = 0; i < all.Length; i++)
                {
                    if (i % 64 == 0) Progress("读取工程资源引用 " + i + " / " + all.Length, i, all.Length, interactive);
                    var source = all[i];
                    var deps = AssetDatabase.GetDependencies(source, false).Where(p => !string.Equals(p, source, StringComparison.OrdinalIgnoreCase)).ToArray();
                    if (graph != null)
                    {
                        // 显式目录引用须保留目录内全部资源，不把目录误当作无依赖的叶节点。
                        graph.edges[source] = deps.SelectMany(p => AssetDatabase.IsValidFolder(p) ? all.Where(x => Under(x, p)) : new[] { p }).Distinct(StringComparer.OrdinalIgnoreCase).ToArray();
                    }
                    else used.UnionWith(deps);
                }
                if (avatarMode)
                {
                    // 保护文件夹/自动保护目录及其外部依赖必须保留，不能被 Avatar 反选绕过。
                    var protectedRoots = all.Where(p => p.StartsWith("Packages/") || p.Split('/').Any(SpecialFolders.Contains) || settings.folders.Any(r => r.enabled && Under(p, r.path))).ToArray();
                    for (int i = 0; i < protectedRoots.Length; i += 64)
                    {
                        Progress("检查保护资源的依赖 " + i + " / " + protectedRoots.Length, i, protectedRoots.Length, interactive);
                        required.UnionWith(AssetDatabase.GetDependencies(protectedRoots.Skip(i).Take(64).ToArray(), true));
                    }
                }
                // 补充代码 / 配置里的字面路径与 GUID；拼接出来的动态路径无法穷举，需用保护目录保留。
                // 字符串要像路径才算引用：完整路径、带扩展名的文件名（"Hair.png"），或带目录、不带扩展名的路径
                // （Resources.Load 式的 "Textures/Hair"）。只是和文件名同名的单词（"Hair"、"normal"、"1"）不算——
                // 0.129.0 前按不带扩展名的文件名匹配，插件代码里随处可见的单词会把同名资源全留下。
                var byFile = new Dictionary<string, List<string>>(StringComparer.OrdinalIgnoreCase);
                var byTail = new Dictionary<string, List<string>>(StringComparer.OrdinalIgnoreCase);
                void Index(Dictionary<string, List<string>> d, string key, string p) { if (!d.TryGetValue(key, out var l)) d[key] = l = new List<string>(); l.Add(p); }
                string NoExt(string p) { var slash = p.LastIndexOf('/'); var dot = p.LastIndexOf('.'); return dot > slash ? p.Substring(0, dot) : p; }
                string Tail(string p) { var parts = p.Split('/'); return parts.Length < 2 ? null : parts[parts.Length - 2] + "/" + parts[parts.Length - 1]; }
                foreach (var p in paths)
                {
                    Index(byFile, Path.GetFileName(p), p);
                    var tail = Tail(NoExt(p));
                    if (tail != null) Index(byTail, tail, p);
                }
                IEnumerable<string> LiteralMatches(string value)
                {
                    var file = value.Substring(value.LastIndexOf('/') + 1);
                    if (file.LastIndexOf('.') > 0)
                    {
                        if (!byFile.TryGetValue(file, out var hits)) return Enumerable.Empty<string>();
                        return value.Contains('/') ? hits.Where(p => p.EndsWith("/" + value, StringComparison.OrdinalIgnoreCase)) : hits;
                    }
                    var key = value.Contains('/') ? Tail(value.TrimEnd('/')) : null;
                    if (key == null || !byTail.TryGetValue(key, out var tails)) return Enumerable.Empty<string>();
                    return tails.Where(p => NoExt(p).Equals(value, StringComparison.OrdinalIgnoreCase) || NoExt(p).EndsWith("/" + value, StringComparison.OrdinalIgnoreCase));
                }
                var scripts = all.Where(p => LiteralFiles.Contains(Path.GetExtension(p))).ToArray();
                for (int i = 0; i < scripts.Length; i++)
                {
                    if (i % 64 == 0) Progress("检查代码与配置中的资源路径 " + i + " / " + scripts.Length, i, scripts.Length, interactive);
                    var file = Path.GetFullPath(scripts[i]);
                    if (!File.Exists(file) && scripts[i].StartsWith("Packages/"))
                    {
                        var pkg = UnityEditor.PackageManager.PackageInfo.FindForAssetPath(scripts[i]);
                        if (pkg != null) file = Path.Combine(pkg.resolvedPath, scripts[i].Substring(pkg.assetPath.Length).TrimStart('/'));
                    }
                    if (!File.Exists(file)) continue; // 注册表 / 缓存中的虚拟包路径，静态依赖已由 Unity 处理。
                    foreach (Match m in Literal.Matches(File.ReadAllText(file)))
                    {
                        var value = m.Groups[1].Value.Replace('\\', '/');
                        if (textures.Contains(value)) required.Add(value);
                        if (Regex.IsMatch(value, "^[0-9a-fA-F]{32}$")) required.Add(AssetDatabase.GUIDToAssetPath(value));
                        required.UnionWith(LiteralMatches(value));
                    }
                }
                // ProjectSettings 中的图标、启动画面、渲染管线等不属于 Assets 文件表。
                foreach (var file in Directory.GetFiles(Path.Combine(Project, "ProjectSettings")))
                {
                    if (!new[] { ".asset", ".json" }.Contains(Path.GetExtension(file))) continue;
                    foreach (Match m in Regex.Matches(File.ReadAllText(file), "guid:\\s*([0-9a-fA-F]{32})")) required.Add(AssetDatabase.GUIDToAssetPath(m.Groups[1].Value));
                }
                foreach (var p in paths)
                {
                    var row = new TextureCleanupRow { path = p, guid = AssetDatabase.AssetPathToGUID(p), kind = allResources ? kinds[p] : "贴图" };
                    row.avatarUsed = avatarUsage != null && avatarUsage.paths.Contains(p);
                    row.sceneUsed = sceneUsed.Contains(p);
                    report.rows.Add(row);
                    try
                    {
                        var file = AssetFile(p); var info = new FileInfo(file);
                        row.bytes = info.Length; row.modified = info.LastWriteTimeUtc.Ticks;
                        row.metaModified = File.GetLastWriteTimeUtc(file + ".meta").Ticks;
                        AssetFile(p + ".meta");
                        if (!File.Exists(file + ".meta")) row.reason = "缺少 .meta，无法保留 GUID";
                        else
                        {
                            var folder = settings.folders.FirstOrDefault(r => r.enabled && Normalize(r.path) != null && Under(p, r.path));
                            if (folder != null) row.reason = "保护文件夹：" + folder.path;
                            else if (p.Split('/').Any(SpecialFolders.Contains)) row.reason = "自动保护：Editor / Resources / Gizmos / StreamingAssets";
                            else if (new[] { ".psd", ".psb", ".blend", ".max", ".ma", ".mb" }.Contains(Path.GetExtension(p).ToLowerInvariant())) row.reason = "自动保护：可编辑源文件";
                        }
                    }
                    catch (Exception e) { row.reason = "保留：" + e.Message; }
                }
                if (graph != null)
                {
                    // 不参与回收的脚本、场景、配置、Packages 等都是根，不因它们没挂到当前模型就删除依赖。
                    graph.roots.UnionWith(all.Where(p => !textures.Contains(p)));
                    graph.roots.UnionWith(report.rows.Where(r => r.reason != null).Select(r => r.path));
                    graph.roots.UnionWith(sceneUsed);
                    foreach (var path in required.Where(p => !string.IsNullOrEmpty(p)))
                        if (AssetDatabase.IsValidFolder(path)) graph.roots.UnionWith(all.Where(p => Under(p, path)));
                        else graph.roots.Add(path);
                    used = graph.Reach(graph.roots);
                    report.graph = graph;
                }
                else used.UnionWith(required);
                foreach (var row in report.rows)
                {
                    var p = row.path;
                    row.otherReferenced = (avatarMode || sceneMode) && !(avatarMode ? row.avatarUsed : row.sceneUsed) && used.Contains(p);
                    if (row.reason != null) continue;
                    if (row.avatarUsed) row.reason = "当前 Avatar 正在引用";
                    else if (row.sceneUsed) row.reason = "场景对象 / 环境引用，禁止清理";
                    else if (required.Contains(p)) row.reason = "保护资源的依赖或代码 / 配置引用，保留";
                    else if (used.Contains(p)) row.reason = graph != null ? "场景 / 保护根的依赖，禁止清理" : "工程其它资源仍有引用，禁止清理";
                    else { row.candidate = true; row.reason = graph != null ? "场景与保护根不可达；引用边界将在回收前按最终选择检查" : "未发现保留引用（清理前将重新检查）"; }
                }
                if (graph != null) report.groupCount = graph.AssignGroups(report.rows);
                report.rows = report.rows.OrderByDescending(r => r.candidate).ThenByDescending(r => r.bytes).ToList();
                report.complete = true;
            }
            catch (Exception e) { report.error = e.Message; }
            finally { if (interactive) EditorUtility.ClearProgressBar(); }
            return report;
        }

        internal static string HashFile(string path)
        {
            using (var sha = SHA256.Create()) using (var f = File.OpenRead(path)) return BitConverter.ToString(sha.ComputeHash(f)).Replace("-", "").ToLowerInvariant();
        }
        static string HashText(string text)
        {
            using (var sha = SHA256.Create()) return BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(text))).Replace("-", "").ToLowerInvariant();
        }
        internal static string TrashRoot => Path.Combine(TestTrashRoot ?? Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "VRC素材库", "TextureTrash"), HashText(Project.ToLowerInvariant()).Substring(0, 20));
        static string BackupFile(string batch, string asset) => Path.Combine(batch, "files", Normalize(asset) ?? throw new IOException("回收记录路径无效"));
        static void AtomicWrite(string file, string data)
        {
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            var tmp = file + "." + Guid.NewGuid().ToString("N") + ".tmp";
            try { File.WriteAllText(tmp, data, new UTF8Encoding(false)); if (File.Exists(file)) File.Replace(tmp, file, null); else File.Move(tmp, file); }
            finally { if (File.Exists(tmp)) File.Delete(tmp); }
        }
        static void SaveBatch(string directory, TextureTrashBatch batch) => AtomicWrite(Path.Combine(directory, "manifest.json"), JsonUtility.ToJson(batch, true));
        static void CheckTrashDirectory(string directory)
        {
            var full = Path.GetFullPath(directory);
            if (!string.Equals(Path.GetDirectoryName(full), Path.GetFullPath(TrashRoot), StringComparison.OrdinalIgnoreCase)) throw new IOException("回收记录不属于当前工程");
            if (full.StartsWith(Path.Combine(Project, "Assets") + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase) || full.StartsWith(Path.Combine(Project, "Packages") + Path.DirectorySeparatorChar, StringComparison.OrdinalIgnoreCase)) throw new IOException("回收区必须在工程资源目录外");
            for (var p = full; p != Path.GetPathRoot(p); p = Path.GetDirectoryName(p))
                if ((Directory.Exists(p) || File.Exists(p)) && (File.GetAttributes(p) & FileAttributes.ReparsePoint) != 0) throw new IOException("回收区包含链接，无法操作");
        }

        internal static TextureCleanupResult Recycle(TextureCleanupReport prior, IEnumerable<string> chosen, TextureCleanupSettings settings, bool interactive = true)
        {
            RequireEditMode();
            if (prior == null || !prior.complete) throw new IOException("没有完整扫描结果，请先重新检查");
            if (prior.sceneMode && prior.sceneKey != SceneKey()) throw new IOException("已加载场景或当前场景已更换，请重新扫描");
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            var fresh = Scan(settings, interactive, prior.avatar, prior.avatarMode, prior.sceneMode, prior.allResources, prior.grouped);
            if (!fresh.complete) throw new IOException(fresh.error ?? "重新检查失败，没有移除文件");
            if (prior.sceneMode && prior.sceneKey != fresh.sceneKey) throw new IOException("重新检查时场景已更换，请重新扫描");
            if (prior.grouped) return RecycleGroup(prior, chosen, settings, fresh, interactive);
            var eligible = fresh.rows.Where(x => x.candidate).ToDictionary(x => x.guid);
            var wanted = new HashSet<string>(chosen);
            var selected = prior.rows.Where(x => x.candidate && wanted.Contains(x.guid)).ToList();
            var result = new TextureCleanupResult();
            var batch = new TextureTrashBatch { project = Project, time = DateTimeOffset.UtcNow.ToString("o"), id = DateTime.UtcNow.ToString("yyyyMMdd-HHmmss") + "-" + Guid.NewGuid().ToString("N") };
            var directory = Path.Combine(TrashRoot, batch.id);
            result.directory = directory;
            CheckTrashDirectory(directory);
            foreach (var old in selected)
            {
                bool removed = false;
                try
                {
                    Progress("备份并回收：" + old.path, result.done + result.skipped, selected.Count, interactive);
                    if (!eligible.TryGetValue(old.guid, out var row) || row.path != old.path || row.bytes != old.bytes || row.modified != old.modified || row.metaModified != old.metaModified) throw new IOException("引用、保护规则或文件已变化，已跳过，请重新扫描");
                    if (row.sceneUsed || row.otherReferenced) throw new IOException("场景或工程资源仍有引用，禁止清理");
                    var file = AssetFile(row.path);
                    AssetFile(row.path + ".meta");
                    var backup = BackupFile(directory, row.path);
                    Directory.CreateDirectory(Path.GetDirectoryName(backup));
                    File.Copy(file, backup, false); File.Copy(file + ".meta", backup + ".meta", false);
                    var entry = new TextureTrashEntry { path = row.path, guid = row.guid, imageHash = HashFile(backup), metaHash = HashFile(backup + ".meta"), state = "prepared" };
                    batch.entries.Add(entry);
                    SaveBatch(directory, batch); // 先写可恢复的记录；写失败时不删除源资源。
                    if (HashFile(file) != entry.imageHash || HashFile(file + ".meta") != entry.metaHash) throw new IOException("备份期间文件改变，已保留原文件");
                    if (!AssetDatabase.DeleteAsset(row.path)) throw new IOException("Unity 没有移除该资源，原文件或回收记录已保留");
                    removed = true; result.done++;
                    entry.state = "removed"; SaveBatch(directory, batch);
                }
                catch (OperationCanceledException) { result.skipped = selected.Count - result.done; result.errors.Add("已取消；已回收的资源可从记录恢复"); break; }
                catch (Exception e) { if (!removed) result.skipped++; result.errors.Add(old.path + "：" + e.Message); }
            }
            if (interactive) EditorUtility.ClearProgressBar();
            AssetDatabase.Refresh();
            return result;
        }

        internal static TextureTrashBatch ReadBatch(string directory)
        {
            CheckTrashDirectory(directory);
            var full = Path.GetFullPath(directory);
            var b = JsonUtility.FromJson<TextureTrashBatch>(File.ReadAllText(Path.Combine(full, "manifest.json")));
            if (b == null || b.version != 1 || b.project != Project || b.entries == null) throw new IOException("回收记录无效或属于另一个工程");
            return b;
        }
        internal static TextureCleanupResult Restore(string directory)
        {
            RequireEditMode();
            var batch = ReadBatch(directory);
            var result = new TextureCleanupResult { directory = directory };
            if (batch.atomicGroup && !CheckGroupRestore(batch, directory, result)) return result;
            foreach (var e in batch.entries.Where(x => x.state != "restored"))
            {
                try
                {
                    if (!Regex.IsMatch(e.guid ?? "", "^[0-9a-f]{32}$")) throw new IOException("GUID 无效");
                    var file = AssetFile(e.path); var backup = BackupFile(directory, e.path);
                    AssetFile(e.path + ".meta");
                    if (HashFile(backup) != e.imageHash || HashFile(backup + ".meta") != e.metaHash) throw new IOException("回收文件损坏，未恢复");
                    var other = AssetDatabase.GUIDToAssetPath(e.guid);
                    if (!string.IsNullOrEmpty(other) && other != e.path) throw new IOException("GUID 已被另一个资源使用，未覆盖");
                    if ((File.Exists(file) && HashFile(file) != e.imageHash) || (File.Exists(file + ".meta") && HashFile(file + ".meta") != e.metaHash)) throw new IOException("原位置有不同文件，未覆盖");
                    Directory.CreateDirectory(Path.GetDirectoryName(file));
                    if (!File.Exists(file)) File.Copy(backup, file, false);
                    if (!File.Exists(file + ".meta")) File.Copy(backup + ".meta", file + ".meta", false);
                    e.state = "restored"; SaveBatch(directory, batch); result.done++;
                }
                catch (Exception ex) { result.skipped++; result.errors.Add(e.path + "：" + ex.Message); }
            }
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            return result;
        }
    }
}
