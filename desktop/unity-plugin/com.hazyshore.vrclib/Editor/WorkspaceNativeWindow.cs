using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEngine;
using UnityEngine.UIElements;

namespace Hazyshore.VrcLibrary.Editor
{
    // 接管原生窗口的顶部 20px 工具栏；保留 Unity 自己的树、列表、重命名和拖拽实现。
    [InitializeOnLoad]
    internal static class WorkspaceNativeWindow
    {
        sealed class Binding
        {
            internal EditorWindow window;
            internal object host;
            internal Delegate original, wrapper;
            internal VisualElement marker;
            internal bool hierarchy, navigation;
        }
        static readonly Dictionary<int, Binding> bindings = new Dictionary<int, Binding>();
        internal static EditorWindow Current { get; private set; }
        static WorkspaceHierarchyGuides.View? hierarchyGuideView;
        internal static WorkspaceHierarchyGuides.View HierarchyGuideView =>
            hierarchyGuideView ?? (hierarchyGuideView = WorkspaceHierarchyGuides.ReadView(Current)).Value;
        static Func<int, bool> hierarchySelection;
        internal static bool HierarchyRowSelected(EditorWindow window, int id)
        {
            if (!window) return Selection.Contains(id);
            if (window != Current) return ReadHierarchySelection(window)(id);
            if (hierarchySelection == null) hierarchySelection = ReadHierarchySelection(window);
            return hierarchySelection(id);
        }

