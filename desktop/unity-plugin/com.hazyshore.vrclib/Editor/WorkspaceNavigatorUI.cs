using System;
using System.Linq;
using UnityEditor;
using UnityEngine;
using UnityEngine.UIElements;

namespace Hazyshore.VrcLibrary.Editor
{
    // 工作区增强窗口（UI Toolkit）：和工程瘦身窗口同一套样子。内容跟着选中项、书签和设置变，整页重建。
    internal sealed partial class WorkspaceNavigator
    {
        static readonly string[] Pages = { "当前选中","书签","显示与快捷键","数据" };
        [SerializeField] int page;
        [SerializeField] bool settingsHierarchy;
        string notice;
        ScrollView body;
        VisualElement pageButtons;
        Label folderChip, hierarchyChip;
        bool rebuildQueued;

        void CreateGUI()
        {
            var root = rootVisualElement; root.Clear(); root.AddToClassList("ws-root");
            var sheet = AssetDatabase.LoadAssetAtPath<StyleSheet>("Packages/com.hazyshore.vrclib/Editor/WorkspaceWindow.uss");
            if (sheet != null) root.styleSheets.Add(sheet);
            var head = new VisualElement(); head.AddToClassList("ws-head");
            head.Add(WorkspaceSettingsGUI.Text("工作区增强","ws-title"));
            head.Add(folderChip = WorkspaceSettingsGUI.Text("","ws-chip")); head.Add(hierarchyChip = WorkspaceSettingsGUI.Text("","ws-chip"));
            root.Add(head);
            pageButtons = new VisualElement(); pageButtons.AddToClassList("ws-seg"); root.Add(pageButtons);
            for (int i = 0; i < Pages.Length; i++)
            {
                int index = i; pageButtons.Add(new Button(() => ShowPage(index)) { text = Pages[i] });
            }
            body = new ScrollView(ScrollViewMode.Vertical) { horizontalScrollerVisibility = ScrollerVisibility.Hidden }; body.AddToClassList("ws-body"); body.contentContainer.AddToClassList("ws-page"); root.Add(body);
            body.RegisterCallback<AttachToPanelEvent>(_ => Rebuild());
            Rebuild();
        }
        internal void ShowPage(int index) { page = index; notice = null; EnsureBuilt(); Rebuild(); }
        internal int PageItems => body.contentContainer.childCount;
        internal void EnsureBuilt() { if (body == null) CreateGUI(); }
        void OnSelectionChange() => QueueRebuild();
        void QueueRebuild()
        {
            if (body == null || body.panel == null || rebuildQueued) return;
            rebuildQueued = true; body.schedule.Execute(() => { rebuildQueued = false; Rebuild(); });
        }
        void Rebuild()
        {
            if (body == null) return;
            var offset = body.scrollOffset; body.Clear();
            for (int i = 0; i < pageButtons.childCount; i++) pageButtons[i].EnableInClassList("on",i == page);
            Chip(folderChip,"文件夹",false); Chip(hierarchyChip,"层级",true);
            if (!string.IsNullOrEmpty(notice)) body.Add(WorkspaceSettingsGUI.Text(notice,"ws-note"));
            if (page == 1) BookmarkPage();
            else if (page == 2) SettingsPage();
            else if (page == 3) WorkspaceSettingsGUI.Data(body,Rebuild);
            else SelectionPage();
            body.schedule.Execute(() => body.scrollOffset = offset);
        }
        static void Chip(Label chip, string name, bool hierarchy)
        {
            var data = WorkspaceAppearanceData.instance; bool on = hierarchy ? data.hierarchy : data.folders, original = WorkspaceAppearanceStore.OriginalActive(hierarchy);
            chip.text = name + (original ? " · 原插件接管" : on ? " · 已启用" : " · 已停用");
            chip.EnableInClassList("off",!on); chip.EnableInClassList("warn",original);
        }
        static Button Action(string text, Action click, string style = null)
        {
            var button = new Button(click) { text = text }; button.AddToClassList("ws-btn"); if (style != null) button.AddToClassList(style); return button;
        }
        static VisualElement Line(params VisualElement[] items)
        {
            var line = new VisualElement(); line.AddToClassList("ws-line"); foreach (var item in items) line.Add(item); return line;
        }
        // 组合键写成键帽：Keys("Alt","单击") → [Alt] + [单击]
        internal static VisualElement Keys(params string[] keys)
        {
            var line = new VisualElement(); line.AddToClassList("ws-keys");
            for (int i = 0; i < keys.Length; i++)
            {
                if (i > 0) line.Add(WorkspaceSettingsGUI.Text("+","ws-plus"));
                line.Add(WorkspaceSettingsGUI.Text(keys[i],"ws-key"));
            }
            return line;
        }

