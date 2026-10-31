using System;
using System.Linq;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceSettingsGUI
    {
        static int tab;
        internal static void Draw()
        {
            var data = WorkspaceAppearanceData.instance;
            data.Changed("工作区设置"); EditorGUI.BeginChangeCheck();
            data.folders = EditorGUILayout.Toggle("启用文件夹增强",data.folders); data.hierarchy = EditorGUILayout.Toggle("启用层级增强",data.hierarchy);
            data.navigation = EditorGUILayout.Toggle("允许接管原生工具栏",data.navigation); data.shortcuts = EditorGUILayout.Toggle("允许工作区快捷键",data.shortcuts);
            tab = GUILayout.Toolbar(tab,new[] { "文件夹功能","层级功能" }); bool h = tab == 1; var options = data.Options(h);
            GUILayout.Space(6); GUILayout.Label("显示",EditorStyles.boldLabel);
            options.navigation = EditorGUILayout.Toggle("导航栏",options.navigation);
            if (!h) { options.twoLineNames = EditorGUILayout.Toggle("双行名称",options.twoLineNames); options.automaticIcons = EditorGUILayout.Toggle("自动图标",options.automaticIcons); options.backgrounds = EditorGUILayout.Toggle("背景色",options.backgrounds); }
            if (h) { options.sceneSelector = EditorGUILayout.Toggle("场景选择器",options.sceneSelector); options.activation = EditorGUILayout.Toggle("悬停启用开关",options.activation); }
            options.lines = EditorGUILayout.Toggle("层级引导线",options.lines); options.zebra = EditorGUILayout.Toggle("隔行底色",options.zebra);
            options.minimap = EditorGUILayout.Toggle(h ? "组件缩略图" : "内容类型缩略图",options.minimap); options.minimal = EditorGUILayout.Toggle("简洁模式（隐藏默认图标）",options.minimal);
            options.animate = EditorGUILayout.Toggle("展开 / 导航 / 浮窗动画",options.animate);
            if (!h && Application.platform == RuntimePlatform.OSXEditor) options.foldersFirst = EditorGUILayout.Toggle("文件夹优先排序",options.foldersFirst);
            GUILayout.Space(6); GUILayout.Label("快捷键 · 使用鼠标悬停项",EditorStyles.boldLabel);
            options.expand = EditorGUILayout.Toggle("E 展开 / 收起",options.expand); options.isolate = EditorGUILayout.Toggle("Shift+E 隔离展开",options.isolate); options.collapse = EditorGUILayout.Toggle("Ctrl+Shift+E 全部收起",options.collapse);
            if (h)
            {
                options.active = EditorGUILayout.Toggle("A 启用 / 停用",options.active); options.focus = EditorGUILayout.Toggle("F 聚焦",options.focus);
                options.delete = EditorGUILayout.Toggle("X 删除（可撤销）",options.delete); options.defaultParent = EditorGUILayout.Toggle("D 默认父物体 / Shift+D 清除",options.defaultParent);
            }
            if (EditorGUI.EndChangeCheck()) data.Persist();
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("编辑调色板")) WorkspacePaletteEditor.Open(h);
                if (GUILayout.Button("恢复原版默认开关"))
                {
                    data.Changed("恢复功能默认值"); var defaults = new WorkspaceFeatureOptions { navigation = false, automaticIcons = false, lines = false, zebra = false, minimap = false, backgrounds = false, activation = false, sceneSelector = false, minimal = false, twoLineNames = false };
                    if (h) data.hierarchyOptions = defaults; else data.folderOptions = defaults; data.Persist();
                }
            }
            GUILayout.Space(10); GUILayout.Label("数据与团队协作",EditorStyles.boldLabel);
            bool meta = EditorGUILayout.Toggle("文件夹数据存入各自 meta",data.foldersInMeta);
            if (meta != data.foldersInMeta)
            {
                data.Changed("切换文件夹数据存储");
                if (!meta) WorkspaceTeamStorage.MergeFoldersBack(); data.foldersInMeta = meta; data.Persist();
            }
            bool scenes = EditorGUILayout.Toggle("层级数据优先存入场景数据组件",data.hierarchyInScenes);
            if (scenes != data.hierarchyInScenes)
            {
                data.Changed("切换层级数据存储");
                if (!scenes) WorkspaceTeamStorage.MergeScenesBack(); data.hierarchyInScenes = scenes; data.Persist();
            }
            if (data.foldersInMeta && GUILayout.Button("将当前文件夹标记写入各自 meta"))
            { foreach (var mark in data.folderMarks.ToArray()) WorkspaceTeamStorage.WriteFolder(mark.key,mark); WorkspaceAppearance.Refresh(); }
            if (data.hierarchyInScenes)
            {
                EditorGUILayout.HelpBox("只会在你点击下面按钮后创建独立的 EditorOnly 数据根物体；不向 Avatar 挂组件。没有数据组件的场景继续使用项目数据。",MessageType.Info);
                if (GUILayout.Button("为当前场景创建团队数据根")) WorkspaceTeamStorage.Create(SceneManager.GetActiveScene());
            }
            if (GUILayout.Button("导入原 vFolders / vHierarchy 数据…")) WorkspaceMigrationWindow.Open();
            if (WorkspaceAppearanceStore.OriginalActive(h)) EditorGUILayout.HelpBox("原插件仍启用：我们对应的绘制、工具栏和快捷键正在避让。可先导入数据，再在原菜单 Disable。",MessageType.Info);
            if (GUILayout.Button("刷新显示 / 重新检测原插件")) WorkspaceAppearance.Refresh();
        }
    }
}
