using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // SceneVisibility 在 row callback 之后处理同一眼睛列；在宿主入口截获输入、出口画开关。
    internal static class WorkspaceHierarchyActivation
    {
        sealed class Row { internal GameObject go; internal Rect rect; }
        sealed class View
        {
            internal readonly List<Row> rows = new List<Row>();
            internal GameObject pressed;
            internal UnityEngine.Object[] targets;
            internal bool next;
            internal Vector2 origin;
        }
        static readonly Dictionary<int,View> views = new Dictionary<int,View>();
        static View Get(EditorWindow window)
        {
            if (!views.TryGetValue(window.GetInstanceID(),out var view)) views[window.GetInstanceID()] = view = new View();
            return view;
        }
        internal static void Collect(EditorWindow window, GameObject go, Rect row)
        {
            if (!window || !go || Event.current.type != EventType.Repaint) return;
            var view = Get(window);
            // 从嵌套滚动区域转回宿主 OnGUI 坐标；UnclipToWindow 还包含原生标签栏偏移。
            var position = GUIUtility.GUIToScreenPoint(new Vector2(1,row.y))-view.origin;
            view.rows.Add(new Row { go = go, rect = new Rect(position,new Vector2(16,16)) });
        }
        // EditorWindow.SendEvent 的窗口坐标还包含 DockArea 标签栏，供原生事件集成检查定位。
        internal static Rect RectFor(EditorWindow window, GameObject go)
        {
            if (!window || !views.TryGetValue(window.GetInstanceID(),out var view)) return Rect.zero;
            var row = view.rows.FirstOrDefault(r=>r.go==go); if (row==null) return Rect.zero;
            var rect = row.rect; rect.position += view.origin-window.position.position; return rect;
        }
        internal static void BeforeGUI(EditorWindow window)
        {
            var view = Get(window); var e = Event.current;
            view.origin = GUIUtility.GUIToScreenPoint(Vector2.zero);
            int control = GUIUtility.GetControlID("vrclib.hierarchy.active".GetHashCode(),FocusType.Passive);
            bool enabled = WorkspaceAppearance.HierarchyEnabled && WorkspaceAppearanceData.instance.Options(true).activation;
            if (!enabled || e.type == EventType.KeyDown && e.keyCode == KeyCode.Escape)
            { if (GUIUtility.hotControl == control) GUIUtility.hotControl = 0; view.pressed = null; }
            if (enabled && e.type == EventType.MouseDown && e.button == 0 && !e.alt)
            {
                var row = view.rows.FirstOrDefault(r=>r.go && r.rect.Contains(e.mousePosition));
                if (row != null)
                {
                    view.pressed = row.go; view.next = !row.go.activeSelf;
                    view.targets = (Selection.gameObjects.Contains(row.go) ? Selection.gameObjects : new[] { row.go }).Cast<UnityEngine.Object>().ToArray();
                    GUIUtility.hotControl = control; e.Use(); window.Repaint();
                }
            }
            else if (view.pressed && GUIUtility.hotControl == control)
            {
                if (e.type == EventType.MouseUp && e.button == 0)
                {
                    bool inside = view.rows.Any(r=>r.go==view.pressed && r.rect.Contains(e.mousePosition));
                    if (inside) WorkspaceAppearance.SetActive(view.targets.OfType<GameObject>(),view.next);
                    view.pressed = null; view.targets = null; GUIUtility.hotControl = 0; e.Use(); window.Repaint();
                }
                else if (e.type == EventType.MouseDrag) e.Use();
            }
            // 只有重绘时替换行缓存；输入使用上一帧已显示的准确窗口坐标。
            if (e.type == EventType.Repaint) view.rows.Clear();
        }
        internal static void AfterGUI(EditorWindow window)
        {
            if (!WorkspaceAppearance.HierarchyEnabled || !WorkspaceAppearanceData.instance.Options(true).activation || Event.current.alt || Event.current.type != EventType.Repaint) return;
            var view = Get(window); var mouse = Event.current.mousePosition;
            foreach (var row in view.rows)
            {
                bool hovered = mouse.x>=0 && mouse.x<window.position.width && mouse.y>=row.rect.yMin && mouse.y<row.rect.yMax;
                if (!row.go || !hovered && row.go!=view.pressed) continue;
                bool selected = WorkspaceNativeWindow.HierarchyRowSelected(window,row.go.GetInstanceID());
                var background = selected ? window.hasFocus ? new Color(.172f,.365f,.529f) : new Color(.3f,.3f,.3f) : EditorGUIUtility.isProSkin ? new Color(.265f,.265f,.265f) : new Color(.7f,.7f,.7f);
                EditorGUI.DrawRect(row.rect,background);
                EditorStyles.toggle.Draw(row.rect,GUIContent.none,row.rect.Contains(mouse),row.go==view.pressed,row.go.activeSelf,false);
                GUI.Label(row.rect,new GUIContent("","启用 / 停用对象（与 Inspector 顶部相同）"));
            }
        }
        internal static void Forget(EditorWindow window) { if (window) views.Remove(window.GetInstanceID()); }
    }
}
