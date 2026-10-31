using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Security.Cryptography;
using System.Text.RegularExpressions;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class WorkspaceMigrationPlan
    {
        internal readonly List<WorkspaceMark> folders = new List<WorkspaceMark>(), objects = new List<WorkspaceMark>();
        internal readonly List<WorkspaceBookmark> bookmarks = new List<WorkspaceBookmark>();
        internal readonly List<string> scenes = new List<string>(), warnings = new List<string>();
        internal readonly Dictionary<string,string> sources = new Dictionary<string,string>();
        internal WorkspacePaletteDefinition folderPalette, hierarchyPalette;
        internal string AddSource(string path)
        {
            var content = File.ReadAllText(path); sources[path] = Hash(File.ReadAllBytes(path)); return content.Replace("\r\n","\n");
        }
        internal static string Hash(byte[] data) { using (var sha = SHA256.Create()) return Convert.ToBase64String(sha.ComputeHash(data)); }
    }
    internal static class WorkspaceLegacyMigration
    {
        [Serializable] sealed class LegacyFolderPayload { public string iconNameOrGuid; public int colorIndex; public bool isIconRecursive, isColorRecursive; }
        static string Scalar(string value) => value.Trim().Trim('"','\'');
        static string Field(string block, string name)
        {
            var m = Regex.Match(block,@"(?m)^[ \t]*(?:- )?" + name + @":[ \t]*([^\r\n]*)"); return m.Success ? Scalar(m.Groups[1].Value) : "";
        }
        internal static List<WorkspaceMark> ReadMarks(string text, bool hierarchy)
        {
            string region = text.Split(new[] { "  bookmarks:" },StringSplitOptions.None)[0];
            string[] keys;
            if (hierarchy) keys = Regex.Matches(region,@"globalObjectIdString:\s*(GlobalObjectId_V1-[^\s]+)").Cast<Match>().Select(m => m.Groups[1].Value).ToArray();
            else
            {
                int start = region.IndexOf("folderDatas_byGuid:",StringComparison.Ordinal); if (start < 0) return new List<WorkspaceMark>();
                region = region.Substring(start); int values = region.IndexOf("values:",StringComparison.Ordinal);
                keys = Regex.Matches(values < 0 ? region : region.Substring(0,values),@"(?m)^\s*- ([a-fA-F0-9]{32})\s*$").Cast<Match>().Select(m => m.Groups[1].Value).ToArray();
            }
            var starts = Regex.Matches(region,@"(?m)^([ \t]*)- (?:colorIndex|iconNameOrGuid):").Cast<Match>().ToArray();
            if (keys.Length != starts.Length) throw new IOException("旧数据的键和值数量不同，已拒绝错位导入。");
            var list = new List<WorkspaceMark>();
            for (int i = 0; i < keys.Length; i++)
            {
                int end = i + 1 < starts.Length ? starts[i + 1].Index : region.Length;
                string block = region.Substring(starts[i].Index,end - starts[i].Index);
                int.TryParse(Field(block,"colorIndex"),out int color);
                list.Add(new WorkspaceMark { key = keys[i], icon = Field(block,"iconNameOrGuid"), colorIndex = color, iconRecursive = Field(block,"isIconRecursive") == "1", colorRecursive = Field(block,"isColorRecursive") == "1" });
            }
            return list;
        }
        internal static WorkspacePaletteDefinition ReadPalette(string text)
        {
            var result = new WorkspacePaletteDefinition();
            string colors = text.Split(new[] { "  colors:" },StringSplitOptions.None).Last().Split(new[] { "  colorsEnabled:" },StringSplitOptions.None)[0];
            foreach (Match m in Regex.Matches(colors,@"\{r:\s*([^,]+),\s*g:\s*([^,]+),\s*b:\s*([^,]+),\s*a:\s*([^}]+)\}"))
                result.colors.Add(new Color(float.Parse(m.Groups[1].Value,CultureInfo.InvariantCulture),float.Parse(m.Groups[2].Value,CultureInfo.InvariantCulture),float.Parse(m.Groups[3].Value,CultureInfo.InvariantCulture),1));
            result.colorsEnabled = Field(text,"colorsEnabled") != "0"; result.gradients = Field(text,"colorGradientsEnabled") != "0";
            if (float.TryParse(Field(text,"colorSaturation"),NumberStyles.Float,CultureInfo.InvariantCulture,out float saturation)) result.saturation = saturation;
            if (float.TryParse(Field(text,"colorBrightness"),NumberStyles.Float,CultureInfo.InvariantCulture,out float brightness)) result.brightness = brightness;
            WorkspaceIconRow row = null; bool readingIcons = false;
            foreach (var line in text.Split('\n'))
            {
                var trim = line.Trim();
                if (trim == "- builtinIcons:" || trim == "- builtinIcons: []") { row = new WorkspaceIconRow(); result.rows.Add(row); readingIcons = !trim.EndsWith("[]"); }
                else if (row != null && trim.StartsWith("customIcons:")) readingIcons = !trim.EndsWith("[]");
                else if (row != null && trim.StartsWith("enabled:")) { row.enabled = trim.Substring(8).Trim() != "0"; readingIcons = false; }
                else if (row != null && readingIcons && trim.StartsWith("- ")) row.icons.Add(Scalar(trim.Substring(2)));
            }
            WorkspacePaletteEditor.Validate(result); return result;
        }
        internal static WorkspaceMigrationPlan Analyze(IEnumerable<string> paths, bool includeTeamData)
        {
            var plan = new WorkspaceMigrationPlan();
            foreach (var path in paths.Where(p => !string.IsNullOrEmpty(p)).Distinct())
            {
                bool h = Path.GetFileName(path).IndexOf("Hierarchy",StringComparison.OrdinalIgnoreCase) >= 0;
                var text = plan.AddSource(path);
                if (Path.GetFileName(path).IndexOf("Palette",StringComparison.OrdinalIgnoreCase) >= 0)
                { var palette = ReadPalette(text); if (h) plan.hierarchyPalette = palette; else plan.folderPalette = palette; continue; }
                var marks = ReadMarks(text,h); (h ? plan.objects : plan.folders).AddRange(marks);
                int at = text.IndexOf("  bookmarks:",StringComparison.Ordinal); if (at < 0) continue;
                string bookmarkText = text.Substring(at);
                if (!h)
                    foreach (Match m in Regex.Matches(bookmarkText,@"(?m)^\s*- guid:\s*([a-fA-F0-9]{32})")) plan.bookmarks.Add(Bookmark(m.Groups[1].Value,false));
                else
                {
                    foreach (Match m in Regex.Matches(bookmarkText,@"globalObjectIdString:\s*(GlobalObjectId_V1-[^\s]+)")) plan.bookmarks.Add(Bookmark(m.Groups[1].Value,true));
                    int scenes = bookmarkText.IndexOf("bookmarkedScenePaths:",StringComparison.Ordinal);
                    if (scenes >= 0) foreach (Match m in Regex.Matches(bookmarkText.Substring(scenes),@"(?m)^\s*- ([^\n]+\.unity)\s*$"))
                    { var guid = AssetDatabase.AssetPathToGUID(Scalar(m.Groups[1].Value)); if (!string.IsNullOrEmpty(guid)) plan.scenes.Add(guid); }
                }
            }
            if (includeTeamData)
            {
                foreach (var path in AssetDatabase.GetAllAssetPaths().Where(AssetDatabase.IsValidFolder))
                {
                    var importer = AssetImporter.GetAtPath(path); var text = importer ? importer.userData : "";
                    if (string.IsNullOrEmpty(text) || !text.Contains("\"iconNameOrGuid\"") || !text.Contains("\"colorIndex\"")) continue;
                    try
                    {
                        var old = JsonUtility.FromJson<LegacyFolderPayload>(text); if (old == null) continue;
                        plan.AddSource(path + ".meta"); plan.folders.Add(new WorkspaceMark { key = AssetDatabase.AssetPathToGUID(path), icon = old.iconNameOrGuid ?? "", colorIndex = old.colorIndex, iconRecursive = old.isIconRecursive, colorRecursive = old.isColorRecursive });
                    }
                    catch (ArgumentException) { plan.warnings.Add(path + " 的旧 meta 数据无法读取。"); }
                }
                foreach (var path in AssetDatabase.FindAssets("t:Scene",new[] { "Assets" }).Select(AssetDatabase.GUIDToAssetPath))
                {
                    var text = File.ReadAllText(path);
                    int start = text.IndexOf("  sceneData:",StringComparison.Ordinal);
                    if (start < 0 || !text.Substring(start).Contains("goDatas_byGlobalId:")) continue;
                    // 只提取序列化数据，不打开场景、不实例化旧脚本。
                    string component = text.Substring(start).Split(new[] { "\n--- !u!" },StringSplitOptions.None)[0];
                    plan.AddSource(path); plan.objects.AddRange(ReadMarks(component,true));
                }
            }
            plan.folders.RemoveAll(m => string.IsNullOrEmpty(m.key)); plan.objects.RemoveAll(m => string.IsNullOrEmpty(m.key));
            return plan;
        }
        static WorkspaceBookmark Bookmark(string key, bool hierarchy)
        {
            string path = hierarchy && GlobalObjectId.TryParse(key,out var id) ? AssetDatabase.GUIDToAssetPath(id.assetGUID.ToString()) : AssetDatabase.GUIDToAssetPath(key);
            return new WorkspaceBookmark { key = key, hierarchy = hierarchy, label = Path.GetFileNameWithoutExtension(path), scene = hierarchy ? path : "" };
        }
        internal static string Apply(WorkspaceMigrationPlan plan, bool replace, bool palette, bool settings)
        {
            foreach (var source in plan.sources) if (!File.Exists(source.Key) || WorkspaceMigrationPlan.Hash(File.ReadAllBytes(source.Key)) != source.Value) throw new IOException("预览后原数据发生变化，请重新预览：" + source.Key);
            var data = WorkspaceAppearanceData.instance;
            var backup = "ProjectSettings/VrcLibraryWorkspace.backups/" + DateTime.UtcNow.ToString("yyyyMMddTHHmmssfffffff") + ".json";
            Directory.CreateDirectory(Path.GetDirectoryName(backup)); File.WriteAllText(backup,JsonUtility.ToJson(data,true));
            data.Changed("导入原插件数据");
            Merge(data.folderMarks,plan.folders,replace); Merge(data.objectMarks,plan.objects,replace);
            foreach (var bookmark in plan.bookmarks) if (!data.bookmarks.Any(b => b.key == bookmark.key && b.hierarchy == bookmark.hierarchy)) data.bookmarks.Add(bookmark);
            foreach (var scene in plan.scenes) if (!data.bookmarkedScenes.Contains(scene)) data.bookmarkedScenes.Add(scene);
            if (palette) { if (plan.folderPalette != null) data.folderPalette = plan.folderPalette; if (plan.hierarchyPalette != null) data.hierarchyPalette = plan.hierarchyPalette; }
            if (settings) { ImportOptions(false,data.Options(false)); ImportOptions(true,data.Options(true)); }
            data.Persist(); return backup;
        }
        static void Merge(List<WorkspaceMark> target, IEnumerable<WorkspaceMark> incoming, bool replace)
        {
            foreach (var mark in incoming)
            {
                int index = target.FindIndex(m => m.key == mark.key); if (index >= 0 && !replace) continue;
                if (index >= 0) target[index] = mark.Copy(); else target.Add(mark.Copy());
            }
        }
        static void ImportOptions(bool h, WorkspaceFeatureOptions options)
        {
            string prefix = h ? "vHierarchy-" : "vFolders-";
            options.navigation = EditorPrefs.GetBool(prefix + "navigationBarEnabled",false); options.twoLineNames = EditorPrefs.GetBool(prefix + "twoLineNamesEnabled",false);
            options.automaticIcons = EditorPrefs.GetBool(prefix + "autoIconsEnabled",false); options.lines = EditorPrefs.GetBool(prefix + "hierarchyLinesEnabled",false);
            options.zebra = EditorPrefs.GetBool(prefix + "zebraStripingEnabled",false); options.minimal = EditorPrefs.GetBool(prefix + "minimalModeEnabled",false);
            options.minimap = EditorPrefs.GetBool(prefix + (h ? "componentMinimapEnabled" : "contentMinimapEnabled"),false);
            options.backgrounds = h || EditorPrefs.GetBool(prefix + "backgroundColorsEnabled",false); options.activation = EditorPrefs.GetBool(prefix + "acctivationToggleEnabled",false);
            options.sceneSelector = EditorPrefs.GetBool(prefix + "sceneSelectorEnabled",false); options.foldersFirst = EditorPrefs.GetBool(prefix + "foldersFirstEnabled",false);
            options.oneColumnHistory = EditorPrefs.GetBool(prefix + "showBackForwardButtonsInOneColumn",false); options.forceCompact = EditorPrefs.GetBool(prefix + "forceCompactMode",false); options.forceNoCompact = EditorPrefs.GetBool(prefix + "forceNoCompactMode",false);
            options.expand = EditorPrefs.GetBool(prefix + "toggleExpandedEnabled",true); options.isolate = EditorPrefs.GetBool(prefix + "collapseEverythingElseEnabled",true); options.collapse = EditorPrefs.GetBool(prefix + "collapseEverythingEnabled",true);
            options.active = EditorPrefs.GetBool(prefix + "toggleActiveEnabled",true); options.focus = EditorPrefs.GetBool(prefix + "focusEnabled",true); options.delete = EditorPrefs.GetBool(prefix + "deleteEnabled",true); options.defaultParent = EditorPrefs.GetBool(prefix + "setDefaultParentEnabled",true);
        }
    }

    internal sealed class WorkspaceMigrationWindow : EditorWindow
    {
        string[] sources;
        bool replace, palette = true, settings = true, team = true;
        WorkspaceMigrationPlan plan;
        string message;
        Vector2 scroll;
        [MenuItem("VRC 素材库/工作区增强/导入原版数据…",priority = 28)]
        internal static void Open()
        {
            var w = GetWindow<WorkspaceMigrationWindow>("导入工作区数据"); w.minSize = new Vector2(480,360);
            w.sources = new[] { "vFolders Data.asset","vFolders Palette.asset","vHierarchy Data.asset","vHierarchy Palette.asset" }.Select(name => AssetDatabase.GetAllAssetPaths().Where(p => Path.GetFileName(p) == name).OrderBy(p => p.Length).FirstOrDefault() ?? "").ToArray();
        }
        void OnGUI()
        {
            EditorGUILayout.HelpBox("只读取原数据文件、文件夹 meta 和团队场景数据；不需要启用原插件。应用时先备份我们的现有数据，不修改或删除原文件。",MessageType.Info);
            sources = sources ?? new string[4];
            for (int i = 0; i < sources.Length; i++) sources[i] = EditorGUILayout.TextField(new[] { "vFolders 数据","vFolders 调色板","vHierarchy 数据","vHierarchy 调色板" }[i],sources[i]);
            team = EditorGUILayout.Toggle("包括旧团队数据",team); replace = EditorGUILayout.Toggle("覆盖我们的同目标标记",replace);
            palette = EditorGUILayout.Toggle("导入调色板",palette); settings = EditorGUILayout.Toggle("导入原功能开关",settings);
            if (GUILayout.Button("只读预览")) { try { plan = WorkspaceLegacyMigration.Analyze(sources,team); message = null; } catch (Exception e) { plan = null; message = e.Message; } }
            if (!string.IsNullOrEmpty(message)) EditorGUILayout.HelpBox(message,MessageType.Info);
            if (plan == null) return;
            EditorGUILayout.LabelField($"文件夹 {plan.folders.Count} · 物体 {plan.objects.Count} · 书签 {plan.bookmarks.Count} · 场景书签 {plan.scenes.Count}");
            scroll = EditorGUILayout.BeginScrollView(scroll); foreach (var source in plan.sources.Keys) GUILayout.Label(source,EditorStyles.miniLabel); foreach (var warning in plan.warnings) EditorGUILayout.HelpBox(warning,MessageType.Warning); EditorGUILayout.EndScrollView();
            if (GUILayout.Button("备份并应用导入"))
            { try { message = "已导入。原数据未改动；备份：" + WorkspaceLegacyMigration.Apply(plan,replace,palette,settings); plan = null; } catch (Exception e) { message = e.Message; } }
        }
    }
}
