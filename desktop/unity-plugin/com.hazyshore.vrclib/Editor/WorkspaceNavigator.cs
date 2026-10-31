using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [InitializeOnLoad]
    internal static class WorkspaceNavigation
    {
        sealed class BarState { internal bool search, focus; internal string query = ""; internal float animation; internal double time; }
        static readonly Dictionary<int, BarState> states = new Dictionary<int, BarState>();
        static double nextUpdate;
        static WorkspaceNavigation() { EditorApplication.update += Update; Selection.selectionChanged += WorkspaceNavigator.RepaintAll; }
        static void Update()
        {
            if (EditorApplication.timeSinceStartup < nextUpdate) return;
            nextUpdate = EditorApplication.timeSinceStartup + .25; WorkspaceNativeWindow.Sync();
        }
        internal static void Navigate(UnityEngine.Object target)
        {
            if (!target) return;
            Selection.activeObject = target; EditorGUIUtility.PingObject(target);
            bool h = target is GameObject && !EditorUtility.IsPersistent(target);
            var window = WorkspaceTreeCommands.FindWindow(h); if (!window) return;
            if (!h)
            {
                var path = AssetDatabase.GetAssetPath(target);
                if (AssetDatabase.IsValidFolder(path) && Convert.ToInt32(WorkspaceTreeCommands.Member(window,"m_ViewMode") ?? 0) == 1)
                {
                    // A maximized Animator can leave ProjectBrowser hidden and not initialized yet.
                    if (WorkspaceTreeCommands.Member(window,"m_FolderTree") == null) WorkspaceTreeCommands.Call(window,"Init");
                    WorkspaceTreeCommands.Call(window,"ShowFolderContents",target.GetInstanceID(),true);
                }
            }
            else
            {
                var ids = new HashSet<int>(WorkspaceTreeCommands.Expanded(window,true)); var go = (GameObject)target;
                for (var t = go.transform; t; t = t.parent) if (t.childCount > 0) ids.Add(t.gameObject.GetInstanceID());
                ids.Add(go.scene.handle); WorkspaceTreeCommands.SetExpanded(window,true,ids);
                WorkspaceReveals.Highlight(target.GetInstanceID());
            }
            window.Repaint();
        }
        internal static void DrawBar(bool hierarchy)
        {
            var window = WorkspaceTreeCommands.FindWindow(hierarchy);
            var rect = GUILayoutUtility.GetRect(100,26,GUILayout.ExpandWidth(true));
            if (window) DrawNativeBar(rect,window,hierarchy);
        }
        internal static void DrawNativeBar(Rect rect, EditorWindow window, bool hierarchy)
        {
            var options = WorkspaceAppearanceData.instance.Options(hierarchy); int id = window.GetInstanceID();
            if (!states.TryGetValue(id,out var state)) states[id] = state = new BarState();
            EditorGUI.DrawRect(rect,EditorGUIUtility.isProSkin ? new Color(.18f,.18f,.18f) : new Color(.8f,.8f,.8f));
            var e = Event.current;
            if (e.type == EventType.KeyDown && e.keyCode == KeyCode.F && (e.control || e.command)) { state.search = true; state.focus = true; e.Use(); }
            if (e.type == EventType.KeyDown && e.keyCode == KeyCode.Escape && state.search) { state.search = false; state.query = ""; SetSearch(window,hierarchy,""); GUI.FocusControl(null); e.Use(); }
            if (!hierarchy && WorkspaceTreeCommands.Member(window,"m_FocusSearchField") is bool focus && focus) { state.search = true; state.focus = true; WorkspaceTreeCommands.Set(window,"m_FocusSearchField",false); }
            float left = rect.x + 4, right = rect.xMax - 4;
            if (e.type == EventType.Layout)
            {
                float dt = (float)Math.Min(.05,EditorApplication.timeSinceStartup - state.time); state.time = EditorApplication.timeSinceStartup;
                float previous = state.animation; state.animation = options.animate ? Mathf.MoveTowards(state.animation,state.search ? 1 : 0,Math.Max(.001f,dt)*9) : state.search ? 1 : 0;
                if (previous != state.animation) window.Repaint();
            }
            if (state.search || state.animation > .001f)
            {
                left += Math.Max(0,rect.width - 60) * (1 - Mathf.SmoothStep(0,1,state.animation));
                var close = new Rect(right - 22,rect.y + 3,20,20);
                if (GUI.Button(close,new GUIContent("×","关闭搜索（Esc）"),GUIStyle.none)) { state.search = false; state.query = ""; SetSearch(window,hierarchy,""); GUI.FocusControl(null); }
                if (!hierarchy && GUI.Button(new Rect(left,rect.y + 3,22,20),new GUIContent("▾","搜索范围"),GUIStyle.none)) SearchScope(window);
                if (!hierarchy) left += 24;
                GUI.SetNextControlName("vrclib-search-" + id); EditorGUI.BeginChangeCheck();
                state.query = EditorGUI.TextField(new Rect(left,rect.y + 4,Math.Max(20,right - left - 24),18),state.query,EditorStyles.toolbarSearchField);
                if (EditorGUI.EndChangeCheck()) SetSearch(window,hierarchy,state.query);
                if (state.focus) { EditorGUI.FocusTextInControl("vrclib-search-" + id); state.focus = false; }
            }
            else
            {
                bool twoColumns = !hierarchy && Convert.ToInt32(WorkspaceTreeCommands.Member(window,"m_ViewMode") ?? 0) == 1;
                if (hierarchy)
                {
                    if (WorkspaceToolbarGUI.Button(new Rect(left,rect.y,28,26),WorkspaceToolbarIcon.Plus,"创建物体")) CreateMenu(window,new Rect(left,rect.y+24,20,1)); left+=28;
                }
                else if (twoColumns || options.oneColumnHistory)
                {
                    var history = WorkspaceWindowHistory.Get(window);
                    using (new EditorGUI.DisabledScope(history.index<=0)) if (WorkspaceToolbarGUI.Button(new Rect(left,rect.y,28,26),WorkspaceToolbarIcon.Back,"后退")) WorkspaceWindowHistory.Move(window,-1);
                    left+=26;
                    using (new EditorGUI.DisabledScope(history.index+1>=history.entries.Count)) if (WorkspaceToolbarGUI.Button(new Rect(left,rect.y,28,26),WorkspaceToolbarIcon.Forward,"前进")) WorkspaceWindowHistory.Move(window,1);
                    left+=28;
                }
                else
                {
                    if (WorkspaceToolbarGUI.Button(new Rect(left,rect.y,28,26),WorkspaceToolbarIcon.Plus,"创建资源")) EditorUtility.DisplayPopupMenu(new Rect(left,rect.y+24,20,1),"Assets/Create",null); left+=28;
                }
                if (WorkspaceToolbarGUI.Button(new Rect(right-28,rect.y,28,26),WorkspaceToolbarIcon.Search,"搜索（Ctrl+F）")) { state.search=true; state.focus=true; }
                right-=28;
                if (twoColumns)
                {
                    if (WorkspaceToolbarGUI.Button(new Rect(right-28,rect.y,28,26),WorkspaceToolbarIcon.Plus,"创建资源")) EditorUtility.DisplayPopupMenu(new Rect(right-28,rect.y+24,20,1),"Assets/Create",null); right-=28;
                }
                else
                {
                    if (WorkspaceToolbarGUI.Button(new Rect(right-28,rect.y,28,26),WorkspaceToolbarIcon.Collapse,"全部收起")) WorkspaceTreeCommands.Expand(hierarchy,"collapse",window); right-=28;
                }
                WorkspaceBookmarkStrip.Draw(new Rect(left,rect.y,Math.Max(0,right - left),26),window,hierarchy);
            }
            if (e.type == EventType.ContextClick && e.alt && rect.Contains(e.mousePosition))
            {
                var menu = new GenericMenu();
                if (!hierarchy)
                {
                    bool twoColumns = Convert.ToInt32(WorkspaceTreeCommands.Member(window,"m_ViewMode") ?? 0)==1;
                    if (!twoColumns) menu.AddItem(new GUIContent("单栏显示前进后退按钮"),options.oneColumnHistory,()=>{ WorkspaceAppearanceData.instance.Changed("导航栏显示"); options.oneColumnHistory=!options.oneColumnHistory; WorkspaceAppearanceData.instance.Persist(); });
                    menu.AddItem(new GUIContent(twoColumns ? "紧凑书签" : "完整名称书签"),twoColumns ? options.forceCompact : options.forceNoCompact,()=>{ WorkspaceAppearanceData.instance.Changed("书签显示"); if(twoColumns) options.forceCompact=!options.forceCompact; else options.forceNoCompact=!options.forceNoCompact; WorkspaceAppearanceData.instance.Persist(); });
                    menu.AddSeparator("");
                }
                menu.AddItem(new GUIContent("设置与书签"),false,WorkspaceNavigator.Open);
                menu.AddItem(new GUIContent("编辑调色板"),false,() => WorkspacePaletteEditor.Open(hierarchy));
                menu.AddItem(new GUIContent("选择外观数据"),false,() => Selection.activeObject = WorkspaceAppearanceData.instance);
                menu.AddItem(new GUIContent("清除显示缓存"),false,WorkspaceAppearance.Refresh); menu.ShowAsContext(); e.Use();
            }
        }
        internal static bool SetSearch(EditorWindow window, bool hierarchy, string query)
        {
            if (!window) return false;
            if (!hierarchy) { WorkspaceTreeCommands.Call(window,"SetSearch",query); window.Repaint(); return true; }
            object target = window;
            var methods = target.GetType().GetMethods(WorkspaceTreeCommands.Flags).Where(m => m.Name == "SetSearchFilter" || m.Name == "SetSearch");
            if (!methods.Any()) { target = WorkspaceTreeCommands.Member(window,"m_SceneHierarchy"); methods = (target?.GetType().GetMethods(WorkspaceTreeCommands.Flags) ?? Array.Empty<MethodInfo>()).Where(m => m.Name == "SetSearchFilter" || m.Name == "SetSearch"); }
            foreach (var method in methods.OrderBy(m => m.GetParameters().Length))
            {
                var parameters = method.GetParameters(); if (parameters.Length == 0 || parameters[0].ParameterType != typeof(string)) continue;
                var args = parameters.Select((p,i) => i == 0 ? (object)query : p.ParameterType.IsEnum ? Enum.ToObject(p.ParameterType,0) : p.ParameterType == typeof(bool) ? false : p.HasDefaultValue ? p.DefaultValue : null).ToArray();
                try { method.Invoke(target,args); window.Repaint(); return true; } catch (ArgumentException) { }
            }
            return false;
        }
        static void SearchScope(EditorWindow window)
        {
            var type = window.GetType().GetNestedType("SearchViewState",BindingFlags.NonPublic | BindingFlags.Public); if (type == null) return;
            var menu = new GenericMenu();
            var names = new[] { "AllAssets","InAssetsOnly","InPackagesOnly","SubFolders" }; var labels = new[] { "全部资源","Assets","Packages","当前文件夹" };
            for (int i = 0; i < names.Length; i++)
            { var mode = Enum.Parse(type,names[i]); menu.AddItem(new GUIContent(labels[i]),false,() => WorkspaceTreeCommands.Call(window,"SetSearchViewState",mode)); }
            menu.ShowAsContext();
        }
        static void CreateMenu(EditorWindow window, Rect rect)
        {
            var target = WorkspaceTreeCommands.Member(window,"m_SceneHierarchy"); var menu = new GenericMenu();
            var parent = WorkspaceTreeCommands.Member(target,"m_CustomParentForNewGameObjects") as Transform;
            var method = target?.GetType().GetMethods(WorkspaceTreeCommands.Flags).FirstOrDefault(m => m.Name == "AddCreateGameObjectItemsToMenu" && m.GetParameters().Length == 7);
            if (method == null) { EditorUtility.DisplayPopupMenu(rect,"GameObject",null); return; }
            method.Invoke(target,new object[] { menu,null,true,true,false,parent ? parent.gameObject.scene.handle : 0,3 });
            var hooks = typeof(EditorWindow).Assembly.GetType("UnityEditor.SceneManagement.SceneHierarchyHooks");
            hooks?.GetMethod("AddCustomItemsToCreateMenu",BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic)?.Invoke(null,new object[] { menu }); menu.DropDown(rect);
        }
        internal static bool OpenBookmark(WorkspaceBookmark bookmark)
        {
            if (!bookmark.hierarchy)
            { var obj = AssetDatabase.LoadMainAssetAtPath(AssetDatabase.GUIDToAssetPath(bookmark.key)); if (!obj) return false; Navigate(obj); return true; }
            var go = WorkspaceAppearanceStore.ResolveObject(bookmark.key);
            if (!go)
            {
                var path = GlobalObjectId.TryParse(bookmark.key,out var gid) ? AssetDatabase.GUIDToAssetPath(gid.assetGUID.ToString()) : bookmark.scene;
                if (string.IsNullOrEmpty(path) || !OpenScene(path,false)) return false; go = WorkspaceAppearanceStore.ResolveObject(bookmark.key);
            }
            if (!go) return false; Navigate(go); return true;
        }
        internal static bool OpenScene(string path, bool additive) => WorkspaceSceneSelector.OpenScene(path,additive);
        internal static void SceneMenu()
        {
            var point = Event.current != null ? new Rect(Event.current.mousePosition,Vector2.one) : Rect.zero;
            WorkspaceSceneSelector.Open(point,SceneManager.GetActiveScene());
        }
    }

    internal sealed class WorkspaceNavigator : EditorWindow
    {
        Vector2 scroll;
        int tab;
        string notice;
        [MenuItem("VRC 素材库/工作区增强/设置与书签", priority = 20)]
        internal static void Open() { var w = GetWindow<WorkspaceNavigator>("工作区增强"); w.minSize = new Vector2(380, 440); }
        [MenuItem("VRC 素材库/工作区增强/设置选中文件夹外观", priority = 21)]
        static void FolderPalette() => WorkspacePalette.ShowFolders(new Rect(20, 50, 1, 1), Selection.assetGUIDs.Where(g => AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(g))).ToArray());
        [MenuItem("VRC 素材库/工作区增强/设置选中文件夹外观", true)] static bool HasFolders() => Selection.assetGUIDs.Any(g => AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(g)));
        [MenuItem("Assets/VRC 素材库/文件夹颜色与图标", priority = 2001)] static void AssetPalette() => FolderPalette();
        [MenuItem("Assets/VRC 素材库/文件夹颜色与图标", true)] static bool AssetPaletteCheck() => HasFolders();
        [MenuItem("VRC 素材库/工作区增强/设置选中物体外观", priority = 22)]
        static void ObjectPalette() => WorkspacePalette.ShowObjects(new Rect(20, 50, 1, 1), Selection.gameObjects.Where(g => !EditorUtility.IsPersistent(g)).ToArray());
        [MenuItem("VRC 素材库/工作区增强/设置选中物体外观", true)] static bool HasObjects() => Selection.gameObjects.Any(g => !EditorUtility.IsPersistent(g));
        [MenuItem("GameObject/VRC 素材库/颜色与图标", priority = 49)] static void GameObjectPalette() => ObjectPalette();
        [MenuItem("GameObject/VRC 素材库/颜色与图标", true)] static bool ObjectPaletteCheck() => HasObjects();
        internal static void RepaintAll() { foreach (var w in Resources.FindObjectsOfTypeAll<WorkspaceNavigator>()) w.Repaint(); }
        void OnGUI()
        {
            GUILayout.Space(8); GUILayout.Label("工作区增强", EditorStyles.boldLabel);
            GUILayout.Label("Project 文件夹 · Hierarchy 物体 · 导航与书签", EditorStyles.miniLabel);
            tab = GUILayout.Toolbar(tab, new[] { "文件夹", "层级", "书签", "设置" });
            scroll = EditorGUILayout.BeginScrollView(scroll);
            if (!string.IsNullOrEmpty(notice)) EditorGUILayout.HelpBox(notice, MessageType.Info);
            if (tab == 3) Settings(); else if (tab == 2) Bookmarks(); else SelectionPanel(tab == 1);
            EditorGUILayout.EndScrollView();
        }
        void SelectionPanel(bool hierarchy)
        {
            WorkspaceNavigation.DrawBar(hierarchy);
            EditorGUILayout.HelpBox(hierarchy ? "Alt + 单击 Hierarchy 条目设置颜色和图标；Alt + 单击右侧组件图标可检查，浮窗支持固定、拖动、调整大小和原生组件菜单。" : "Alt + 单击 Project 文件夹设置颜色、图标和子项继承。右侧小图标表示直属文件类型，不代表整个目录的内容。", MessageType.Info);
            if (WorkspaceAppearanceStore.OriginalActive(hierarchy)) EditorGUILayout.HelpBox("检测到原 " + (hierarchy ? "vHierarchy" : "vFolders") + " 仍启用：我们对应的行绘制、原生导航栏和快捷键已暂停。在原插件菜单选择 Disable 后会自动启用。", MessageType.Warning);
            if (hierarchy ? HasObjects() : HasFolders())
            {
                if (GUILayout.Button("设置选中项的颜色与图标")) { if (hierarchy) ObjectPalette(); else FolderPalette(); }
                if (GUILayout.Button("加入 / 移除书签")) foreach (var obj in Selection.objects) WorkspaceAppearanceStore.ToggleBookmark(obj);
            }
            else GUILayout.Label(hierarchy ? "先选中场景中的物体。" : "先选中 Project 中的文件夹。", EditorStyles.wordWrappedLabel);
            GUILayout.Space(14);
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("展开 / 收起")) WorkspaceTreeCommands.Expand(hierarchy, "toggle");
                if (GUILayout.Button("隔离展开")) WorkspaceTreeCommands.Expand(hierarchy, "isolate");
                if (GUILayout.Button("全部收起")) WorkspaceTreeCommands.Expand(hierarchy, "collapse");
            }
            if (hierarchy)
            {
                if (GUILayout.Button("切换场景 / 叠加加载 / 光照设置")) WorkspaceNavigation.SceneMenu();
                using (new EditorGUILayout.HorizontalScope())
                {
                    if (GUILayout.Button("设为默认父物体") && Selection.activeGameObject) EditorUtility.SetDefaultParentObject(Selection.activeGameObject);
                    if (GUILayout.Button("清除默认父物体")) EditorUtility.SetDefaultParentObject(null);
                }
                EditorGUILayout.HelpBox("A 启用 / 停用 · F 聚焦 · X 删除（可撤销）· D 默认父物体 · Shift+D 清除\nE 展开 / 收起 · Shift+E 隔离展开 · Ctrl+Shift+E 全部收起\n操作鼠标悬停的条目；输入文字时不会触发。", MessageType.None);
            }
            else EditorGUILayout.HelpBox("E 展开 / 收起 · Shift+E 隔离展开 · Ctrl+Shift+E 全部收起\n拖资源到导航栏添加书签。", MessageType.None);
        }
        void Bookmarks()
        {
            var data = WorkspaceAppearanceData.instance;
            EditorGUILayout.HelpBox("按 GUID 跟随资源移动。物体书签会在需要时打开对应场景，切换前询问是否保存。", MessageType.None);
            if (GUILayout.Button("收藏 / 取消收藏当前选中项")) foreach (var obj in Selection.objects) WorkspaceAppearanceStore.ToggleBookmark(obj);
            for (int i = 0; i < data.bookmarks.Count; i++)
            {
                var mark = data.bookmarks[i];
                using (new EditorGUILayout.HorizontalScope())
                {
                    if (GUILayout.Button(new GUIContent((mark.hierarchy ? "物体 · " : "资源 · ") + mark.label, mark.scene), EditorStyles.miniButtonLeft))
                        notice = WorkspaceNavigation.OpenBookmark(mark) ? "" : "未打开：书签目标已丢失，或场景切换已取消。";
                    using (new EditorGUI.DisabledScope(i == 0)) if (GUILayout.Button("↑", EditorStyles.miniButtonMid, GUILayout.Width(24))) { data.Changed("移动书签"); data.bookmarks.RemoveAt(i); data.bookmarks.Insert(i - 1, mark); data.Persist(); GUIUtility.ExitGUI(); }
                    using (new EditorGUI.DisabledScope(i == data.bookmarks.Count - 1)) if (GUILayout.Button("↓", EditorStyles.miniButtonMid, GUILayout.Width(24))) { data.Changed("移动书签"); data.bookmarks.RemoveAt(i); data.bookmarks.Insert(i + 1, mark); data.Persist(); GUIUtility.ExitGUI(); }
                    if (GUILayout.Button("×", EditorStyles.miniButtonRight, GUILayout.Width(24))) { data.Changed("移除书签"); data.bookmarks.RemoveAt(i); data.Persist(); GUIUtility.ExitGUI(); }
                }
            }
        }
        static void Settings() => WorkspaceSettingsGUI.Draw();
    }
}