        static Func<int, bool> ReadHierarchySelection(EditorWindow window)
        {
            // TreeViewController 在按下鼠标期间优先绘制拖选集合，松开后才提交全局 Selection。
            var tree = WorkspaceTreeCommands.Tree(window, true);
            var drag = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(tree, "m_DragSelection"), "m_HashSet") as HashSet<int>;
            if (drag != null && drag.Count > 0) return drag.Contains;
            var selection = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(tree, "m_CachedSelection"), "m_HashSet") as HashSet<int>;
            if (selection != null) return selection.Contains;
            return Selection.Contains;
        }
        static bool NeedsHierarchyRows(bool hierarchy) => hierarchy &&
            (WorkspaceAppearanceData.instance.Options(true).activation || WorkspaceAppearanceData.instance.Options(true).lines);
        static WorkspaceNativeWindow() { AssemblyReloadEvents.beforeAssemblyReload += RestoreAll; }
        internal static void Sync()
        {
            foreach (var pair in bindings.ToArray())
            {
                var b = pair.Value;
                bool navigation = WorkspaceAppearanceData.instance.navigation && WorkspaceAppearanceData.instance.Options(b.hierarchy).navigation;
                bool enabled = b.window && (navigation || NeedsHierarchyRows(b.hierarchy)) && (b.hierarchy ? WorkspaceAppearance.HierarchyEnabled : WorkspaceAppearance.FoldersEnabled);
                if (!enabled || navigation != b.navigation || !ReferenceEquals(WorkspaceTreeCommands.Member(b.host,"m_OnGUI"),b.wrapper)) { Restore(b); bindings.Remove(pair.Key); }
            }
            foreach (var w in Resources.FindObjectsOfTypeAll<EditorWindow>())
            {
                bool h = w.GetType().Name == "SceneHierarchyWindow";
                if (!h && w.GetType().Name != "ProjectBrowser") continue;
                if (bindings.ContainsKey(w.GetInstanceID())) continue;
                bool navigation = WorkspaceAppearanceData.instance.navigation && WorkspaceAppearanceData.instance.Options(h).navigation;
                if ((!navigation && !NeedsHierarchyRows(h)) || !(h ? WorkspaceAppearance.HierarchyEnabled : WorkspaceAppearance.FoldersEnabled)) continue;
                var host = WorkspaceTreeCommands.Member(w,"m_Parent");
                var actual = WorkspaceTreeCommands.Member(host,"actualView") as EditorWindow;
                if (actual && actual != w) continue;
                var original = WorkspaceTreeCommands.Member(host,"m_OnGUI") as Delegate;
                if (original == null || original.Method.DeclaringType == typeof(WorkspaceNativeWindow)) continue;
                w.rootVisualElement.Q("vrclib-workspace-navigation")?.RemoveFromHierarchy();
                var b = new Binding { window = w, host = host, original = original, hierarchy = h, navigation = navigation };
                b.marker = new VisualElement { name = navigation ? "vrclib-workspace-navigation" : "vrclib-workspace-activation" }; b.marker.style.display = DisplayStyle.None; w.rootVisualElement.Add(b.marker);
                b.wrapper = Delegate.CreateDelegate(original.GetType(),w,typeof(WorkspaceNativeWindow).GetMethod(nameof(DrawWindow),BindingFlags.Static | BindingFlags.NonPublic));
                bindings[w.GetInstanceID()] = b; WorkspaceTreeCommands.Set(host,"m_OnGUI",b.wrapper);
                w.wantsMouseMove = true; w.Repaint();
            }
        }
        static void DrawWindow(EditorWindow window) { if (window && bindings.TryGetValue(window.GetInstanceID(),out var binding)) Draw(binding); }
        static void Draw(Binding b)
        {
            if (!b.window) return;
            var previous = Current;
            var previousGuideView = hierarchyGuideView;
            var previousSelection = hierarchySelection;
            hierarchySelection = null;
            Current = b.window;
            hierarchyGuideView = null;
            var pos = WorkspaceTreeCommands.Member(b.window, "m_Pos");
            try
            {
                if (b.hierarchy) WorkspaceHierarchyActivation.BeforeGUI(b.window);
                if (!b.navigation)
                {
                    DrawOriginal(b,pos,0);
                    if (b.hierarchy) WorkspaceHierarchyActivation.AfterGUI(b.window);
                    return;
                }
                if (!b.hierarchy && Application.platform == RuntimePlatform.OSXEditor) WorkspaceTreeCommands.FolderSort(b.window,WorkspaceAppearanceData.instance.Options(false).foldersFirst);
                WorkspaceTreeAnimation.Step(b.window,b.hierarchy);
                WorkspaceWindowHistory.Tick(b.window,b.hierarchy);
                WorkspaceNavigation.DrawNativeBar(new Rect(0,0,b.window.position.width,26),b.window,b.hierarchy);
                // 原生 toolbar 高 20，新栏高 26。裁掉旧栏，其余原生控件整体向下移动 6。
                GUI.BeginGroup(new Rect(0,26,b.window.position.width,Math.Max(0,b.window.position.height - 26)));
                try
                {
                    GUI.BeginGroup(new Rect(0,-20,b.window.position.width,b.window.position.height));
                    try
                    {
                        DrawOriginal(b,pos,6);
                    }
                    finally { GUI.EndGroup(); }
                }
                finally { GUI.EndGroup(); }
                if (b.hierarchy) WorkspaceHierarchyActivation.AfterGUI(b.window);
            }
            finally { Current = previous; hierarchyGuideView = previousGuideView; hierarchySelection = previousSelection; }
        }
        static void DrawOriginal(Binding b, object pos, float bottomInset)
        {
            bool resized = bottomInset != 0 && pos is Rect;
            if (resized)
            {
                var adjusted = (Rect)pos;
                adjusted.height = Mathf.Max(0,adjusted.height-bottomInset);
                WorkspaceTreeCommands.Set(b.window,"m_Pos",adjusted);
            }
            try
            {
                if (b.hierarchy && WorkspaceAppearanceData.instance.Options(true).activation && Event.current.type == EventType.Repaint &&
                    WorkspaceTreeCommands.Member(b.window,"treeViewRect") is Rect viewport)
                    WorkspaceHierarchyActivation.SetViewport(b.window,viewport);
                InvokeOriginal(b);
            }
            finally { if (resized) WorkspaceTreeCommands.Set(b.window,"m_Pos",pos); }
        }
        static void InvokeOriginal(Binding b)
        {
            try { b.original.DynamicInvoke(); }
            catch (TargetInvocationException exception) when (exception.InnerException is ExitGUIException) { throw exception.InnerException; }
        }
        static void Restore(Binding b)
        {
            if (ReferenceEquals(WorkspaceTreeCommands.Member(b.host,"m_OnGUI"),b.wrapper)) WorkspaceTreeCommands.Set(b.host,"m_OnGUI",b.original);
            b.marker?.RemoveFromHierarchy(); if (b.window) b.window.Repaint();
            if (b.hierarchy) WorkspaceHierarchyActivation.Forget(b.window);
        }
        static void RestoreAll() { foreach (var b in bindings.Values) Restore(b); bindings.Clear(); Current = null; }
    }
}
