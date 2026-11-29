// 在 Project 窗口里标出工程瘦身认为没用到的资源（0.132.0，用户要的）：文件后面一个「未用」标签、整行淡淡着色；
// 整个文件夹都没用到的标「未用」，只有一部分没用到的标「部分 N」。列表视图和大图标视图都画。
// 标记按最近一次扫描算（Unity 窗口或桌面版发起的都算），存在 Library/VrcLibrary/cleanup-marks.json，Unity 重开也还在；
// 改过工程后要重新扫描才准。菜单「VRC 素材库 → 在 Project 窗口标记未用资源」或工程瘦身窗口里开关。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class CleanupMarkFile { public long time; public List<string> unused = new List<string>(); public List<string> folders = new List<string>(); public List<int> folderUnused = new List<int>(), folderTotal = new List<int>(); }

    [InitializeOnLoad]
    internal static class CleanupMarks
    {
        const string Pref = "vrclib.cleanup.projectMarks";
        const string Menu = "VRC 素材库/在 Project 窗口标记未用资源";
        static readonly HashSet<string> unused = new HashSet<string>();            // 候选资源的 GUID
        static readonly Dictionary<string, Vector2Int> folders = new Dictionary<string, Vector2Int>(); // 文件夹 GUID → (候选数, 内容资源总数)
        static GUIStyle badge;
        internal static long Time { get; private set; }
        internal static bool Enabled { get => EditorPrefs.GetBool(Pref, true); set { EditorPrefs.SetBool(Pref, value); EditorApplication.RepaintProjectWindow(); } }
        internal static bool Has => Time > 0;
        static string FilePath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "cleanup-marks.json"));

        static CleanupMarks()
        {
            Load();
            EditorApplication.projectWindowItemOnGUI += Draw;
        }

        // 外观装饰先绘制，扫描标记最后叠上，避免文件夹图标盖住「未用」标签。
        internal static void DrawAfterDecorations()
        {
            EditorApplication.projectWindowItemOnGUI -= Draw;
            EditorApplication.projectWindowItemOnGUI += Draw;
        }

        [MenuItem(Menu, priority = 4)] static void ToggleMenu() => Enabled = !Enabled;
        [MenuItem(Menu, true)] static bool ToggleCheck() { UnityEditor.Menu.SetChecked(Menu, Enabled); return true; }

        // 扫描完成后调用：只认完整的扫描结果
        internal static void Set(TextureCleanupReport report)
        {
            if (report == null || !report.complete) return;
            var file = new CleanupMarkFile { time = DateTimeOffset.UtcNow.ToUnixTimeSeconds() };
            var stats = new Dictionary<string, Vector2Int>(StringComparer.OrdinalIgnoreCase);
            foreach (var r in report.rows)
            {
                if (r.candidate) file.unused.Add(r.guid);
                for (var dir = Path.GetDirectoryName(r.path)?.Replace('\\', '/'); !string.IsNullOrEmpty(dir) && dir != "Assets"; dir = Path.GetDirectoryName(dir)?.Replace('\\', '/'))
                {
                    stats.TryGetValue(dir, out var v);
                    stats[dir] = new Vector2Int(v.x + (r.candidate ? 1 : 0), v.y + 1);
                }
            }
            foreach (var kv in stats.Where(kv => kv.Value.x > 0))
            {
                var g = AssetDatabase.AssetPathToGUID(kv.Key);
                if (string.IsNullOrEmpty(g)) continue;
                file.folders.Add(g); file.folderUnused.Add(kv.Value.x); file.folderTotal.Add(kv.Value.y);
            }
            try
            {
                Directory.CreateDirectory(Path.GetDirectoryName(FilePath));
                File.WriteAllText(FilePath, JsonUtility.ToJson(file));
            }
            catch (Exception e) { Debug.LogWarning("[VRC 素材库] 保存 Project 窗口标记失败：" + e.Message); }
            Apply(file);
        }

        // 测试用：这个资源 / 文件夹现在的标记
        internal static string MarkOf(string guid) => unused.Contains(guid) ? "未用" : folders.TryGetValue(guid, out var v) ? (v.x >= v.y ? "未用" : "部分 " + v.x) : "";

        internal static void Clear()
        {
            try { if (File.Exists(FilePath)) File.Delete(FilePath); } catch { /* 删不掉下次扫描会覆盖 */ }
            Apply(new CleanupMarkFile());
        }

        static void Load()
        {
            try { if (File.Exists(FilePath)) Apply(JsonUtility.FromJson<CleanupMarkFile>(File.ReadAllText(FilePath))); }
            catch { Apply(new CleanupMarkFile()); }
        }

        static void Apply(CleanupMarkFile f)
        {
            unused.Clear(); folders.Clear();
            if (f != null)
            {
                Time = f.time;
                unused.UnionWith(f.unused);
                for (int i = 0; i < f.folders.Count && i < f.folderUnused.Count && i < f.folderTotal.Count; i++) folders[f.folders[i]] = new Vector2Int(f.folderUnused[i], f.folderTotal[i]);
            }
            else Time = 0;
            EditorApplication.RepaintProjectWindow();
        }

        static readonly Color Unused = new Color(0.95f, 0.45f, 0.2f), Partial = new Color(0.9f, 0.7f, 0.2f);

        static void Draw(string guid, Rect rect)
        {
            if (!Enabled || Time == 0 || Event.current.type != EventType.Repaint) return;
            string text; Color color; bool row;
            if (unused.Contains(guid)) { text = "未用"; color = Unused; row = true; }
            else if (folders.TryGetValue(guid, out var v)) { bool all = v.x >= v.y; text = all ? "未用" : "部分 " + v.x; color = all ? Unused : Partial; row = all; }
            else return;
            if (badge == null) badge = new GUIStyle(EditorStyles.miniLabel) { alignment = TextAnchor.MiddleCenter, fontSize = 9, fontStyle = FontStyle.Bold, padding = new RectOffset(3, 3, 0, 0) };
            badge.normal.textColor = Color.white;
            var size = badge.CalcSize(new GUIContent(text));
            Rect r;
            if (rect.height > 22) // 大图标视图：贴在图标左下角
            {
                var icon = new Rect(rect.x, rect.y, rect.width, rect.width);
                r = new Rect(icon.x + 2, icon.yMax - 15, size.x, 13);
            }
            else // 列表 / 树：整行淡色，标签靠右
            {
                if (row) EditorGUI.DrawRect(rect, new Color(color.r, color.g, color.b, 0.12f));
                r = new Rect(rect.xMax - size.x - 4, rect.y + (rect.height - 13) / 2, size.x, 13);
            }
            EditorGUI.DrawRect(r, new Color(color.r * 0.85f, color.g * 0.85f, color.b * 0.85f, 0.95f));
            GUI.Label(r, text, badge);
        }
    }
}
