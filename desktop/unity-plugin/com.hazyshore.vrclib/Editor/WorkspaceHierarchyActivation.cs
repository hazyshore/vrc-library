using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 每行的启用开关共用同一列，绘制和点击使用同一个坐标。
    internal static class WorkspaceHierarchyActivation
    {
        internal const float ToggleSize = 16;
        static readonly Color EyeColor = new Color(1f,.78f,.18f);
        static readonly Color DimEyeColor = new Color(1f,.78f,.18f,.42f);
        static readonly GUIContent EyeTooltip = new GUIContent("", "启用 / 停用对象。按住眼睛上下拖动可批量切换");
        sealed class Row { internal GameObject go; internal Rect rect; }
        sealed class View
        {
            internal readonly List<Row> rows = new List<Row>();
            internal GameObject pressed;
            internal GameObject[] clickTargets;
            internal readonly HashSet<GameObject> swept = new HashSet<GameObject>();
            internal bool next, dragging;
            internal Vector2 origin, lastMouse;
            internal float width, firstRowY, lastRowY;
        }
        static readonly Dictionary<int,View> views = new Dictionary<int,View>();
        static View Get(EditorWindow window)
        {
            if (!views.TryGetValue(window.GetInstanceID(),out var view)) views[window.GetInstanceID()] = view = new View();
            return view;
        }
        internal static void SetViewport(EditorWindow window, Rect viewport)
        {
            if (Event.current.type != EventType.Repaint) return;
            var view = Get(window);
            view.firstRowY = GUIUtility.GUIToScreenPoint(viewport.min).y - view.origin.y;
            view.lastRowY = view.firstRowY + viewport.height;
        }
        internal static bool Collect(EditorWindow window, GameObject go, Rect button)
        {
            if (!window || !go) return false;
            if (Event.current.type != EventType.Repaint) return true;
            var view = Get(window);
            button.position = GUIUtility.GUIToScreenPoint(button.position) - view.origin;
            if (button.yMin < view.firstRowY || button.yMax > view.lastRowY) return false;
            view.rows.Add(new Row { go = go, rect = button });
            return true;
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
            if (view.width != window.position.width) view.rows.Clear();
            view.width = window.position.width;
            view.firstRowY = 0;
            view.lastRowY = window.position.height;
            int control = GUIUtility.GetControlID("vrclib.hierarchy.active".GetHashCode(),FocusType.Passive);
            bool enabled = WorkspaceAppearance.HierarchyEnabled && WorkspaceAppearanceData.instance.Options(true).activation;
            if (!enabled || e.type == EventType.KeyDown && e.keyCode == KeyCode.Escape)
            {
                if (GUIUtility.hotControl == control)
                {
                    GUIUtility.hotControl = 0;
                    if (enabled) e.Use();
                    window.Repaint();
                }
                ResetGesture(view);
            }
            else if (view.swept.Count > 0 && GUIUtility.hotControl != control) ResetGesture(view);
            if (enabled && e.type == EventType.MouseDown && e.button == 0 && !e.alt)
            {
                var row = view.rows.FirstOrDefault(r=>r.go && r.rect.Contains(e.mousePosition));
                if (row != null)
                {
                    view.pressed = row.go; view.next = !row.go.activeSelf;
                    view.clickTargets = Selection.Contains(row.go.GetInstanceID()) ? Selection.gameObjects : new[] { row.go };
                    view.swept.Add(row.go);
                    view.lastMouse = e.mousePosition;
                    GUIUtility.hotControl = control; e.Use(); window.Repaint();
                }
            }
            else if (view.swept.Count > 0 && GUIUtility.hotControl == control)
            {
                if (e.type == EventType.MouseUp && e.button == 0)
                {
                    if (view.dragging) Sweep(view,e.mousePosition);
                    bool inside = view.rows.Any(r=>r.go==view.pressed && r.rect.Contains(e.mousePosition));
                    if (view.dragging || inside)
                    {
                        IEnumerable<GameObject> targets = view.dragging ? view.swept : view.clickTargets;
                        Undo.IncrementCurrentGroup();
                        WorkspaceAppearance.SetActive(targets.Where(go=>go && go.activeSelf!=view.next),view.next);
                    }
                    ResetGesture(view); GUIUtility.hotControl = 0; e.Use(); window.Repaint();
                }
                else if (e.type == EventType.MouseDrag)
                {
                    view.dragging = true;
                    Sweep(view,e.mousePosition);
                    e.Use(); window.Repaint();
                }
            }
            // 只有重绘时替换行缓存；输入使用上一帧已显示的准确窗口坐标。
            if (e.type == EventType.Repaint) view.rows.Clear();
        }
        static void Sweep(View view, Vector2 mouse)
        {
            // Mouse events can jump over several rows at once.
            float top = Mathf.Min(view.lastMouse.y,mouse.y), bottom = Mathf.Max(view.lastMouse.y,mouse.y);
            foreach (var row in view.rows)
            {
                bool crosses = view.lastMouse.x >= row.rect.xMin && view.lastMouse.x < row.rect.xMax &&
                    mouse.x >= row.rect.xMin && mouse.x < row.rect.xMax && top < row.rect.yMax && bottom >= row.rect.yMin;
                if (row.go && (crosses || row.rect.Contains(mouse))) view.swept.Add(row.go);
            }
            view.lastMouse = mouse;
        }
        static void ResetGesture(View view)
        {
            view.pressed = null;
            view.clickTargets = null;
            view.dragging = false;
            view.swept.Clear();
        }
        internal static void AfterGUI(EditorWindow window)
        {
            if (!WorkspaceAppearance.HierarchyEnabled || !WorkspaceAppearanceData.instance.Options(true).activation || Event.current.type != EventType.Repaint) return;
            var view = Get(window);
            foreach (var row in view.rows)
            {
                if (!row.go) continue;
                bool active = view.swept.Contains(row.go) ? view.next : row.go.activeSelf;
                bool enabled = row.go.activeInHierarchy;
                if (view.swept.Count > 0)
                {
                    enabled = active;
                    for (var parent = row.go.transform.parent; enabled && parent; parent = parent.parent)
                        enabled = view.swept.Contains(parent.gameObject) ? view.next : parent.gameObject.activeSelf;
                }
                WorkspaceIcons.Draw(row.rect,active ? "scenevis_visible_hover" : "scenevis_hidden_hover",enabled ? EyeColor : DimEyeColor);
                GUI.Label(row.rect,EyeTooltip);
            }
        }
        internal static void Forget(EditorWindow window) { if (window) views.Remove(window.GetInstanceID()); }
    }
}