        void SelectionPage()
        {
            var objects = Selection.gameObjects.Where(g => g && !EditorUtility.IsPersistent(g)).ToArray();
            var folders = Selection.assetGUIDs.Where(g => AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(g))).ToArray();
            foreach (bool hierarchy in new[] { false,true })
                if (WorkspaceAppearanceStore.OriginalActive(hierarchy))
                    body.Add(WorkspaceSettingsGUI.Text("原 " + (hierarchy ? "vHierarchy" : "vFolders") + " 还在运行，这部分的绘制和快捷键已暂停。可以在「数据」页导入旧数据，再到原插件菜单里 Disable。","ws-note warn"));
            if (objects.Length > 0) body.Add(ObjectCard(objects));
            else if (folders.Length > 0) body.Add(FolderCard(folders));
            else
            {
                var empty = new VisualElement(); empty.AddToClassList("ws-empty");
                empty.Add(WorkspaceSettingsGUI.Text("还没有选中内容","ws-empty-title"));
                empty.Add(WorkspaceSettingsGUI.Text("在 Project 选文件夹，或在 Hierarchy 选物体，这里就能设置颜色、图标和书签。","ws-hint"));
                body.Add(empty);
            }
            var trees = WorkspaceSettingsGUI.Section(body,"展开与收起");
            trees.Add(TreeLine("Project",false)); trees.Add(TreeLine("Hierarchy",true));
            var scenes = WorkspaceSettingsGUI.Section(body,"场景");
            scenes.Add(Line(Action("切换场景 / 叠加加载 / 光照设置",() => WorkspaceSceneSelector.Open(new Rect(position.x + 20,position.y + 120,1,1),UnityEngine.SceneManagement.SceneManager.GetActiveScene()),"grow")));
            var tips = WorkspaceSettingsGUI.Section(body,"常用手势");
            tips.Add(Tip("在文件夹或物体上打开颜色与图标","Alt","单击"));
            tips.Add(Tip("在 Hierarchy 右侧组件图标上打开组件浮窗","Alt","单击"));
            tips.Add(Tip("拖到导航栏加入书签，拖出移除","拖动"));
        }
        static VisualElement Tip(string text, params string[] keys)
        {
            var row = new VisualElement(); row.AddToClassList("ws-tip"); row.Add(Keys(keys)); row.Add(WorkspaceSettingsGUI.Text(text,"ws-tip-text")); return row;
        }
        static VisualElement TreeLine(string name, bool hierarchy)
        {
            var label = WorkspaceSettingsGUI.Text(name,"ws-line-name");
            return Line(label,Action("展开 / 收起",() => WorkspaceTreeCommands.Expand(hierarchy,"toggle")),Action("隔离展开",() => WorkspaceTreeCommands.Expand(hierarchy,"isolate")),Action("全部收起",() => WorkspaceTreeCommands.Expand(hierarchy,"collapse")));
        }
        static VisualElement Card(Texture icon, string name, string detail, WorkspaceMark mark)
        {
            var card = new VisualElement(); card.AddToClassList("ws-card");
            var top = new VisualElement(); top.AddToClassList("ws-card-top"); card.Add(top);
            var image = new Image { image = icon, scaleMode = ScaleMode.ScaleToFit }; image.AddToClassList("ws-card-icon"); top.Add(image);
            var text = new VisualElement(); text.AddToClassList("ws-card-text"); top.Add(text);
            var label = WorkspaceSettingsGUI.Text(name,"ws-card-name"); label.tooltip = name; text.Add(label);
            var sub = WorkspaceSettingsGUI.Text(detail,"ws-hint"); sub.tooltip = detail; text.Add(sub);
            if (mark != null && mark.color.a > 0)
            {
                var dot = new VisualElement(); dot.AddToClassList("ws-dot"); dot.style.backgroundColor = mark.color; dot.tooltip = "已设置颜色"; top.Add(dot);
            }
            return card;
        }
        VisualElement ObjectCard(GameObject[] objects)
        {
            bool single = objects.Length == 1; var first = objects[0];
            string scene = string.IsNullOrEmpty(first.scene.name) ? "未保存的场景" : first.scene.name;
            string path = single ? scene + (first.transform.parent ? " · 在 " + first.transform.parent.name + " 下" : " · 根物体") : "跨 " + objects.Select(o => o.scene.name).Distinct().Count() + " 个场景";
            var card = Card(EditorGUIUtility.ObjectContent(first,typeof(GameObject)).image,single ? first.name : objects.Length + " 个物体",path,single ? WorkspaceAppearanceStore.Object(first) : null);
            card.Add(Line(Action("颜色与图标…",ObjectPalette,"primary"),Action("收藏 / 取消收藏",ToggleSelected)));
            var defaultParent = WorkspaceTreeCommands.DefaultParent;
            var clear = Action("清除默认父物体",() => { EditorUtility.ClearDefaultParentObject(); QueueRebuild(); }); clear.SetEnabled(defaultParent);
            card.Add(Line(Action("设为默认父物体",() => { if (Selection.activeGameObject) EditorUtility.SetDefaultParentObject(Selection.activeGameObject); QueueRebuild(); }),clear));
            if (defaultParent) card.Add(WorkspaceSettingsGUI.Text("默认父物体：" + defaultParent.name,"ws-hint"));
            return card;
        }
        VisualElement FolderCard(string[] guids)
        {
            bool single = guids.Length == 1; string path = AssetDatabase.GUIDToAssetPath(guids[0]);
            var card = Card(WorkspaceIcons.Get("Folder Icon"),single ? System.IO.Path.GetFileName(path) : guids.Length + " 个文件夹",single ? path : "将一起设置",single ? WorkspaceAppearanceStore.Folder(path) : null);
            card.Add(Line(Action("颜色与图标…",FolderPalette,"primary"),Action("收藏 / 取消收藏",ToggleSelected)));
            return card;
        }
        void ToggleSelected() { foreach (var target in Selection.objects) WorkspaceAppearanceStore.ToggleBookmark(target); QueueRebuild(); }

