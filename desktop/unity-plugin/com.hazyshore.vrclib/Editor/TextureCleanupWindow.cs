// Unity 原生窗口：先选保护目录，再检查、逐项选择，最后确认移入可恢复的回收区。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class TextureCleanupWindow : EditorWindow
    {
        TextureCleanupSettings settings;
        TextureCleanupReport report;
        readonly HashSet<string> selected = new HashSet<string>();
        Vector2 scroll;
        int filter, page, trashPage, kindFilter;
        string search = "", settingsError;
        [SerializeField] string message = "";
        [SerializeField] bool hadScan;
        bool scanQueued, scanning;
        TextureCleanupReport selectionReport;
        readonly HashSet<string> selectionSnapshot = new HashSet<string>();
        HashSet<string> safePaths;
        bool foldersOpen = true, recycleOpen;
        [SerializeField] bool sceneMode = true;
        string[] batches = Array.Empty<string>();
        static readonly string[] Kinds = { "全部类型", "贴图", "材质", "模型 / 网格", "预制体", "动画", "VRChat 菜单 / 参数", "音频", "视频", "其它内容资源" };
        static readonly string[] ProjectFilters = { "工程候选", "保护 / 已引用", "全部资源" };
        static readonly string[] SceneFilters = { "反选候选", "场景用到", "其它引用 / 保护", "全部资源" };

        [MenuItem("VRC 素材库/工程瘦身", priority = 3)]
        public static void Open()
        {
            var w = GetWindow<TextureCleanupWindow>("工程瘦身");
            w.minSize = new Vector2(740, 600);
            w.Show();
        }
        void OnEnable()
        {
            titleContent = new GUIContent("工程瘦身"); // 更新插件后，已打开的旧窗口也同步名称。
            scanQueued = scanning = false;
            report = null;
            selected.Clear();
            message = hadScan ? "Unity 重载后原扫描清单已失效，请重新扫描；空白不表示没有候选。" : "尚未扫描。请点击下方「扫描场景并反选」；无需进入运行模式。";
            try { settings = TextureCleanup.LoadSettings(); settingsError = null; }
            catch (Exception e) { settingsError = "保护配置读取失败：" + e.Message; }
            ReloadTrash();
        }
        void OnDisable()
        {
            EditorApplication.delayCall -= RunQueuedScan;
            scanQueued = false;
        }
        void ReloadTrash()
        {
            try { batches = Directory.Exists(TextureCleanup.TrashRoot) ? Directory.GetDirectories(TextureCleanup.TrashRoot).Where(p => File.Exists(Path.Combine(p, "manifest.json"))).OrderByDescending(p => p).ToArray() : Array.Empty<string>(); }
            catch (Exception e) { batches = Array.Empty<string>(); message = "回收记录读取失败：" + e.Message; }
        }
        void SaveRules()
        {
            try { TextureCleanup.SaveSettings(settings); report = null; selected.Clear(); message = "保护规则已保存，请重新检查工程。"; }
            catch (Exception e) { settingsError = "保护设置未保存，请重新读取后再操作：" + e.Message; }
        }
        void QueueScan()
        {
            if (scanQueued || scanning) return;
            hadScan = true; report = null; selected.Clear();
            message = "扫描请求已收到，准备读取场景和工程引用…";
            scanQueued = true;
            // 不在 IMGUI 的鼠标/布局事件中加载大量资源，避免导入或 GUI 中断吞掉结果。
            EditorApplication.delayCall += RunQueuedScan;
            Repaint();
        }
        void RunQueuedScan()
        {
            if (!scanQueued) return;
            scanQueued = false;
            Scan();
        }
        void Scan()
        {
            scanning = true; hadScan = true; report = null;
            selected.Clear(); page = 0; message = "正在扫描场景与工程引用…";
            Repaint();
            try
            {
                report = TextureCleanup.Scan(settings, true, null, false, sceneMode, true, sceneMode);
                message = !report.complete ? "检查未完成：" + report.error : report.rows.Any(r => r.candidate)
                    ? "检查完成。候选默认不勾选，请核对后选择。"
                    : "检查完成，候选为 0。请查看下方保留原因，或切换「全部资源」逐项核对。场景与保护根的完整依赖均保留。";
            }
            catch (Exception e)
            {
                report = null;
                message = "扫描失败，未生成可回收清单：" + e.Message;
                Debug.LogException(e);
            }
            finally { scanning = false; EditorUtility.ClearProgressBar(); Repaint(); }
        }
        static string Bytes(long n) => n >= 1024L * 1024 * 1024 ? (n / (1024d * 1024 * 1024)).ToString("0.00") + " GiB" : n >= 1024 * 1024 ? (n / (1024d * 1024)).ToString("0.0") + " MiB" : (n / 1024d).ToString("0.0") + " KiB";
        void OnGUI()
        {
            EditorGUILayout.HelpBox("从全部场景、保护目录和工具 / 配置追踪完整依赖，再找未使用资源组。包含隐藏模型、天空盒、反射和光照；模型内子网格按完整文件处理。仍保留的文件所引用的资源不可回收。", MessageType.Info);
            if (settingsError != null || settings == null)
            {
                EditorGUILayout.HelpBox(settingsError ?? "保护设置不可用", MessageType.Error);
                if (GUILayout.Button("重新读取保护设置")) OnEnable();
                DrawTrash(); // 保护设置损坏也不能挡住已经回收的资源恢复。
                return;
            }
            using (new EditorGUI.DisabledScope(scanQueued || scanning))
            {
                EditorGUI.BeginChangeCheck();
                bool mode = EditorGUILayout.Popup("检查范围", sceneMode ? 0 : 1, new[] { "场景与保护根不可达（未使用资源组）", "保守检查（只列完全无引用的资源）" }) == 0;
                if (EditorGUI.EndChangeCheck())
                {
                    sceneMode = mode; report = null; selected.Clear(); filter = 0; kindFilter = 0; search = "";
                    message = "检查范围已更换，请重新扫描。";
                }
                foldersOpen = EditorGUILayout.Foldout(foldersOpen, "保护文件夹（勾选的目录及子目录不会清理）", true);
                if (foldersOpen)
                {
                    for (int i = 0; i < settings.folders.Count; i++)
                    {
                        var rule = settings.folders[i];
                        using (new EditorGUILayout.HorizontalScope())
                        {
                            EditorGUI.BeginChangeCheck();
                            var enabled = EditorGUILayout.Toggle(rule.enabled, GUILayout.Width(18));
                            var folder = AssetDatabase.LoadAssetAtPath<DefaultAsset>(rule.path);
                            var next = (DefaultAsset)EditorGUILayout.ObjectField(folder, typeof(DefaultAsset), false);
                            bool remove = GUILayout.Button("移除", GUILayout.Width(44));
                            if (EditorGUI.EndChangeCheck())
                            {
                                var path = next == null ? rule.path : AssetDatabase.GetAssetPath(next);
                                if (!enabled || (TextureCleanup.Normalize(path) != null && AssetDatabase.IsValidFolder(path))) { if (next != null) { rule.path = path; rule.guid = AssetDatabase.AssetPathToGUID(path); } rule.enabled = enabled; SaveRules(); }
                                else message = "请选择 Assets 里的文件夹";
                            }
                            if (remove) { settings.folders.RemoveAt(i); SaveRules(); GUIUtility.ExitGUI(); }
                        }
                    }
                    var add = (DefaultAsset)EditorGUILayout.ObjectField("拖入要保护的文件夹", null, typeof(DefaultAsset), false);
                    if (add != null)
                    {
                        var p = AssetDatabase.GetAssetPath(add);
                        if (TextureCleanup.Normalize(p) == null || !AssetDatabase.IsValidFolder(p)) message = "请选择 Assets 里的文件夹";
                        else if (!settings.folders.Any(r => r.path == p)) { settings.folders.Add(new TextureFolderRule { path = p }); SaveRules(); }
                    }
                    EditorGUILayout.LabelField("自动保留工具目录、脚本、着色器、场景、自定义配置和 PSD / PSB / Blender 等可编辑源文件。", EditorStyles.wordWrappedMiniLabel);
                    EditorGUILayout.LabelField("脚本拼接路径或自定义工具动态加载的资源，请额外加入保护目录。", EditorStyles.wordWrappedMiniLabel);
                }
            }
            using (new EditorGUILayout.HorizontalScope())
            {
                using (new EditorGUI.DisabledScope(scanQueued || scanning))
                    if (GUILayout.Button(scanQueued || scanning ? "正在扫描…" : sceneMode ? "扫描场景并反选" : "检查整个工程", GUILayout.Width(180), GUILayout.Height(28))) QueueScan();
                GUILayout.FlexibleSpace();
                int next = EditorGUILayout.Popup(filter, sceneMode ? SceneFilters : ProjectFilters, EditorStyles.toolbarPopup, GUILayout.Width(130));
                if (next != filter) { filter = next; page = 0; }
                var q = GUILayout.TextField(search, EditorStyles.toolbarSearchField, GUILayout.MinWidth(100));
                if (q != search) { search = q; page = 0; }
            }
            int nextKind = EditorGUILayout.Popup("资源类型", kindFilter, Kinds);
            if (nextKind != kindFilter) { kindFilter = nextKind; page = 0; }
            if (EditorApplication.isPlayingOrWillChangePlaymode)
                EditorGUILayout.HelpBox("当前处于运行模式。请退出运行模式后扫描；运行与否不是判断多余资源的依据。", MessageType.Warning);
            if (!string.IsNullOrEmpty(message)) EditorGUILayout.HelpBox(message, report != null && !report.complete ? MessageType.Warning : MessageType.None);
            if (report != null && report.complete)
            {
                var candidates = report.rows.Where(r => r.candidate).ToList();
                var picked = candidates.Where(r => selected.Contains(r.guid)).ToList();
                var safe = SafePaths();
                EditorGUILayout.LabelField((sceneMode ? "场景使用 " + report.sceneResourceCount + " 项资源；" : "") + "工程资源 " + report.rows.Count + " 项；候选 " + candidates.Count + " 项（" + Bytes(candidates.Sum(r => r.bytes)) + "）", EditorStyles.boldLabel);
                EditorGUILayout.LabelField(string.Join("；", candidates.GroupBy(r => r.kind).Select(g => g.Key + " " + g.Count() + " 项 / " + Bytes(g.Sum(r => r.bytes)))), EditorStyles.wordWrappedMiniLabel);
                EditorGUILayout.LabelField("已选 " + picked.Count + " 项（" + Bytes(picked.Sum(r => r.bytes)) + "）", EditorStyles.miniLabel);
                if (report.grouped) EditorGUILayout.LabelField("关联组 " + report.groupCount + " 个；按当前选择可回收 " + safe.Count + " 项；未选关联引用者导致保留 " + (picked.Count - safe.Count) + " 项", EditorStyles.wordWrappedMiniLabel);
                EditorGUILayout.LabelField("保留：场景引用 " + report.rows.Count(r => !r.candidate && r.sceneUsed) + "；其它引用 " + report.rows.Count(r => !r.candidate && !r.sceneUsed && r.otherReferenced) + "；保护 / 其它 " + report.rows.Count(r => !r.candidate && !r.sceneUsed && !r.otherReferenced), EditorStyles.wordWrappedMiniLabel);
                using (new EditorGUILayout.HorizontalScope())
                {
                    if (GUILayout.Button(new GUIContent(sceneMode ? "反选：选择可回收候选" : "选择当前筛选中的候选", "场景、其它工程引用和保护项始终排除，不能强制选择")))
                    {
                        if (sceneMode) { selected.Clear(); filter = 0; kindFilter = 0; page = 0; search = ""; }
                        foreach (var r in (sceneMode ? report.rows : VisibleRows()).Where(CanSelect)) selected.Add(r.guid);
                    }
                    if (GUILayout.Button("清空选择")) selected.Clear();
                    if (report.grouped)
                        using (new EditorGUI.DisabledScope(picked.Count == 0))
                            if (GUILayout.Button(new GUIContent("补全所选关联组", "将同组未使用的预制体、模型、材质、贴图一并勾选；不会包含场景或保护项"))) CompleteSelectedGroups();
                    using (new EditorGUI.DisabledScope(safe.Count == 0)) if (GUILayout.Button("将所选移入回收区…")) Recycle();
                }
                DrawRows();
            }
            else GUILayout.FlexibleSpace();
            DrawTrash();
        }
        bool CanSelect(TextureCleanupRow r) => r.candidate && !r.sceneUsed && !r.otherReferenced;
        void CompleteSelectedGroups()
        {
            var candidates = report.rows.Where(CanSelect).ToList();
            var groups = new HashSet<int>(candidates.Where(r => selected.Contains(r.guid)).Select(r => r.groupId));
            foreach (var row in candidates.Where(r => groups.Contains(r.groupId))) selected.Add(row.guid);
            Repaint();
        }
        HashSet<string> SafePaths()
        {
            if (selectionReport != report || !selectionSnapshot.SetEquals(selected))
            {
                selectionReport = report; selectionSnapshot.Clear(); selectionSnapshot.UnionWith(selected);
                var paths = report.rows.Where(r => CanSelect(r) && selected.Contains(r.guid)).Select(r => r.path);
                safePaths = report.grouped ? report.graph.SafeSelection(paths) : new HashSet<string>(paths);
            }
            return safePaths;
        }
        IEnumerable<TextureCleanupRow> VisibleRows() => report.rows.Where(r => (sceneMode ? filter == 3 || (filter == 0 ? r.candidate : filter == 1 ? r.sceneUsed : !r.candidate && !r.sceneUsed) : filter == 2 || r.candidate == (filter == 0)) && (kindFilter == 0 || r.kind == Kinds[kindFilter]) && (search.Length == 0 || r.path.IndexOf(search, StringComparison.OrdinalIgnoreCase) >= 0));
        void DrawRows()
        {
            var list = VisibleRows().ToList();
            const int perPage = 50;
            page = Mathf.Clamp(page, 0, Math.Max(0, (list.Count - 1) / perPage));
            scroll = EditorGUILayout.BeginScrollView(scroll);
            if (list.Count == 0) EditorGUILayout.HelpBox("当前筛选没有资源。可切换「全部资源」查看保留原因，或清空搜索条件。", MessageType.Info);
            foreach (var row in list.Skip(page * perPage).Take(perPage))
            {
                using (new EditorGUILayout.HorizontalScope(EditorStyles.helpBox))
                {
                    using (new EditorGUI.DisabledScope(!CanSelect(row)))
                    {
                        var check = EditorGUILayout.Toggle(selected.Contains(row.guid), GUILayout.Width(18));
                        if (CanSelect(row)) { if (check) selected.Add(row.guid); else selected.Remove(row.guid); }
                    }
                    GUILayout.Label(AssetDatabase.GetCachedIcon(row.path), GUILayout.Width(44), GUILayout.Height(44));
                    using (new EditorGUILayout.VerticalScope(GUILayout.MinWidth(0), GUILayout.ExpandWidth(true)))
                    {
                        var style = new GUIStyle(EditorStyles.linkLabel) { wordWrap = true };
                        if (GUILayout.Button(new GUIContent(row.path, row.path), style, GUILayout.MinWidth(0))) { var obj = AssetDatabase.LoadMainAssetAtPath(row.path); Selection.activeObject = obj; EditorGUIUtility.PingObject(obj); }
                        EditorGUILayout.LabelField(row.kind + (row.groupSize > 1 ? " · 关联组 " + row.groupId + " / " + row.groupSize + " 项" : "") + " · " + row.reason, EditorStyles.wordWrappedMiniLabel);
                    }
                    GUILayout.Label(Bytes(row.bytes), GUILayout.Width(84));
                }
            }
            EditorGUILayout.EndScrollView();
            using (new EditorGUILayout.HorizontalScope())
            {
                using (new EditorGUI.DisabledScope(page == 0)) if (GUILayout.Button("上一页")) { page--; scroll = Vector2.zero; }
                GUILayout.Label((page + 1) + " / " + Math.Max(1, (list.Count + perPage - 1) / perPage), GUILayout.Width(80));
                using (new EditorGUI.DisabledScope((page + 1) * perPage >= list.Count)) if (GUILayout.Button("下一页")) { page++; scroll = Vector2.zero; }
            }
        }
        void Recycle()
        {
            int n = report.rows.Count(r => CanSelect(r) && selected.Contains(r.guid));
            var scope = report.sceneMode ? "按场景「" + report.sceneNames + "」重新检查。" : "重新检查全部工程引用。";
            var backup = report.grouped ? "整批源文件与 .meta 完成备份、再次检查后才回收；中途失败自动恢复。可在窗口底部恢复整组。" : "源文件与 .meta 逐项备份成功后才回收，可在窗口底部恢复。";
            if (!EditorUtility.DisplayDialog("回收所选资源", "已选 " + n + " 项，按当前引用边界可回收 " + SafePaths().Count + " 项。" + scope + "场景 / 保护根、仍保留的文件所引用的项和已变化文件都会保留。\n\n" + backup + "模型文件不拆子资源。\n\n回收区：" + TextureCleanup.TrashRoot, "重新检查并回收", "取消")) return;
            try { ShowResult(TextureCleanup.Recycle(report, selected, settings), "已回收"); report = null; selected.Clear(); }
            catch (Exception e) { message = "未完成回收：" + e.Message; }
            message += "\n请重新扫描查看最新引用状态；回收记录可恢复原文件和 GUID。";
            ReloadTrash();
        }
        void ShowResult(TextureCleanupResult result, string verb)
        {
            message = verb + " " + result.done + " 项，跳过 / 失败 " + result.skipped + " 项。";
            if (result.errors.Count > 0) message += "\n" + string.Join("\n", result.errors.Take(5));
        }
        void DrawTrash()
        {
            recycleOpen = EditorGUILayout.Foldout(recycleOpen, "回收记录（不会自动清空）", true);
            if (!recycleOpen) return;
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("刷新记录")) ReloadTrash();
                if (GUILayout.Button("打开回收区") && Directory.Exists(TextureCleanup.TrashRoot)) EditorUtility.RevealInFinder(TextureCleanup.TrashRoot);
            }
            trashPage = Mathf.Clamp(trashPage, 0, Math.Max(0, (batches.Length - 1) / 10));
            using (new EditorGUILayout.HorizontalScope())
            {
                using (new EditorGUI.DisabledScope(trashPage == 0)) if (GUILayout.Button("较新记录")) trashPage--;
                GUILayout.Label((trashPage + 1) + " / " + Math.Max(1, (batches.Length + 9) / 10), GUILayout.Width(65));
                using (new EditorGUI.DisabledScope((trashPage + 1) * 10 >= batches.Length)) if (GUILayout.Button("较早记录")) trashPage++;
            }
            foreach (var directory in batches.Skip(trashPage * 10).Take(10))
            {
                try
                {
                    var batch = TextureCleanup.ReadBatch(directory);
                    int pending = batch.entries.Count(e => e.state != "restored");
                    using (new EditorGUILayout.HorizontalScope())
                    {
                        GUILayout.Label(batch.time + " · " + pending + " 项未恢复", EditorStyles.miniLabel);
                        using (new EditorGUI.DisabledScope(pending == 0))
                            if (GUILayout.Button("恢复", GUILayout.Width(55)) && EditorUtility.DisplayDialog("恢复资源", "恢复此批源文件和原始 .meta 到原位置。不同的同名文件或冲突的 GUID 不会覆盖。", "恢复", "取消"))
                            { ShowResult(TextureCleanup.Restore(directory), "已恢复"); report = null; selected.Clear(); }
                    }
                }
                catch (Exception e) { EditorGUILayout.LabelField(Path.GetFileName(directory) + "：" + e.Message, EditorStyles.wordWrappedMiniLabel); }
            }
        }
    }
}
