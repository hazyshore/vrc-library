using System;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class WorkspaceComponentPopup : EditorWindow
    {
        static WorkspaceComponentPopup floating;
        [SerializeField] Component target;
        [SerializeField] bool pinned;
        [SerializeField] int targetId;
        [SerializeField] float maximumHeight = 700;
        UnityEditor.Editor editor;
        Vector2 scroll, targetPosition, velocity, downMouse, downPosition;
        bool dragging, resizing, resizeVertical, childPicker;
        int resizeSide;
        Vector2 resizePosition;
        double lastTime;
        internal static bool IsFloating(Component c) => floating && floating.target == c;
        internal static void Show(Rect rect, Component component)
        {
            if (!component) return;
            if (floating && floating.target == component) { floating.Close(); return; }
            if (!floating)
            {
                floating = CreateInstance<WorkspaceComponentPopup>(); floating.minSize = new Vector2(220,60);
                var size = new Vector2(350,250); floating.position = new Rect(WorkspacePopupGeometry.Fit(GUIUtility.GUIToScreenPoint(rect.position),size),size); floating.ShowPopup();
            }
            floating.SetTarget(component); floating.targetPosition = WorkspacePopupGeometry.Fit(GUIUtility.GUIToScreenPoint(rect.position),floating.position.size); floating.Focus();
        }
        internal static void Open(Component component) => Show(new Rect(Event.current?.mousePosition ?? Vector2.zero,Vector2.one),component);
        void SetTarget(Component component)
        {
            if (editor) DestroyImmediate(editor); target = component; targetId = component.GetInstanceID();
            editor = UnityEditor.Editor.CreateEditor(component); scroll = Vector2.zero; titleContent = new GUIContent(component.GetType().Name); Repaint();
        }
        internal void SetPinned(bool value)
        {
            pinned = value;
            if (value && floating == this) floating = null;
            if (!value) { if (floating && floating != this) floating.Close(); floating = this; }
            EditorApplication.RepaintHierarchyWindow();
        }
        void OnGUI()
        {
            if (!target) target = EditorUtility.InstanceIDToObject(targetId) as Component;
            if (!target) { Close(); return; }
            if (!editor) SetTarget(target);
            var e = Event.current;
            if (e.type == EventType.KeyDown && e.keyCode == KeyCode.Escape && !pinned) { e.Use(); Close(); return; }
            EditorGUI.DrawRect(new Rect(0,0,position.width,position.height),WorkspaceAppearance.Background);
            var header = new Rect(1,1,position.width - 2,24); EditorGUI.DrawRect(header,EditorGUIUtility.isProSkin ? new Color(.25f,.25f,.25f) : new Color(.82f,.82f,.82f));
            var icon = EditorGUIUtility.ObjectContent(target,target.GetType()).image;
            if (icon && e.type == EventType.Repaint) GUI.DrawTexture(new Rect(8,5,16,16),icon,ScaleMode.ScaleToFit);
            var serialized = new SerializedObject(target); var enabled = serialized.FindProperty("m_Enabled");
            if (enabled != null && enabled.propertyType == SerializedPropertyType.Boolean)
            {
                EditorGUI.BeginChangeCheck(); bool active = GUI.Toggle(new Rect(29,5,16,16),enabled.boolValue,"");
                if (EditorGUI.EndChangeCheck()) { enabled.boolValue = active; serialized.ApplyModifiedProperties(); }
            }
            var pin = new Rect(position.width - 62,2,28,22); var close = new Rect(position.width - 32,2,28,22);
            GUI.Label(new Rect(49,4,Math.Max(1,pin.xMin - 55),20),target.GetType().Name + (pinned ? " · " + target.gameObject.name : ""),EditorStyles.boldLabel);
            if (HeaderButton(pin,false,pinned,pinned ? "取消固定" : "固定窗口")) SetPinned(!pinned);
            if (HeaderButton(close,true,false,"关闭")) { Close(); return; }
            if (e.type == EventType.ContextClick && header.Contains(e.mousePosition)) { ContextMenu(target,header); e.Use(); }
            if (e.type == EventType.MouseDown && e.button == 0 && new Rect(0,0,pin.xMin - 2,24).Contains(e.mousePosition))
            { downMouse = GUIUtility.GUIToScreenPoint(e.mousePosition); downPosition = position.position; dragging = true; GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); e.Use(); }
            if (dragging && e.type == EventType.MouseDrag)
            { SetPinned(true); position = new Rect(downPosition + GUIUtility.GUIToScreenPoint(e.mousePosition) - downMouse,position.size); e.Use(); }
            Rect grip = new Rect(position.width-10,position.height-10,10,10), leftEdge = new Rect(0,25,5,Math.Max(0,position.height-30)), rightEdge = new Rect(position.width-5,25,5,Math.Max(0,position.height-30)), bottom = new Rect(0,position.height-5,position.width,5);
            EditorGUIUtility.AddCursorRect(leftEdge,MouseCursor.ResizeHorizontal); EditorGUIUtility.AddCursorRect(rightEdge,MouseCursor.ResizeHorizontal); EditorGUIUtility.AddCursorRect(bottom,MouseCursor.ResizeVertical); EditorGUIUtility.AddCursorRect(grip,MouseCursor.ResizeUpLeft);
            if (e.type == EventType.MouseDown && (grip.Contains(e.mousePosition) || leftEdge.Contains(e.mousePosition) || rightEdge.Contains(e.mousePosition) || bottom.Contains(e.mousePosition)))
            { resizing = true; resizeSide = leftEdge.Contains(e.mousePosition) ? -1 : rightEdge.Contains(e.mousePosition) || grip.Contains(e.mousePosition) ? 1 : 0; resizeVertical = bottom.Contains(e.mousePosition) || grip.Contains(e.mousePosition); downMouse = GUIUtility.GUIToScreenPoint(e.mousePosition); downPosition = position.size; resizePosition = position.position; GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); e.Use(); }
            if (resizing && e.type == EventType.MouseDrag)
            {
                var delta = GUIUtility.GUIToScreenPoint(e.mousePosition)-downMouse; var size = downPosition;
                size.x = Math.Max(220,downPosition.x+delta.x*resizeSide); if (resizeVertical) { size.y = Math.Max(70,downPosition.y+delta.y); maximumHeight = size.y; }
                position = new Rect(resizeSide < 0 ? resizePosition+new Vector2(downPosition.x-size.x,0) : position.position,size); e.Use();
            }
            if (e.type == EventType.MouseUp && (dragging || resizing)) { dragging = resizing = false; GUIUtility.hotControl = 0; e.Use(); }
            GUILayout.Space(27); float labelWidth = EditorGUIUtility.labelWidth; EditorGUIUtility.labelWidth = Math.Max(120,position.width * .4f);
            try
            {
                scroll = EditorGUILayout.BeginScrollView(scroll);
                using (new EditorGUILayout.VerticalScope(GUILayout.ExpandHeight(false))) { editor.OnInspectorGUI(); }
                var end = GUILayoutUtility.GetLastRect(); EditorGUILayout.EndScrollView();
                if (e.type == EventType.Repaint && !resizing && end.height > 0)
                {
                    float height = Math.Min(maximumHeight,Math.Max(60,end.height + 38));
                    if (Math.Abs(position.height - height) > 1) position = new Rect(position.position,new Vector2(position.width,height));
                }
            }
            finally { EditorGUIUtility.labelWidth = labelWidth; }
            if (e.type == EventType.MouseMove || e.type == EventType.MouseLeaveWindow || e.type == EventType.MouseEnterWindow) Repaint();
        }
        bool HeaderButton(Rect rect, bool close, bool selected, string tooltip)
        {
            var e = Event.current;
            int id = GUIUtility.GetControlID(close ? 0x56524343 : 0x56524350,FocusType.Keyboard,rect);
            bool hover = rect.Contains(e.mousePosition), clicked = false;
            switch (e.GetTypeForControl(id))
            {
                case EventType.MouseDown:
                    if (e.button == 0 && hover) { GUIUtility.hotControl = id; GUIUtility.keyboardControl = id; e.Use(); Repaint(); }
                    break;
                case EventType.MouseUp:
                    if (e.button == 0 && GUIUtility.hotControl == id) { GUIUtility.hotControl = 0; clicked = hover; e.Use(); Repaint(); }
                    break;
                case EventType.KeyDown:
                    if (GUIUtility.keyboardControl == id && (e.keyCode == KeyCode.Space || e.keyCode == KeyCode.Return)) { clicked = true; e.Use(); }
                    break;
                case EventType.Repaint:
                    bool pressed = GUIUtility.hotControl == id && hover;
                    bool dark = EditorGUIUtility.isProSkin;
                    if (hover || selected || GUIUtility.keyboardControl == id)
                    {
                        Color background = close && hover ? (pressed ? new Color(.61f,.15f,.17f) : new Color(.77f,.23f,.25f))
                            : selected ? (dark ? new Color(.20f,.37f,.52f) : new Color(.57f,.73f,.87f))
                            : dark ? new Color(.35f,.35f,.35f) : new Color(.72f,.72f,.72f);
                        if (pressed && !close) background *= new Color(.8f,.8f,.8f,1);
                        EditorGUI.DrawRect(rect,background);
                    }
                    var previous = Handles.color;
                    Handles.BeginGUI();
                    try
                    {
                        Handles.color = close && hover ? Color.white : dark ? new Color(.87f,.87f,.87f) : new Color(.22f,.22f,.22f);
                        var center = rect.center;
                        if (close)
                        {
                            Handles.DrawAAPolyLine(1.6f,center + new Vector2(-4,-4),center + new Vector2(4,4));
                            Handles.DrawAAPolyLine(1.6f,center + new Vector2(4,-4),center + new Vector2(-4,4));
                        }
                        else
                        {
                            // A compact pushpin instead of a font glyph: stable alignment at every DPI.
                            float angle = selected ? 0 : -35 * Mathf.Deg2Rad;
                            Func<float,float,Vector3> point = (x,y) => center + new Vector2(x*Mathf.Cos(angle)-y*Mathf.Sin(angle),x*Mathf.Sin(angle)+y*Mathf.Cos(angle));
                            Handles.DrawAAPolyLine(1.5f,point(-3,-5),point(3,-5),point(2,-1),point(4,1),point(-4,1),point(-2,-1),point(-3,-5));
                            Handles.DrawAAPolyLine(1.5f,point(0,1),point(0,6));
                        }
                    }
                    finally { Handles.EndGUI(); Handles.color = previous; }
                    break;
            }
            GUI.Label(rect,new GUIContent("",tooltip),GUIStyle.none);
            return clicked;
        }
        internal static void ContextMenu(Component component, Rect rect)
        {
            var native = typeof(EditorUtility).GetMethods(BindingFlags.Static | BindingFlags.NonPublic | BindingFlags.Public).FirstOrDefault(m => m.Name == "DisplayObjectContextMenu" && m.GetParameters().Length == 3 && m.GetParameters()[1].ParameterType == typeof(UnityEngine.Object));
            if (native != null) { native.Invoke(null,new object[] { rect,component,0 }); return; }
            var menu = new GenericMenu();
            menu.AddItem(new GUIContent("复制组件"),false,() => UnityEditorInternal.ComponentUtility.CopyComponent(component));
            menu.AddItem(new GUIContent("粘贴数值"),false,() => { Undo.RecordObject(component,"粘贴组件数值"); UnityEditorInternal.ComponentUtility.PasteComponentValues(component); PrefabUtility.RecordPrefabInstancePropertyModifications(component); });
            menu.AddItem(new GUIContent("重置"),false,() => { Undo.RecordObject(component,"重置组件"); typeof(Unsupported).GetMethod("SmartReset",BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic)?.Invoke(null,new object[] { component }); });
            if (!(component is Transform)) menu.AddItem(new GUIContent("移除组件"),false,() => Undo.DestroyObjectImmediate(component));
            menu.ShowAsContext();
        }
        void Update()
        {
            if (!pinned && childPicker && !WorkspacePopupGeometry.IsChildPicker(focusedWindow) && focusedWindow != this) { Close(); return; }
            if (pinned || dragging || resizing) return;
            var now = EditorApplication.timeSinceStartup; float dt = (float)Math.Min(.05,now - lastTime); lastTime = now;
            if (Vector2.Distance(position.position,targetPosition) > .25f)
            { var p = WorkspaceAppearanceData.instance.Options(true).animate ? Vector2.SmoothDamp(position.position,targetPosition,ref velocity,.09f,Mathf.Infinity,Math.Max(.001f,dt)) : targetPosition; position = new Rect(p,position.size); Repaint(); }
        }
        void OnEnable() { wantsMouseMove = true; wantsMouseEnterLeaveWindow = true; }
        void OnDisable() { if (editor) DestroyImmediate(editor); if (floating == this) floating = null; EditorApplication.RepaintHierarchyWindow(); }
        void OnLostFocus() { if (pinned) return; EditorApplication.delayCall += () => { if (!this || pinned || focusedWindow == this) return; childPicker = WorkspacePopupGeometry.IsChildPicker(focusedWindow); if (!childPicker && !(focusedWindow is WorkspaceComponentPopup)) Close(); }; }
    }
}
