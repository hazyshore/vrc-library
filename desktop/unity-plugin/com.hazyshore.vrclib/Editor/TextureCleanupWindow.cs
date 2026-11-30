// Unity 里的「工程瘦身」窗口（0.131.0 用 UI Toolkit 重做，样式在 TextureCleanupWindow.uss，和桌面版面板同一套样子）：
// 左边栏是检查范围、保护文件夹和回收记录；右边是概览、筛选栏、大图网格（可切列表）和底部的回收按钮。
// 扫描、勾选、按引用边界算可回收、回收前确认、恢复的逻辑和以前一样；缩略图来自 CleanupPreviews（和桌面版共用缓存）。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.UIElements;
using UnityEngine;
using UnityEngine.UIElements;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class TextureCleanupWindow : EditorWindow
    {
        TextureCleanupSettings settings;
        TextureCleanupReport report;
        readonly HashSet<string> selected = new HashSet<string>();
        int filter, page, trashPage, kindFilter;
        string search = "", settingsError;
        [SerializeField] string message = "";
        [SerializeField] bool hadScan;
        [SerializeField] bool grid = true, sideOpen = true;
        [SerializeField] float tileSize = 150;
        bool scanQueued, scanning;
        TextureCleanupReport selectionReport;
        readonly HashSet<string> selectionSnapshot = new HashSet<string>();
        HashSet<string> safePaths;
        [SerializeField] bool sceneMode = true;
        string[] batches = Array.Empty<string>();
        static readonly string[] Kinds = { "全部类型", "贴图", "材质", "模型 / 网格", "预制体", "动画", "VRChat 菜单 / 参数", "音频", "视频", "其它内容资源" };
        static readonly string[] ProjectFilters = { "工程候选", "保护 / 已引用", "全部资源" };
        static readonly string[] SceneFilters = { "可回收候选", "场景在用", "其它保留", "全部资源" };
        const int PerPage = 120;

        // 界面元素（CreateGUI 里建；批处理模式下可能没有，逻辑方法不依赖它们）
        VisualElement side, rulesBox, batchBox, cardsBox, segBox, content, pager, noteBox;
        Label scenesLabel, kindsLabel, selLabel, pageLabel;
        Button scanBtn, recycleBtn, groupBtn, pickBtn, clearBtn, prevBtn, nextBtn, viewBtn;
        DropdownField kindField, modeField;
        ToolbarSearchField searchField;
        Slider size;
        readonly Dictionary<string, Texture2D> thumbs = new Dictionary<string, Texture2D>();
        bool previewVisible;
        readonly Dictionary<string, Image> shown = new Dictionary<string, Image>();
        // 文件夹树（0.132.0）：勾文件夹 = 勾上里面所有可回收的；点文件夹名 = 网格只看这个文件夹
        internal sealed class FolderNode { public string path, name; public int cand, total; public long bytes; public List<FolderNode> children = new List<FolderNode>(); }
        string folderFilter = "";
        [SerializeField] bool treeOnlyCand = true, sideTree = true;
        TreeView tree;
        TextureCleanupReport treeFor;
        bool treeOnlyFor;
        VisualElement treePane, settingsPane;
        Label folderChip, marksLabel;
        Button folderClear, tabTree, tabSettings;
        Dictionary<string, int> folderSelected = new Dictionary<string, int>(StringComparer.OrdinalIgnoreCase);

        [MenuItem("VRC 素材库/工程瘦身", priority = 3)]
        public static void Open()
        {
            var w = GetWindow<TextureCleanupWindow>("工程瘦身");
            w.minSize = new Vector2(860, 600);
            w.Show();
        }
        void OnEnable()
        {
            titleContent = new GUIContent("工程瘦身"); // 更新插件后，已打开的旧窗口也同步名称。
            scanQueued = scanning = false;
            report = null;
            selected.Clear();
            message = hadScan ? "Unity 重载后原扫描清单已失效，请重新扫描；空白不表示没有候选。" : "尚未扫描。点右上角「扫描场景并反选」；无需进入运行模式。";
            try { settings = TextureCleanup.LoadSettings(); settingsError = null; }
            catch (Exception e) { settingsError = "保护配置读取失败：" + e.Message; }
            ReloadTrash();
            CleanupPreviews.Ready += OnPreview;
            Refresh();
        }
        void OnDisable()
        {
            EditorApplication.delayCall -= RunQueuedScan;
            scanQueued = false;
            CleanupPreviews.Ready -= OnPreview;
            CleanupPreviews.SetVisible(GetInstanceID(), null);
            ClearThumbs();
        }
        void OnBecameVisible() => previewVisible = true;

        void OnBecameInvisible()
        {
            previewVisible = false;
            CleanupPreviews.SetVisible(GetInstanceID(), null);
        }

        void RequestVisibleThumbs()
        {
            if (!previewVisible) return;
            var viewport = ((ScrollView)content).contentViewport.worldBound;
            var visible = new HashSet<string>();
            foreach (var entry in shown)
                if (entry.Value.worldBound.Overlaps(viewport) && !thumbs.ContainsKey(entry.Key))
                    visible.Add(entry.Key);
            CleanupPreviews.SetVisible(GetInstanceID(), visible);
        }

        void ClearThumbs()
        {
            foreach (var t in thumbs.Values) if (t != null) DestroyImmediate(t);
            thumbs.Clear(); shown.Clear();
        }
        void ReloadTrash()
        {
            try { batches = Directory.Exists(TextureCleanup.TrashRoot) ? Directory.GetDirectories(TextureCleanup.TrashRoot).Where(p => File.Exists(Path.Combine(p, "manifest.json"))).OrderByDescending(p => p).ToArray() : Array.Empty<string>(); }
            catch (Exception e) { batches = Array.Empty<string>(); message = "回收记录读取失败：" + e.Message; }
        }
        void SaveRules()
        {
            try { TextureCleanup.SaveSettings(settings); report = null; selected.Clear(); message = "保护规则已保存，请重新扫描。"; }
            catch (Exception e) { settingsError = "保护设置未保存，请重新读取后再操作：" + e.Message; }
            Refresh();
        }
        void QueueScan()
        {
            if (scanQueued || scanning) return;
            hadScan = true; report = null; selected.Clear();
            ClearThumbs();
            message = "扫描请求已收到，准备读取场景和工程引用…";
            scanQueued = true;
            // 不在界面事件里直接加载大量资源，避免导入或界面中断吞掉结果。
            EditorApplication.delayCall += RunQueuedScan;
            Refresh();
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
            Refresh();
            try
            {
                report = TextureCleanup.Scan(settings, true, null, false, sceneMode, true, sceneMode);
                CleanupMarks.Set(report);
                message = !report.complete ? "检查未完成：" + report.error : report.rows.Any(r => r.candidate)
                    ? "检查完成。候选默认不勾选，请核对后选择。"
                    : "检查完成，候选为 0。可以切到「全部资源」看每项的保留原因。场景与保护根的完整依赖均保留。";
            }
            catch (Exception e)
            {
                report = null;
                message = "扫描失败，未生成可回收清单：" + e.Message;
                Debug.LogException(e);
            }
            finally { scanning = false; EditorUtility.ClearProgressBar(); Refresh(); }
        }
        static string Bytes(long n) => n >= 1024L * 1024 * 1024 ? (n / (1024d * 1024 * 1024)).ToString("0.00") + " GiB" : n >= 1024 * 1024 ? (n / (1024d * 1024)).ToString("0.0") + " MiB" : (n / 1024d).ToString("0.0") + " KiB";

        bool CanSelect(TextureCleanupRow r) => r.candidate && !r.sceneUsed && !r.otherReferenced;
        void CompleteSelectedGroups()
        {
            var candidates = report.rows.Where(CanSelect).ToList();
            var groups = new HashSet<int>(candidates.Where(r => selected.Contains(r.guid)).Select(r => r.groupId));
            foreach (var row in candidates.Where(r => groups.Contains(r.groupId))) selected.Add(row.guid);
            Refresh();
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
        IEnumerable<TextureCleanupRow> VisibleRows() => report.rows.Where(r => (sceneMode ? filter == 3 || (filter == 0 ? r.candidate : filter == 1 ? r.sceneUsed : !r.candidate && !r.sceneUsed) : filter == 2 || r.candidate == (filter == 0)) && (kindFilter == 0 || r.kind == Kinds[kindFilter]) && (search.Length == 0 || r.path.IndexOf(search, StringComparison.OrdinalIgnoreCase) >= 0) && (folderFilter.Length == 0 || r.path.StartsWith(folderFilter + "/", StringComparison.OrdinalIgnoreCase)));
        void Recycle()
        {
            int n = report.rows.Count(r => CanSelect(r) && selected.Contains(r.guid));
            var scope = report.sceneMode ? "按场景「" + report.sceneNames + "」重新检查。" : "重新检查全部工程引用。";
            var backup = report.grouped ? "整批源文件与 .meta 完成备份、再次检查后才回收；中途失败自动恢复。可在左边栏「回收记录」恢复整组。" : "源文件与 .meta 逐项备份成功后才回收，可在左边栏「回收记录」恢复。";
            if (!EditorUtility.DisplayDialog("回收所选资源", "已选 " + n + " 项，按当前引用边界可回收 " + SafePaths().Count + " 项。" + scope + "场景 / 保护根、仍保留的文件所引用的项和已变化文件都会保留。\n\n" + backup + "模型文件不拆子资源。\n\n回收区：" + TextureCleanup.TrashRoot, "重新检查并回收", "取消")) return;
            try { ShowResult(TextureCleanup.Recycle(report, selected, settings), "已回收"); report = null; selected.Clear(); }
            catch (Exception e) { message = "未完成回收：" + e.Message; }
            message += "\n请重新扫描查看最新引用状态；回收记录可恢复原文件和 GUID。";
            ReloadTrash();
            Refresh();
        }
        void ShowResult(TextureCleanupResult result, string verb)
        {
            message = verb + " " + result.done + " 项，跳过 / 失败 " + result.skipped + " 项。";
            if (result.errors.Count > 0) message += "\n" + string.Join("\n", result.errors.Take(5));
        }

        /* ---------- 界面 ---------- */

        static VisualElement El(string cls, params VisualElement[] children)
        {
            var e = new VisualElement();
            foreach (var c in cls.Split(' ')) if (c.Length > 0) e.AddToClassList(c);
            foreach (var c in children) e.Add(c);
            return e;
        }
        static Label Text(string text, string cls) { var l = new Label(text); foreach (var c in cls.Split(' ')) if (c.Length > 0) l.AddToClassList(c); return l; }
        static Button Btn(string text, Action click, string cls = "btn") { var b = new Button(click) { text = text }; foreach (var c in cls.Split(' ')) if (c.Length > 0) b.AddToClassList(c); return b; }

        void CreateGUI()
        {
            var root = rootVisualElement;
            root.Clear();
            var sheet = AssetDatabase.LoadAssetAtPath<StyleSheet>("Packages/com.hazyshore.vrclib/Editor/TextureCleanupWindow.uss");
            if (sheet != null) root.styleSheets.Add(sheet);
            var frame = El("root");
            root.Add(frame);

            // 左边栏：检查范围、保护文件夹、回收记录
            var sideScroll = new ScrollView(); sideScroll.AddToClassList("side-scroll");
            tabTree = Btn("文件夹", () => { sideTree = true; Refresh(); }, "");
            tabSettings = Btn("设置与恢复", () => { sideTree = false; Refresh(); }, "");
            settingsPane = sideScroll;
            treePane = BuildTreePane();
            side = El("side", El("seg side-tabs", tabTree, tabSettings), treePane, sideScroll);
            sideScroll.Add(Text("检查范围", "side-title"));
            modeField = new DropdownField(new List<string> { "场景与保护根不可达（未使用资源组）", "保守检查（只列完全无引用的资源）" }, sceneMode ? 0 : 1);
            modeField.RegisterValueChangedCallback(e =>
            {
                var mode = modeField.index == 0;
                if (mode == sceneMode) return;
                sceneMode = mode; report = null; selected.Clear(); filter = 0; kindFilter = 0; search = ""; page = 0;
                message = "检查范围已更换，请重新扫描。";
                Refresh();
            });
            sideScroll.Add(modeField);
            sideScroll.Add(Text("保护文件夹（里面的东西不会清理）", "side-title"));
            rulesBox = El("");
            sideScroll.Add(rulesBox);
            var add = new ObjectField("拖入要保护的文件夹") { objectType = typeof(DefaultAsset), allowSceneObjects = false };
            add.RegisterValueChangedCallback(e =>
            {
                if (e.newValue == null) return;
                var p = AssetDatabase.GetAssetPath(e.newValue);
                add.SetValueWithoutNotify(null);
                if (TextureCleanup.Normalize(p) == null || !AssetDatabase.IsValidFolder(p)) { message = "请选择 Assets 里的文件夹"; Refresh(); }
                else if (!settings.folders.Any(r => r.path == p)) { settings.folders.Add(new TextureFolderRule { path = p }); SaveRules(); }
            });
            sideScroll.Add(add);
            sideScroll.Add(Text("自动保留工具目录、脚本、着色器、场景、自定义配置和 PSD / PSB / Blender 等可编辑源文件。脚本拼接路径或自定义工具动态加载的资源，请额外加入保护目录。", "side-hint"));
            sideScroll.Add(Text("回收记录（不会自动清空）", "side-title"));
            sideScroll.Add(El("bar", Btn("刷新", () => { ReloadTrash(); Refresh(); }), Btn("打开回收区", () => { if (Directory.Exists(TextureCleanup.TrashRoot)) EditorUtility.RevealInFinder(TextureCleanup.TrashRoot); })));
            batchBox = El("");
            sideScroll.Add(batchBox);
            frame.Add(side);

            // 右边：标题、提示、概览、筛选、网格、底栏
            var main = El("main");
            viewBtn = Btn("", () => { grid = !grid; Refresh(); });
            scanBtn = Btn("扫描场景并反选", QueueScan, "btn primary");
            scenesLabel = Text("", "scenes");
            main.Add(El("head", Btn("☰", () => { sideOpen = !sideOpen; Refresh(); }), Text("工程瘦身", "title"), scenesLabel, El("spacer"), scanBtn));
            noteBox = El("notes");
            main.Add(noteBox);
            cardsBox = El("cards");
            main.Add(cardsBox);
            kindsLabel = Text("", "kinds");
            main.Add(kindsLabel);
            segBox = El("seg");
            kindField = new DropdownField(Kinds.ToList(), kindFilter);
            kindField.RegisterValueChangedCallback(e => { kindFilter = Math.Max(0, kindField.index); page = 0; Refresh(); });
            searchField = new ToolbarSearchField();
            searchField.RegisterValueChangedCallback(e => { search = e.newValue ?? ""; page = 0; Refresh(); });
            size = new Slider(96, 256) { value = tileSize, tooltip = "图的大小" };
            size.RegisterValueChangedCallback(e => { tileSize = e.newValue; if (grid) Refresh(); });
            pickBtn = Btn("全选候选", () =>
            {
                if (report == null) return;
                foreach (var r in VisibleRows().Where(CanSelect)) selected.Add(r.guid);
                Refresh();
            });
            groupBtn = Btn("补全关联组", CompleteSelectedGroups);
            clearBtn = Btn("清空选择", () => { selected.Clear(); Refresh(); });
            main.Add(El("bar", segBox, kindField, searchField, size, viewBtn, pickBtn, groupBtn, clearBtn));
            folderChip = Text("", "folder-chip");
            folderClear = Btn("✕ 看全部文件夹", () => { folderFilter = ""; tree?.ClearSelection(); page = 0; Refresh(); }, "");
            main.Add(El("bar folder-bar", folderChip, folderClear));
            var scroll = new ScrollView(); scroll.AddToClassList("content");
            content = scroll;
            scroll.schedule.Execute(RequestVisibleThumbs).Every(120);
            main.Add(scroll);
            pageLabel = new Label();
            prevBtn = Btn("上一页", () => { page--; Refresh(); ((ScrollView)content).scrollOffset = Vector2.zero; });
            nextBtn = Btn("下一页", () => { page++; Refresh(); ((ScrollView)content).scrollOffset = Vector2.zero; });
            pager = El("pager", prevBtn, pageLabel, nextBtn);
            main.Add(pager);
            selLabel = Text("", "sel-text");
            recycleBtn = Btn("回收所选…", Recycle, "btn primary");
            main.Add(El("foot", selLabel, recycleBtn));
            frame.Add(main);
            Refresh();
        }

        void Refresh()
        {
            if (side == null) return; // 还没建界面（批处理模式）
            side.EnableInClassList("hidden", !sideOpen);
            modeField.SetValueWithoutNotify(modeField.choices[sceneMode ? 0 : 1]);
            modeField.SetEnabled(!scanQueued && !scanning);
            scanBtn.text = scanQueued || scanning ? "正在扫描…" : sceneMode ? "扫描场景并反选" : "检查整个工程";
            scanBtn.SetEnabled(!scanQueued && !scanning && settings != null && settingsError == null);
            viewBtn.text = grid ? "列表" : "大图";
            RefreshRules();
            RefreshTrash();
            tabTree.EnableInClassList("on", sideTree); tabSettings.EnableInClassList("on", !sideTree);
            treePane.style.display = sideTree ? DisplayStyle.Flex : DisplayStyle.None;
            settingsPane.style.display = sideTree ? DisplayStyle.None : DisplayStyle.Flex;
            RefreshTree();
            folderChip.parent.style.display = report != null && report.complete && folderFilter.Length > 0 ? DisplayStyle.Flex : DisplayStyle.None;
            folderChip.text = "只看文件夹：" + folderFilter;

            noteBox.Clear();
            if (settingsError != null) noteBox.Add(Note(settingsError, "bad"));
            if (EditorApplication.isPlayingOrWillChangePlaymode) noteBox.Add(Note("当前处于运行模式。请退出运行模式后扫描；运行与否不是判断多余资源的依据。", "warn"));
            if (!string.IsNullOrEmpty(message)) noteBox.Add(Note(message, report != null && !report.complete ? "warn" : ""));

            var ok = report != null && report.complete;
            cardsBox.Clear(); segBox.Clear(); content.Clear(); shown.Clear();
            scenesLabel.text = ok && report.sceneMode ? "按场景：" + report.sceneNames : "";
            foreach (var e in new VisualElement[] { segBox, kindField, searchField, size, viewBtn, pickBtn, groupBtn, clearBtn, pager, recycleBtn }) e.style.display = ok ? DisplayStyle.Flex : DisplayStyle.None;
            size.style.display = ok && grid ? DisplayStyle.Flex : DisplayStyle.None;
            if (!ok)
            {
                CleanupPreviews.SetVisible(GetInstanceID(), null);
                kindsLabel.text = ""; selLabel.text = "";
                content.Add(Text(scanQueued || scanning ? "正在扫描，Unity 上方有进度条…" : "保存场景、退出运行模式，然后点右上角「扫描场景并反选」。\n从所有场景、隐藏的模型、天空盒和光照、保护目录、脚本与配置出发追踪引用，追踪不到的贴图、材质、模型、预制体、动画等列为候选。", "empty"));
                return;
            }
            var candidates = report.rows.Where(r => r.candidate).ToList();
            var picked = candidates.Where(r => selected.Contains(r.guid)).ToList();
            var safe = SafePaths();
            cardsBox.Add(Stat("可回收候选", candidates.Count.ToString(), Bytes(candidates.Sum(r => r.bytes))));
            if (report.grouped) cardsBox.Add(Stat("关联组", report.groupCount.ToString(), "互相引用的候选"));
            cardsBox.Add(Stat("场景在用", report.rows.Count(r => !r.candidate && r.sceneUsed).ToString(), report.sceneMode ? "场景使用 " + report.sceneResourceCount + " 项" : ""));
            cardsBox.Add(Stat("其它保留", report.rows.Count(r => !r.candidate && !r.sceneUsed).ToString(), "引用 " + report.rows.Count(r => !r.candidate && !r.sceneUsed && r.otherReferenced) + " · 保护 / 其它 " + report.rows.Count(r => !r.candidate && !r.sceneUsed && !r.otherReferenced)));
            kindsLabel.text = "候选：" + string.Join("；", candidates.GroupBy(r => r.kind).OrderByDescending(g => g.Sum(r => r.bytes)).Select(g => g.Key + " " + g.Count() + " 项 / " + Bytes(g.Sum(r => r.bytes))));

            var names = sceneMode ? SceneFilters : ProjectFilters;
            for (int i = 0; i < names.Length; i++)
            {
                int k = i;
                var b = Btn(names[i], () => { filter = k; page = 0; Refresh(); }, "");
                b.EnableInClassList("on", filter == i);
                segBox.Add(b);
            }
            kindField.SetValueWithoutNotify(Kinds[kindFilter]);
            pickBtn.text = sceneMode && filter == 0 && kindFilter == 0 && search.Length == 0 && folderFilter.Length == 0 ? "全选候选" : "全选筛选出的候选";
            groupBtn.style.display = report.grouped ? DisplayStyle.Flex : DisplayStyle.None;
            groupBtn.SetEnabled(picked.Count > 0);
            clearBtn.SetEnabled(selected.Count > 0);

            var list = VisibleRows().ToList();
            int pages = Math.Max(1, (list.Count + PerPage - 1) / PerPage);
            page = Mathf.Clamp(page, 0, pages - 1);
            pageLabel.text = (page + 1) + " / " + pages + "（" + list.Count + " 项）";
            prevBtn.SetEnabled(page > 0); nextBtn.SetEnabled(page + 1 < pages);
            pager.style.display = pages > 1 ? DisplayStyle.Flex : DisplayStyle.None;
            var held = new HashSet<string>(picked.Where(r => !safe.Contains(r.path)).Select(r => r.guid));
            var pageRows = list.Skip(page * PerPage).Take(PerPage).ToList();
            if (pageRows.Count == 0) content.Add(Text("当前筛选没有资源。可切到「全部资源」看保留原因，或清空搜索。", "empty"));
            var box = grid ? El("grid") : El("");
            foreach (var row in pageRows) box.Add(grid ? Tile(row, held.Contains(row.guid)) : Row(row, held.Contains(row.guid)));
            content.Add(box);

            var safeBytes = report.rows.Where(r => safe.Contains(r.path)).Sum(r => r.bytes);
            selLabel.text = picked.Count == 0 ? "勾选要回收的候选；同一关联组的资源互相引用，最好一起选。"
                : "已选 " + picked.Count + " 项 · " + Bytes(picked.Sum(r => r.bytes)) + "\n按引用边界可回收 " + safe.Count + " 项 · " + Bytes(safeBytes) + (held.Count > 0 ? "；" + held.Count + " 项被没选的候选引用，会保留（可以点「补全关联组」）" : "");
            recycleBtn.SetEnabled(safe.Count > 0);
        }

        VisualElement BuildTreePane()
        {
            var only = new Toggle("只显示有可回收的") { value = treeOnlyCand };
            only.RegisterValueChangedCallback(e => { treeOnlyCand = e.newValue; treeFor = null; Refresh(); });
            var marks = new Toggle("在 Project 窗口标记未用") { value = CleanupMarks.Enabled, tooltip = "Project 窗口里没用到的文件标「未用」，文件夹标「未用」或「部分 N」（按最近一次扫描）" };
            marks.RegisterValueChangedCallback(e => { CleanupMarks.Enabled = e.newValue; Refresh(); });
            marksLabel = Text("", "side-hint");
            tree = new TreeView { fixedItemHeight = 22, selectionType = SelectionType.Single };
            tree.AddToClassList("folder-tree");
            tree.makeItem = () =>
            {
                var check = new Toggle(); check.AddToClassList("tree-check");
                check.RegisterValueChangedCallback(e => { if (check.userData is FolderNode n) PickFolder(n, e.newValue); });
                var line = El("tree-row", check, Text("", "tree-name"), Text("", "tree-stat"));
                return line;
            };
            tree.bindItem = (e, i) =>
            {
                var n = tree.GetItemDataForIndex<FolderNode>(i);
                var check = e.Q<Toggle>();
                check.userData = n;
                folderSelected.TryGetValue(n.path, out var sel);
                check.SetValueWithoutNotify(n.cand > 0 && sel >= n.cand);
                check.showMixedValue = sel > 0 && sel < n.cand;
                check.SetEnabled(n.cand > 0);
                var labels = e.Query<Label>().ToList();
                labels[0].text = n.name;
                labels[1].text = n.cand > 0 ? n.cand + " · " + Bytes(n.bytes) : "—";
                e.EnableInClassList("none", n.cand == 0);
                e.tooltip = n.path + "\n可回收 " + n.cand + " 项（" + Bytes(n.bytes) + "），内容资源共 " + n.total + " 项" + (sel > 0 ? "\n已选 " + sel + " 项" : "") + "\n勾选：选上里面所有可回收的；点名字：只看这个文件夹";
            };
            tree.selectionChanged += items =>
            {
                var n = items.OfType<FolderNode>().FirstOrDefault();
                folderFilter = n?.path ?? ""; page = 0; Refresh();
            };
            var pane = El("tree-pane", El("tree-tools", only, marks, marksLabel, Btn("清除 Project 窗口里的标记", () => { CleanupMarks.Clear(); Refresh(); }, "")), tree);
            return pane;
        }

        // 勾 / 取消一个文件夹：里面所有能选的候选一起
        void PickFolder(FolderNode n, bool on)
        {
            if (report == null || !report.complete) return;
            foreach (var r in report.rows.Where(r => CanSelect(r) && r.path.StartsWith(n.path + "/", StringComparison.OrdinalIgnoreCase)))
                if (on) selected.Add(r.guid); else selected.Remove(r.guid);
            Refresh();
        }

        void RefreshTree()
        {
            var ok = report != null && report.complete;
            marksLabel.text = !CleanupMarks.Has ? "还没有标记（扫描后会有）" : "标记来自 " + DateTimeOffset.FromUnixTimeSeconds(CleanupMarks.Time).ToLocalTime().ToString("MM-dd HH:mm") + " 的扫描；改过工程后重新扫描才准";
            // 每个文件夹已选了几项（勾选框的全选 / 半选）
            folderSelected = new Dictionary<string, int>(StringComparer.OrdinalIgnoreCase);
            if (ok)
                foreach (var r in report.rows)
                    if (selected.Contains(r.guid) && CanSelect(r))
                        for (var dir = Dir(r.path); dir != null; dir = Dir(dir)) { folderSelected.TryGetValue(dir, out var c); folderSelected[dir] = c + 1; }
            if (!ok) { if (treeFor != null) { treeFor = null; tree.SetRootItems(new List<TreeViewItemData<FolderNode>>()); tree.Rebuild(); } return; }
            if (treeFor == report && treeOnlyFor == treeOnlyCand) { tree.RefreshItems(); return; }
            treeFor = report; treeOnlyFor = treeOnlyCand;
            // 从资源路径建文件夹树，统计每个文件夹（含子文件夹）里的可回收数量和大小
            var nodes = new Dictionary<string, FolderNode>(StringComparer.OrdinalIgnoreCase);
            var root = new FolderNode { path = "Assets", name = "Assets" };
            nodes["Assets"] = root;
            FolderNode Node(string path)
            {
                if (nodes.TryGetValue(path, out var n)) return n;
                n = new FolderNode { path = path, name = path.Substring(path.LastIndexOf('/') + 1) };
                nodes[path] = n;
                Node(Dir(path) ?? "Assets").children.Add(n);
                return n;
            }
            foreach (var r in report.rows)
            {
                if (!r.path.StartsWith("Assets/")) continue;
                for (var dir = Dir(r.path); dir != null; dir = Dir(dir))
                {
                    var n = Node(dir);
                    n.total++;
                    if (CanSelect(r)) { n.cand++; n.bytes += r.bytes; }
                }
            }
            int id = 0;
            List<TreeViewItemData<FolderNode>> Items(FolderNode n) => n.children.Where(c => !treeOnlyCand || c.cand > 0).OrderByDescending(c => c.bytes).ThenBy(c => c.name)
                .Select(c => new TreeViewItemData<FolderNode>(++id, c, Items(c))).ToList();
            var items = Items(root);
            tree.SetRootItems(items);
            tree.Rebuild();
        }
        // 上一级文件夹（到 Assets 为止，Assets 本身返回 null）
        static string Dir(string path)
        {
            var i = path.LastIndexOf('/');
            if (i <= 0) return null;
            var d = path.Substring(0, i);
            return d == "Assets" ? null : d;
        }

        static VisualElement Note(string text, string cls) { var l = Text(text, "note " + cls); return l; }
        static VisualElement Stat(string k, string v, string s) => El("card-stat", Text(k, "k"), Text(v, "v"), Text(s, "s"));

        Image Thumb(TextureCleanupRow row, float size)
        {
            var img = new Image { scaleMode = ScaleMode.ScaleToFit };
            img.AddToClassList("thumb");
            img.style.width = size; img.style.height = size;
            thumbs.TryGetValue(row.guid, out var t);
            img.image = t != null ? t : AssetDatabase.GetCachedIcon(row.path);
            shown[row.guid] = img;
            return img;
        }
        void OnPreview(string guid)
        {
            if (!previewVisible || !shown.TryGetValue(guid, out var img) || !img.worldBound.Overlaps(((ScrollView)content).contentViewport.worldBound)) return;
            var t = CleanupPreviews.Load(guid);
            if (t == null) return;
            if (thumbs.TryGetValue(guid, out var old) && old != null) DestroyImmediate(old);
            thumbs[guid] = t;
            img.image = t;
        }
        void Flip(TextureCleanupRow row)
        {
            if (!CanSelect(row)) return;
            if (!selected.Remove(row.guid)) selected.Add(row.guid);
            var scroll = (ScrollView)content;
            var offset = scroll.scrollOffset;
            Refresh();
            scroll.schedule.Execute(() => scroll.scrollOffset = offset);
        }
        static void Ping(TextureCleanupRow row)
        {
            var obj = AssetDatabase.LoadMainAssetAtPath(row.path);
            Selection.activeObject = obj; EditorGUIUtility.PingObject(obj);
        }
        string Tip(TextureCleanupRow row) => row.path + "\n" + row.kind + " · " + Bytes(row.bytes) + (row.groupSize > 1 ? " · 关联组 " + row.groupId + "（" + row.groupSize + " 项）" : "") + "\n" + row.reason + "\n单击勾选 / 取消，双击在 Project 窗口里定位";

        VisualElement Tile(TextureCleanupRow row, bool held)
        {
            var tile = El("tile");
            tile.EnableInClassList("sel", selected.Contains(row.guid));
            tile.EnableInClassList("held", held);
            tile.EnableInClassList("kept", !CanSelect(row));
            tile.style.width = tileSize + 16;
            tile.tooltip = Tip(row);
            tile.Add(Thumb(row, tileSize));
            tile.Add(Text(Path.GetFileName(row.path), "name"));
            tile.Add(Text(row.kind + " · " + Bytes(row.bytes), "meta"));
            if (CanSelect(row)) { var check = new Toggle { value = selected.Contains(row.guid), pickingMode = PickingMode.Ignore }; check.AddToClassList("check"); tile.Add(check); }
            if (row.groupSize > 1) tile.Add(Text("组 " + row.groupId + " · " + row.groupSize, "group"));
            tile.RegisterCallback<ClickEvent>(e => { if (e.clickCount >= 2) Ping(row); else Flip(row); });
            return tile;
        }
        VisualElement Row(TextureCleanupRow row, bool held)
        {
            var line = El("row");
            line.EnableInClassList("sel", selected.Contains(row.guid));
            line.EnableInClassList("held", held);
            line.EnableInClassList("kept", !CanSelect(row));
            line.tooltip = Tip(row);
            var check = new Toggle { value = selected.Contains(row.guid), pickingMode = PickingMode.Ignore };
            check.style.visibility = CanSelect(row) ? Visibility.Visible : Visibility.Hidden;
            line.Add(check);
            line.Add(Thumb(row, 56));
            var slash = row.path.LastIndexOf('/');
            line.Add(El("text", Text(row.path.Substring(slash + 1), "name"), Text(row.path.Substring(0, Math.Max(0, slash)) + " · " + row.kind + (row.groupSize > 1 ? " · 组 " + row.groupId + "（" + row.groupSize + " 项）" : "") + (CanSelect(row) ? "" : " · " + row.reason), "path")));
            line.Add(Text(Bytes(row.bytes), "size"));
            line.RegisterCallback<ClickEvent>(e => { if (e.clickCount >= 2) Ping(row); else Flip(row); });
            return line;
        }

        void RefreshRules()
        {
            rulesBox.Clear();
            if (settings == null) { rulesBox.Add(Btn("重新读取保护设置", () => { OnEnable(); })); return; }
            for (int i = 0; i < settings.folders.Count; i++)
            {
                var rule = settings.folders[i];
                var on = new Toggle { value = rule.enabled, tooltip = "取消勾选：暂时不保护这个文件夹" };
                on.RegisterValueChangedCallback(e => { rule.enabled = e.newValue; SaveRules(); });
                var field = new ObjectField { objectType = typeof(DefaultAsset), allowSceneObjects = false, value = AssetDatabase.LoadAssetAtPath<DefaultAsset>(rule.path) };
                field.RegisterValueChangedCallback(e =>
                {
                    var path = e.newValue == null ? rule.path : AssetDatabase.GetAssetPath(e.newValue);
                    if (TextureCleanup.Normalize(path) != null && AssetDatabase.IsValidFolder(path)) { rule.path = path; rule.guid = AssetDatabase.AssetPathToGUID(path); SaveRules(); }
                    else { message = "请选择 Assets 里的文件夹"; Refresh(); }
                });
                var idx = i;
                rulesBox.Add(El("rule", on, field, Btn("移除", () => { settings.folders.RemoveAt(idx); SaveRules(); }, "")));
            }
            if (settings.folders.Count == 0) rulesBox.Add(Text("还没有保护文件夹", "side-hint"));
        }

        void RefreshTrash()
        {
            batchBox.Clear();
            trashPage = Mathf.Clamp(trashPage, 0, Math.Max(0, (batches.Length - 1) / 10));
            if (batches.Length == 0) { batchBox.Add(Text("还没有回收记录", "side-hint")); return; }
            foreach (var directory in batches.Skip(trashPage * 10).Take(10))
            {
                try
                {
                    var batch = TextureCleanup.ReadBatch(directory);
                    int pending = batch.entries.Count(e => e.state != "restored");
                    var time = DateTime.TryParse(batch.time, out var t) ? t.ToLocalTime().ToString("yyyy-MM-dd HH:mm") : batch.time;
                    var restore = Btn("恢复", () =>
                    {
                        if (!EditorUtility.DisplayDialog("恢复资源", "恢复这一批的 " + pending + " 个源文件和原始 .meta 到原位置。不同的同名文件或冲突的 GUID 不会覆盖。", "恢复", "取消")) return;
                        ShowResult(TextureCleanup.Restore(directory), "已恢复"); report = null; selected.Clear(); ReloadTrash(); Refresh();
                    }, "");
                    restore.SetEnabled(pending > 0);
                    batchBox.Add(El("batch", Text(time + "\n" + batch.entries.Count + " 项，" + (pending > 0 ? pending + " 项未恢复" : "已全部恢复"), ""), restore));
                }
                catch (Exception e) { batchBox.Add(Text(Path.GetFileName(directory) + "：" + e.Message, "side-hint")); }
            }
            if (batches.Length > 10)
            {
                var newer = Btn("较新", () => { trashPage--; Refresh(); }, ""); newer.SetEnabled(trashPage > 0);
                var older = Btn("较早", () => { trashPage++; Refresh(); }, ""); older.SetEnabled((trashPage + 1) * 10 < batches.Length);
                batchBox.Add(El("pager", newer, new Label((trashPage + 1) + " / " + ((batches.Length + 9) / 10)), older));
            }
        }
    }
}