        void BookmarkPage()
        {
            var data = WorkspaceAppearanceData.instance;
            var head = Action("收藏 / 取消收藏当前选中项",ToggleSelected,"grow"); head.SetEnabled(Selection.objects.Length > 0);
            body.Add(Line(head));
            if (data.bookmarks.Count == 0)
            {
                var empty = new VisualElement(); empty.AddToClassList("ws-empty");
                empty.Add(WorkspaceSettingsGUI.Text("还没有书签","ws-empty-title"));
                empty.Add(WorkspaceSettingsGUI.Text("把资源拖到 Project 或 Hierarchy 的导航栏，或者选中后点上面的按钮。","ws-hint"));
                body.Add(empty); return;
            }
            var list = new VisualElement(); list.AddToClassList("ws-list"); body.Add(list);
            for (int i = 0; i < data.bookmarks.Count; i++) list.Add(BookmarkRow(data,i));
            body.Add(WorkspaceSettingsGUI.Text("书签按 GUID 跟随资源移动。物体书签需要时会打开所在场景，切换前询问是否保存。","ws-hint"));
        }
        VisualElement BookmarkRow(WorkspaceAppearanceData data, int index)
        {
            var mark = data.bookmarks[index]; string path = mark.hierarchy ? mark.scene : AssetDatabase.GUIDToAssetPath(mark.key);
            var row = new VisualElement(); row.AddToClassList("ws-row"); row.tooltip = string.IsNullOrEmpty(path) ? "目标已丢失" : path;
            if (!mark.hierarchy && string.IsNullOrEmpty(path)) row.AddToClassList("lost");
            Texture icon = mark.hierarchy ? WorkspaceIcons.Get("GameObject Icon") : string.IsNullOrEmpty(path) ? null : AssetDatabase.GetCachedIcon(path);
            var image = new Image { image = icon, scaleMode = ScaleMode.ScaleToFit }; image.AddToClassList("ws-row-icon"); row.Add(image);
            var text = new VisualElement(); text.AddToClassList("ws-row-text"); row.Add(text);
            text.Add(WorkspaceSettingsGUI.Text(mark.label,"ws-row-name"));
            text.Add(WorkspaceSettingsGUI.Text((mark.hierarchy ? "物体" : "资源") + (string.IsNullOrEmpty(path) ? " · 已丢失" : " · " + path),"ws-hint"));
            row.RegisterCallback<ClickEvent>(_ => { notice = WorkspaceNavigation.OpenBookmark(mark) ? "" : "没有打开：书签目标已丢失，或场景切换已取消。"; QueueRebuild(); });
            var actions = new VisualElement(); actions.AddToClassList("ws-actions"); row.Add(actions);
            actions.Add(RowAction("↑","上移",index > 0,() => MoveBookmark(data,index,index - 1)));
            actions.Add(RowAction("↓","下移",index < data.bookmarks.Count - 1,() => MoveBookmark(data,index,index + 1)));
            actions.Add(RowAction("×","移除",true,() => { data.Changed("移除书签"); data.bookmarks.RemoveAt(index); data.Persist(); }));
            return row;
        }
        static Button RowAction(string text, string tip, bool enabled, Action click)
        {
            var button = new Button(click) { text = text, tooltip = tip }; button.SetEnabled(enabled);
            button.RegisterCallback<ClickEvent>(e => e.StopPropagation()); return button; // 不触发整行的打开书签
        }
        static void MoveBookmark(WorkspaceAppearanceData data, int from, int to)
        {
            var mark = data.bookmarks[from]; data.Changed("移动书签"); data.bookmarks.RemoveAt(from); data.bookmarks.Insert(to,mark); data.Persist();
        }

        void SettingsPage()
        {
            var seg = new VisualElement(); seg.AddToClassList("ws-seg"); seg.AddToClassList("small");
            foreach (bool hierarchy in new[] { false,true })
            {
                var button = new Button(() => { settingsHierarchy = hierarchy; Rebuild(); }) { text = hierarchy ? "层级 Hierarchy" : "文件夹 Project" };
                button.EnableInClassList("on",settingsHierarchy == hierarchy); seg.Add(button);
            }
            body.Add(seg); WorkspaceSettingsGUI.Display(body,settingsHierarchy);
        }
    }
}
