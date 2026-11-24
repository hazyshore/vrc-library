using System;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;
using UnityEngine.UIElements;

namespace Hazyshore.VrcLibrary.Editor
{
    // 工作区增强窗口的「显示与快捷键」「数据」两页。
    internal static class WorkspaceSettingsGUI
    {
        internal static Label Text(string text, string style)
        {
            var label = new Label(text); label.AddToClassList(style); return label;
        }
        internal static VisualElement Section(VisualElement host, string title)
        {
            host.Add(Text(title,"ws-section"));
            var box = new VisualElement(); box.AddToClassList("ws-box"); host.Add(box); return box;
        }
        static void Change(string name, Action set)
        {
            var data = WorkspaceAppearanceData.instance; data.Changed(name); set(); data.Persist();
        }
        // 一行开关：左边说明（快捷键写成键帽），右边开关。
        static void Row(VisualElement box, string label, string hint, bool value, Action<bool> set, string[] keys = null)
        {
            var row = new VisualElement(); row.AddToClassList("ws-option"); box.Add(row);
            var text = new VisualElement(); text.AddToClassList("ws-option-text"); row.Add(text);
            if (keys != null) { var title = WorkspaceNavigator.Keys(keys); title.Add(Text(label,"ws-option-name")); text.Add(title); }
            else text.Add(Text(label,"ws-option-name"));
            if (hint != null) text.Add(Text(hint,"ws-hint"));
            var toggle = new Toggle { value = value }; toggle.AddToClassList("ws-switch"); row.Add(toggle);
            toggle.RegisterValueChangedCallback(e => Change("工作区设置",() => set(e.newValue)));
        }
        internal static void Display(VisualElement host, bool h)
        {
            var data = WorkspaceAppearanceData.instance; var options = data.Options(h);
            var main = Section(host,"总开关");
            if (h) Row(main,"启用层级增强",null,data.hierarchy,v => data.hierarchy = v); else Row(main,"启用文件夹增强",null,data.folders,v => data.folders = v);
            Row(main,"接管原生工具栏","两边共用。关闭后 Project 和 Hierarchy 都不显示导航栏",data.navigation,v => data.navigation = v);
            Row(main,"工作区快捷键","两边共用。关闭后下面的快捷键全部不响应",data.shortcuts,v => data.shortcuts = v);

            var show = Section(host,"显示");
            Row(show,"导航栏","前进后退、搜索和书签",options.navigation,v => options.navigation = v);
            if (!h)
            {
                Row(show,"背景色","整行显示文件夹颜色",options.backgrounds,v => options.backgrounds = v);
                Row(show,"自动图标","文件夹里只有一类资源时显示它的图标",options.automaticIcons,v => options.automaticIcons = v);
                Row(show,"双行名称","大图标视图的长名字换行显示",options.twoLineNames,v => options.twoLineNames = v);
                Row(show,"文件夹大小","行尾显示大小，1 GB 以上标橙色",options.folderSize,v => options.folderSize = v);
                Row(show,"素材来源","标出来自素材库哪个商品，点击打开。需要桌面版在运行，并在桌面版里打开过素材库",options.sources,v => options.sources = v);
            }
            else
            {
                Row(show,"场景选择器","点场景标题切换或叠加加载场景",options.sceneSelector,v => options.sceneSelector = v);
                Row(show,"悬停启用开关","鼠标移到行上时左侧显示启用勾选框",options.activation,v => options.activation = v);
                Row(show,"问题标记","丢失脚本、丢失材质、没有 Mesh 时标红，子物体有问题时父物体也标红点",options.problems,v => options.problems = v);
                Row(show,"面数和材质数","Mesh 物体行尾显示三角面数和材质数，根物体显示总面数",options.meshStats,v => options.meshStats = v);
            }
            Row(show,h ? "组件缩略图" : "内容类型缩略图",h ? "行尾显示物体上的组件" : "行尾显示文件夹里的资源类型",options.minimap,v => options.minimap = v);
            Row(show,"层级引导线",null,options.lines,v => options.lines = v);
            Row(show,"隔行底色",null,options.zebra,v => options.zebra = v);
            Row(show,"简洁模式","隐藏默认图标，只留自定义的",options.minimal,v => options.minimal = v);
            Row(show,"动画","展开、导航和浮窗的过渡动画",options.animate,v => options.animate = v);
            if (!h && Application.platform == RuntimePlatform.OSXEditor) Row(show,"文件夹优先排序",null,options.foldersFirst,v => options.foldersFirst = v);

            var keys = Section(host,"快捷键 · 作用于鼠标悬停的条目，打字时不触发");
            Row(keys,"展开 / 收起",null,options.expand,v => options.expand = v,new[] { "E" });
            Row(keys,"隔离展开",null,options.isolate,v => options.isolate = v,new[] { "Shift","E" });
            Row(keys,"全部收起",null,options.collapse,v => options.collapse = v,new[] { "Ctrl","Shift","E" });
            if (h)
            {
                Row(keys,"启用 / 停用",null,options.active,v => options.active = v,new[] { "A" });
                Row(keys,"聚焦",null,options.focus,v => options.focus = v,new[] { "F" });
                Row(keys,"删除（可撤销）",null,options.delete,v => options.delete = v,new[] { "X" });
                Row(keys,"默认父物体，Shift+D 清除",null,options.defaultParent,v => options.defaultParent = v,new[] { "D" });
            }

            var tools = new VisualElement(); tools.AddToClassList("ws-line"); host.Add(tools);
            tools.Add(Button("编辑调色板",() => WorkspacePaletteEditor.Open(h),"primary"));
            tools.Add(Button("恢复原版默认开关",() => Change("恢复功能默认值",() =>
            {
                var defaults = new WorkspaceFeatureOptions { navigation = false, automaticIcons = false, lines = false, zebra = false, minimap = false, backgrounds = false, activation = false, sceneSelector = false, minimal = false, twoLineNames = false, problems = false, meshStats = false, folderSize = false, sources = false };
                if (h) data.hierarchyOptions = defaults; else data.folderOptions = defaults;
            })));
        }
        static Button Button(string text, Action click, string style = null)
        {
            var button = new Button(click) { text = text }; button.AddToClassList("ws-btn"); if (style != null) button.AddToClassList(style); return button;
        }
        internal static void Data(VisualElement host, Action rebuild)
        {
            var data = WorkspaceAppearanceData.instance;
            var team = Section(host,"团队协作 · 数据默认存在 ProjectSettings");
            Row(team,"文件夹数据存入各自 meta","随文件夹一起进版本管理",data.foldersInMeta,meta =>
            {
                if (!meta) WorkspaceTeamStorage.MergeFoldersBack();
                data.foldersInMeta = meta;
            });
            Row(team,"层级数据优先存入场景数据组件","只有创建了数据根物体的场景才生效",data.hierarchyInScenes,scenes =>
            {
                if (!scenes) WorkspaceTeamStorage.MergeScenesBack();
                data.hierarchyInScenes = scenes;
            });
            if (data.foldersInMeta)
                team.Add(Button("把现有文件夹标记写入各自 meta",() => { foreach (var mark in data.folderMarks.ToArray()) WorkspaceTeamStorage.WriteFolder(mark.key,mark); WorkspaceAppearance.Refresh(); },"box"));
            if (data.hierarchyInScenes)
            {
                team.Add(Button("为当前场景创建团队数据根",() => { WorkspaceTeamStorage.Create(SceneManager.GetActiveScene()); rebuild(); },"box"));
                host.Add(Text("数据根是独立的 EditorOnly 物体，只在点按钮后创建，不向 Avatar 挂组件。没有它的场景继续用项目数据。","ws-hint"));
            }
            var old = Section(host,"原插件");
            old.Add(Button("导入原 vFolders / vHierarchy 数据…",WorkspaceMigrationWindow.Open,"box"));
            old.Add(Button("刷新显示 / 重新检测原插件",WorkspaceAppearance.ClearDisplayCaches,"box"));
            foreach (bool hierarchy in new[] { false,true })
                if (WorkspaceAppearanceStore.OriginalActive(hierarchy))
                    host.Add(Text("原 " + (hierarchy ? "vHierarchy" : "vFolders") + " 仍启用：对应的绘制、工具栏和快捷键正在让位。先导入数据，再在原菜单 Disable。","ws-note"));
        }
    }
}
