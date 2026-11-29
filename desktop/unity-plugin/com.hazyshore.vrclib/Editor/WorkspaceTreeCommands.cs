using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [InitializeOnLoad]
    internal static class WorkspaceTreeCommands
    {
        internal const BindingFlags Flags = BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic;
        sealed class Hover { internal int id; internal Rect screen; }
        static readonly Dictionary<int, Hover> hovered = new Dictionary<int, Hover>();
        static readonly Dictionary<int, Vector2> mouse = new Dictionary<int, Vector2>();
        static FieldInfo globalField;
        static Delegate globalCallback;
        static WorkspaceTreeCommands()
        {
            globalField = typeof(EditorApplication).GetField("globalEventHandler", BindingFlags.Static | BindingFlags.NonPublic);
            if (globalField != null)
            {
                globalCallback = Delegate.CreateDelegate(globalField.FieldType, typeof(WorkspaceTreeCommands).GetMethod(nameof(GlobalEvent), BindingFlags.Static | BindingFlags.NonPublic));
                globalField.SetValue(null, Delegate.Combine(globalField.GetValue(null) as Delegate, globalCallback));
                AssemblyReloadEvents.beforeAssemblyReload += () => globalField.SetValue(null, Delegate.Remove(globalField.GetValue(null) as Delegate, globalCallback));
            }
        }
        static void GlobalEvent()
        {
            var window = EditorWindow.mouseOverWindow; if (!window || Event.current == null) return;
            bool hierarchy = window.GetType().Name == "SceneHierarchyWindow";
            if (!hierarchy && window.GetType().Name != "ProjectBrowser") return;
            if (!(hierarchy ? WorkspaceAppearance.HierarchyEnabled : WorkspaceAppearance.FoldersEnabled)) return;
            if (!hierarchy && Event.current.type == EventType.MouseDown && (Event.current.button == 3 || Event.current.button == 4))
            { WorkspaceWindowHistory.Move(window, Event.current.button == 3 ? -1 : 1); Event.current.Use(); return; }
            bool global = Event.current.keyCode == KeyCode.E && Event.current.shift && (Event.current.control || Event.current.command) || Event.current.keyCode == KeyCode.D && Event.current.shift;
            if (Hovered(window) == 0 && !global) return;
            Handle(Event.current, hierarchy, window);
        }
        internal static void Observe(EditorWindow window, int id, Rect rect)
        {
            if (!window) return; window.wantsMouseMove = true;
            mouse[window.GetInstanceID()] = GUIUtility.GUIToScreenPoint(Event.current.mousePosition);
            if (Event.current.type == EventType.Layout) hovered.Remove(window.GetInstanceID());
            if (!rect.Contains(Event.current.mousePosition)) return;
            var pos = GUIUtility.GUIToScreenPoint(rect.position);
            hovered[window.GetInstanceID()] = new Hover { id = id, screen = new Rect(pos, rect.size) };
        }
        internal static int Hovered(EditorWindow window) => window && hovered.TryGetValue(window.GetInstanceID(),out var h) && mouse.TryGetValue(window.GetInstanceID(),out var p) && h.screen.Contains(p) ? h.id : 0;
        internal static object Member(object target, string name)
        {
            if (target == null) return null;
            for (var t = target.GetType(); t != null; t = t.BaseType)
            {
                var f = t.GetField(name, Flags); if (f != null) return f.GetValue(target);
                var p = t.GetProperty(name, Flags); if (p != null) return p.GetValue(target);
            }
            return null;
        }
        internal static bool Set(object target, string name, object value)
        {
            if (target == null) return false;
            for (var t = target.GetType(); t != null; t = t.BaseType)
            {
                var f = t.GetField(name, Flags); if (f != null) { f.SetValue(target, value); return true; }
                var p = t.GetProperty(name, Flags); if (p?.CanWrite == true) { p.SetValue(target, value); return true; }
            }
            return false;
        }
        internal static object Call(object target, string name, params object[] args)
        {
            if (target == null) return null;
            var method = target.GetType().GetMethods(Flags).FirstOrDefault(m => m.Name == name && m.GetParameters().Length == args.Length && m.GetParameters().Select((p, i) => args[i] == null || p.ParameterType.IsInstanceOfType(args[i])).All(x => x));
            return method?.Invoke(target, args);
        }
        internal static EditorWindow FindWindow(bool hierarchy)
        {
            string name = hierarchy ? "SceneHierarchyWindow" : "ProjectBrowser";
            if (WorkspaceNativeWindow.Current && WorkspaceNativeWindow.Current.GetType().Name == name) return WorkspaceNativeWindow.Current;
            var mouse = EditorWindow.mouseOverWindow; if (mouse && mouse.GetType().Name == name) return mouse;
            var focused = EditorWindow.focusedWindow; if (focused && focused.GetType().Name == name) return focused;
            return Resources.FindObjectsOfTypeAll<EditorWindow>().FirstOrDefault(w => w.GetType().Name == name);
        }
        internal static object Tree(EditorWindow window, bool hierarchy)
        {
            if (!window) return null;
            if (hierarchy) return Member(Member(window, "m_SceneHierarchy"), "treeView");
            if (Member(window, "m_FolderTree") == null && Member(window, "m_AssetTree") == null && Event.current != null) Call(window, "Init");
            return Convert.ToInt32(Member(window, "m_ViewMode") ?? 0) == 1 ? Member(window, "m_FolderTree") : Member(window, "m_AssetTree");
        }
        internal static int[] Expanded(EditorWindow w, bool h) => (Call(Member(Tree(w,h), "data"), "GetExpandedIDs") as IEnumerable<int>)?.ToArray() ?? Array.Empty<int>();
        internal static void SetExpanded(EditorWindow w, bool h, IEnumerable<int> ids) => Call(Member(Tree(w,h), "data"), "SetExpandedIDs", ids.ToArray());
        internal static Vector2 Scroll(EditorWindow w, bool h) => Member(Member(Tree(w,h), "state"), "scrollPos") is Vector2 pos ? pos : Vector2.zero;
        internal static void SetScroll(EditorWindow w, bool h, Vector2 value) { Set(Member(Tree(w,h), "state"), "scrollPos", value); w.Repaint(); }
        internal static void FolderSort(EditorWindow window, bool enabled)
        {
            bool two = Convert.ToInt32(Member(window,"m_ViewMode") ?? 0)==1;
            var target = two ? Member(window,"m_ListArea") : Member(Member(window,"m_AssetTree"),"data");
            if (target != null && Member(target,"foldersFirst") is bool current && current != enabled && Set(target,"foldersFirst",enabled))
            { if (two) Call(window,"InitListArea"); else Call(Member(window,"m_AssetTree"),"ReloadData"); }
        }
        internal static int[] Parents(int id, bool hierarchy)
        {
            var result = new List<int>();
            if (hierarchy)
            {
                var go = EditorUtility.InstanceIDToObject(id) as GameObject; if (!go) return result.ToArray();
                for (var t = go.transform.parent; t; t = t.parent) result.Add(t.gameObject.GetInstanceID()); result.Add(go.scene.handle);
            }
            else
            {
                for (var path = WorkspaceAppearanceStore.Parent(AssetDatabase.GetAssetPath(id)); !string.IsNullOrEmpty(path); path = WorkspaceAppearanceStore.Parent(path))
                { var folder = AssetDatabase.LoadAssetAtPath<DefaultAsset>(path); if (folder) result.Add(folder.GetInstanceID()); }
            }
            return result.ToArray();
        }
        internal static bool Expand(bool hierarchy, string action, EditorWindow window = null, int target = 0)
        {
            window = window ? window : FindWindow(hierarchy);
            try
            {
                var tree = Tree(window, hierarchy); var data = Member(tree, "data");
                if (data == null) throw new NotSupportedException();
                var ids = new HashSet<int>(Expanded(window,hierarchy));
                var selected = target != 0 ? new[] { target } : hierarchy ? Selection.gameObjects.Select(g => g.GetInstanceID()).ToArray() : Selection.objects.Where(o => AssetDatabase.IsValidFolder(AssetDatabase.GetAssetPath(o))).Select(o => o.GetInstanceID()).ToArray();
                if (action != "collapse" && selected.Length == 0) return false;
                if (action == "collapse")
                {
                    if (hierarchy) ids.RemoveWhere(id => EditorUtility.InstanceIDToObject(id) is GameObject);
                    else ids.RemoveWhere(id => { var path = AssetDatabase.GetAssetPath(id); return !string.IsNullOrEmpty(path) && path != "Assets" && path != "Packages"; });
                }
                else if (action == "isolate")
                {
                    var keep = selected.SelectMany(id => Parents(id,hierarchy)).Concat(selected).ToHashSet();
                    var candidates = ids.Where(id => !keep.Contains(id) && (!hierarchy || !(EditorUtility.InstanceIDToObject(selected[0]) is GameObject) || EditorUtility.InstanceIDToObject(id) is GameObject)).ToHashSet();
                    var close = candidates.Where(id => !Parents(id,hierarchy).Any(candidates.Contains)).ToArray(); ids.ExceptWith(close);
                    foreach (var id in selected)
                    {
                        ids.Add(id);
                        ids.UnionWith(Parents(id,hierarchy));
                    }
                }
                else
                {
                    bool open = selected.Any(id => !ids.Contains(id));
                    if (selected.Length == 1 && WorkspaceAppearanceData.instance.Options(hierarchy).animate && Event.current != null && tree.GetType().GetMethods(Flags).Any(m => m.Name == "ChangeFoldingForSingleItem"))
                    { Call(tree, "ChangeFoldingForSingleItem", selected[0], open); window.Repaint(); return true; }
                    foreach (var id in selected) { if (open) ids.Add(id); else ids.Remove(id); }
                }
                WorkspaceTreeAnimation.Set(window, hierarchy, ids.ToArray(), action == "collapse" ? Vector2.zero : Scroll(window,hierarchy)); window.Repaint(); return true;
            }
            catch (Exception e)
            {
                Debug.LogWarning("[VRC 素材库] 工作区树操作未执行：" + (hierarchy ? "Hierarchy" : "Project") + " / " + e.GetBaseException().Message);
                if (window) window.ShowNotification(new GUIContent("当前 Unity 的树接口不兼容，请使用原生展开箭头。")); return false;
            }
        }
        static readonly Func<Transform> getDefaultParent = BindDefaultParent();
        static Func<Transform> BindDefaultParent()
        {
            var method = typeof(SceneView).GetMethod("GetDefaultParentObjectIfSet", BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic);
            return method == null ? null : Delegate.CreateDelegate(typeof(Func<Transform>), method, false) as Func<Transform>;
        }
        internal static GameObject DefaultParent => getDefaultParent?.Invoke() is Transform t && t ? t.gameObject : null;
        // editingTextField 只管 IMGUI；UI Toolkit 的输入框要看当前窗口的焦点。
        static bool TypingInUIToolkit()
        {
            var window = EditorWindow.focusedWindow; if (!window) return false;
            for (var element = window.rootVisualElement.panel?.focusController?.focusedElement as UnityEngine.UIElements.VisualElement; element != null; element = element.parent)
                if (element.ClassListContains("unity-base-text-field")) return true;
            return false;
        }
        static double lastDeleteKey;
        internal static void Handle(Event e, bool hierarchy, EditorWindow explicitWindow = null)
        {
            if (!WorkspaceAppearanceData.instance.shortcuts || e.type != EventType.KeyDown || EditorGUIUtility.editingTextField || TypingInUIToolkit()) return;
            var window = explicitWindow ? explicitWindow : EditorWindow.focusedWindow;
            if (!window || window.GetType().Name != (hierarchy ? "SceneHierarchyWindow" : "ProjectBrowser")) return;
            var options = WorkspaceAppearanceData.instance.Options(hierarchy);
            if (e.alt || (e.control || e.command) && !(e.shift && e.keyCode == KeyCode.E)) return;
            int id = Hovered(window); var hoveredGo = id != 0 ? EditorUtility.InstanceIDToObject(id) as GameObject : null;
            bool handled = false;
            if (e.keyCode == KeyCode.E)
            {
                string action = (e.control || e.command) && e.shift ? "collapse" : e.shift ? "isolate" : "toggle";
                if (action == "toggle" && Tools.viewTool == ViewTool.FPS) return;
                if (action == "collapse" ? options.collapse : action == "isolate" ? options.isolate : options.expand) handled = Expand(hierarchy, action, window, id);
            }
            else if (hierarchy)
            {
                var objects = hoveredGo ? (Selection.gameObjects.Contains(hoveredGo) ? Selection.gameObjects : new[] { hoveredGo }) : explicitWindow ? Array.Empty<GameObject>() : Selection.gameObjects;
                if (e.keyCode == KeyCode.D && options.defaultParent)
                {
                    if (e.shift || objects.FirstOrDefault() == DefaultParent) EditorUtility.ClearDefaultParentObject();
                    else if (objects.Length > 0) EditorUtility.SetDefaultParentObject(objects[0]);
                    handled = true;
                }
                else if (objects.Length > 0 && !e.shift)
                {
                    if (e.keyCode == KeyCode.A && options.active && Tools.viewTool != ViewTool.FPS) { WorkspaceAppearance.SetActive(objects, !objects.Any(go => go.activeSelf)); handled = true; }
                    else if (e.keyCode == KeyCode.F && options.focus && SceneView.lastActiveSceneView)
                    {
                        var go = hoveredGo ? hoveredGo : objects[0]; var renderers = go.GetComponentsInChildren<Renderer>(true);
                        var bounds = new Bounds(go.transform.position, Vector3.one * .1f);
                        if (renderers.Length > 0) { bounds = renderers[0].bounds; foreach (var r in renderers.Skip(1)) bounds.Encapsulate(r.bounds); }
                        SceneView.lastActiveSceneView.Frame(bounds, false); handled = true;
                    }
                    else if (e.keyCode == KeyCode.X && options.delete)
                    {
                        // 按住不放时系统连发 KeyDown，列表上移后鼠标下面又是另一个物体；只认第一下。
                        bool repeat = EditorApplication.timeSinceStartup - lastDeleteKey < .3; lastDeleteKey = EditorApplication.timeSinceStartup;
                        if (!repeat) foreach (var go in objects.Where(g => g && !EditorUtility.IsPersistent(g) && !objects.Any(parent => parent != g && g.transform.IsChildOf(parent.transform))).ToArray()) Undo.DestroyObjectImmediate(go);
                        handled = true;
                    }
                }
            }
            if (handled) e.Use();
        }
    }

    [InitializeOnLoad]
    internal static class WorkspaceTreeAnimation
    {
        sealed class Animation
        {
            internal EditorWindow window; internal bool hierarchy, applied;
            internal int[] ids; internal Vector2 start, end; internal double time, lastStep;
            internal Queue<KeyValuePair<int,bool>> queue = new Queue<KeyValuePair<int,bool>>();
        }
        static readonly Dictionary<int,Animation> running = new Dictionary<int,Animation>();
        static WorkspaceTreeAnimation() { EditorApplication.update += Tick; }
        internal static bool Running(EditorWindow window) => window && running.ContainsKey(window.GetInstanceID());
        static bool NativeAnimating(EditorWindow w, bool h) => WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Tree(w,h),"m_ExpansionAnimator"),"isAnimating") is bool value && value;
        internal static void Set(EditorWindow window, bool hierarchy, int[] ids, Vector2 scroll)
        {
            if (!window) return;
            var before = WorkspaceTreeCommands.Expanded(window,hierarchy).ToHashSet(); var after = ids.ToHashSet();
            if (!WorkspaceAppearanceData.instance.Options(hierarchy).animate)
            { running.Remove(window.GetInstanceID()); WorkspaceTreeCommands.SetExpanded(window,hierarchy,ids); WorkspaceTreeCommands.SetScroll(window,hierarchy,scroll); return; }
            var a = new Animation { window = window, hierarchy = hierarchy, ids = ids, start = WorkspaceTreeCommands.Scroll(window,hierarchy), end = scroll, time = EditorApplication.timeSinceStartup };
            var close = before.Except(after).ToHashSet();
            foreach (var id in close.Where(id => !WorkspaceTreeCommands.Parents(id,hierarchy).Any(close.Contains)).OrderBy(id => WorkspaceTreeCommands.Parents(id,hierarchy).Length)) a.queue.Enqueue(new KeyValuePair<int,bool>(id,false));
            foreach (var id in after.Except(before).OrderBy(id => WorkspaceTreeCommands.Parents(id,hierarchy).Length)) a.queue.Enqueue(new KeyValuePair<int,bool>(id,true));
            if (a.queue.Count == 0) { WorkspaceTreeCommands.SetExpanded(window,hierarchy,ids); a.applied = true; }
            running[window.GetInstanceID()] = a; window.Repaint();
        }
        internal static void Step(EditorWindow window, bool hierarchy)
        {
            if (!window || !running.TryGetValue(window.GetInstanceID(),out var a) || a.applied || Event.current == null || Event.current.type != EventType.Layout) return;
            if (EditorApplication.timeSinceStartup - a.lastStep < .01 || NativeAnimating(window,hierarchy)) return; a.lastStep = EditorApplication.timeSinceStartup;
            if (a.queue.Count > 0)
            {
                var op = a.queue.Dequeue(); var tree = WorkspaceTreeCommands.Tree(window,hierarchy);
                var item = WorkspaceTreeCommands.Call(tree,"FindItem",op.Key) ?? WorkspaceTreeCommands.Call(WorkspaceTreeCommands.Member(tree,"data"),"FindItem",op.Key);
                if (item != null) WorkspaceTreeCommands.Call(tree,"ChangeFoldingForSingleItem",op.Key,op.Value);
            }
            else { WorkspaceTreeCommands.SetExpanded(window,hierarchy,a.ids); a.applied = true; }
        }
        static void Tick()
        {
            foreach (var pair in running.ToArray())
            {
                var a = pair.Value; if (!a.window) { running.Remove(pair.Key); continue; }
                if (!(a.hierarchy ? WorkspaceAppearance.HierarchyEnabled : WorkspaceAppearance.FoldersEnabled)) { WorkspaceTreeCommands.SetExpanded(a.window,a.hierarchy,a.ids); running.Remove(pair.Key); continue; }
                float t = Mathf.Clamp01((float)(EditorApplication.timeSinceStartup - a.time) / .2f); t = t*t*(3-2*t);
                WorkspaceTreeCommands.SetScroll(a.window,a.hierarchy,Vector2.LerpUnclamped(a.start,a.end,t));
                if (a.applied && !NativeAnimating(a.window,a.hierarchy) && t >= 1) running.Remove(pair.Key);
            }
        }
    }
}
