using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 预览只进入绘制缓存；点击才提交，Esc / 失焦不会改工程或产生撤销记录。
    internal sealed class WorkspacePaletteSession
    {
        internal static WorkspacePaletteSession Current;
        internal readonly bool hierarchy;
        internal readonly Dictionary<string, WorkspaceMark> initial = new Dictionary<string, WorkspaceMark>();
        internal readonly Dictionary<string, WorkspaceMark> preview = new Dictionary<string, WorkspaceMark>();
        internal WorkspacePaletteSession(bool h, IEnumerable<string> keys)
        {
            hierarchy = h; Current = null;
            foreach (var key in keys.Distinct())
            {
                var go = h ? WorkspaceAppearanceStore.ResolveObject(key) : null;
                var own = h ? (go ? WorkspaceAppearanceStore.OwnObject(go) : null) : WorkspaceAppearanceStore.OwnFolder(key);
                initial[key] = own?.Copy();
            }
            Current = this;
        }
        internal void Hover(int color, string icon, bool recursive)
        {
            preview.Clear();
            foreach (var pair in initial)
            {
                var mark = pair.Value?.Copy() ?? new WorkspaceMark();
                mark.iconRecursive |= mark.recursive; mark.colorRecursive |= mark.recursive; mark.recursive = false;
                if (color >= 0) { mark.color = Color.clear; mark.colorIndex = color; mark.colorRecursive = recursive; }
                if (icon != null) { mark.icon = icon; mark.iconRecursive = recursive; }
                preview[pair.Key] = mark;
            }
            WorkspaceAppearance.Refresh();
        }
        internal void ResetPreview() { if (preview.Count == 0) return; preview.Clear(); WorkspaceAppearance.Refresh(); }
        internal void Finish(bool commit)
        {
            if (Current == this) Current = null;
            if (commit && preview.Count > 0)
            {
                Undo.IncrementCurrentGroup(); var group = Undo.GetCurrentGroup(); Undo.SetCurrentGroupName("设置颜色与图标");
                foreach (var pair in preview)
                {
                    if (hierarchy) { var go = WorkspaceAppearanceStore.ResolveObject(pair.Key); if (go) WorkspaceAppearanceStore.SetObjects(new[] { go }, pair.Value); }
                    else WorkspaceAppearanceStore.SetFolders(new[] { pair.Key }, pair.Value);
                }
                Undo.CollapseUndoOperations(group);
            }
            WorkspaceAppearance.Refresh();
        }
        internal static bool TryGet(bool h, string key, out WorkspaceMark mark)
        {
            mark = null;
            return Current != null && Current.hierarchy == h && Current.preview.TryGetValue(key, out mark);
        }
    }

    internal sealed class WorkspacePalette : EditorWindow
    {
        static WorkspacePalette floating;
        WorkspacePaletteSession session;
        bool committed;
        int hoveredColor = -1;
        string hoveredIcon;
        Vector2 targetPosition, velocity;
        double lastTime;
        internal static void ShowFolders(Rect rect, string[] guids) => Show(rect, false, guids.Where(g => AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(g))));
        internal static void ShowObjects(Rect rect, GameObject[] objects) => Show(rect, true, objects.Where(g => g && !EditorUtility.IsPersistent(g)).Select(WorkspaceAppearanceStore.ObjectKey).Where(k => !string.IsNullOrEmpty(k)));
        static void Show(Rect rect, bool h, IEnumerable<string> keys)
        {
            var list = keys.ToArray(); if (list.Length == 0) return;
            if (floating && floating.session != null && floating.session.hierarchy == h && floating.session.initial.Keys.SequenceEqual(list)) { floating.Close(); return; }
            bool reuse = floating;
            var w = reuse ? floating : (floating = CreateInstance<WorkspacePalette>());
            if (reuse) w.session?.Finish(false);
            w.committed = false; w.lastHover = null;
            w.session = new WorkspacePaletteSession(h, list);
            var palette = WorkspaceAppearanceData.instance.Palette(h);
            int columns = Math.Max(palette.colors.Count + 1, palette.rows.Where(r => r.enabled).Select(r => r.icons.Count + 1).DefaultIfEmpty(1).Max());
            float width = Math.Max(180, Math.Min(700, columns * 20 + 24));
            int visibleColumns = Math.Max(1,(int)((width-24)/20));
            float height = 12+(palette.colorsEnabled ? Mathf.Ceil((palette.colors.Count+1)/(float)visibleColumns)*20+14 : 0)+34;
            bool firstRow = true;
            foreach (var row in palette.rows.Where(r=>r.enabled && r.icons.Count>0)) { height += Mathf.Ceil((row.icons.Count+(firstRow?1:0))/(float)visibleColumns)*21; firstRow=false; }
            var point = Event.current != null ? GUIUtility.GUIToScreenPoint(new Vector2(rect.xMax+10,rect.y-(rect.height>22 ? 5 : 13))) : (EditorWindow.focusedWindow ? EditorWindow.focusedWindow.position.position : Vector2.zero)+rect.position;
            var size = new Vector2(width,Math.Max(70,height)); point = WorkspacePopupGeometry.Fit(point,size);
            w.targetPosition = point; w.position = new Rect(reuse ? w.position.position : point,size); if (!reuse) w.ShowPopup(); w.Focus();
            if (list.Length > 1) Selection.objects = Array.Empty<UnityEngine.Object>();
        }
        void OnGUI()
        {
            if (session == null) { Close(); return; }
            var palette = WorkspaceAppearanceData.instance.Palette(session.hierarchy);
            var e = Event.current;
            if (e.type == EventType.KeyDown && e.keyCode == KeyCode.Escape) { e.Use(); Close(); return; }
            EditorGUI.DrawRect(new Rect(0, 0, position.width, position.height), EditorGUIUtility.isProSkin ? new Color(.23f,.23f,.23f) : new Color(.75f,.75f,.75f));
            hoveredColor = -1; hoveredIcon = null; float y = 12; int columns = Math.Max(1,(int)((position.width-24)/20));
            if (palette.colorsEnabled)
            {
                for (int i = 0; i <= palette.colors.Count; i++)
                {
                    var r = new Rect(12+(i%columns)*20,y+(i/columns)*20,20,20);
                    if (r.Contains(e.mousePosition)) { hoveredColor = i; EditorGUI.DrawRect(r, new Color(1,1,1,.18f)); }
                    if (i == 0) GUI.Label(r, "×", EditorStyles.centeredGreyMiniLabel);
                    else { var c = palette.colors[i - 1]; c.a = 1; EditorGUI.DrawRect(new Rect(r.x + 5, r.y + 5, 10, 10), c); }
                    if (e.alt && r.Contains(e.mousePosition)) GUI.Label(new Rect(r.x + 10,r.y + 10,10,10), "↳", EditorStyles.miniLabel);
                }
                y += Mathf.Ceil((palette.colors.Count+1)/(float)columns)*20+14;
            }
            bool first = true;
            foreach (var row in palette.rows.Where(r => r.enabled && r.icons.Count > 0))
            {
                int offset = first ? 1 : 0;
                for (int i = 0; i < row.icons.Count + offset; i++)
                {
                    string icon = i < offset ? "" : row.icons[i - offset];
                    var r = new Rect(12+(i%columns)*20,y+(i/columns)*21,20,20);
                    if (r.Contains(e.mousePosition)) { hoveredIcon = icon; EditorGUI.DrawRect(r, new Color(1,1,1,.18f)); }
                    if (icon.Length == 0) GUI.Label(r, "×", EditorStyles.centeredGreyMiniLabel);
                    else WorkspaceIcons.Draw(new Rect(r.x+2,r.y+2,16,16),icon,Color.white);
                    if (icon.Length>0 && e.type == EventType.ContextClick && r.Contains(e.mousePosition))
                    {
                        int rowIndex = palette.rows.IndexOf(row), slot = i-offset; bool h = session.hierarchy;
                        var menu = new GenericMenu();
                        menu.AddItem(new GUIContent("替换这个图标选项…"),false,()=>OpenPicker(key=>WorkspaceIconCustomization.Replace(h,rowIndex,slot,key)));
                        menu.AddItem(new GUIContent("在这行添加图标…"),false,()=>OpenPicker(key=>WorkspaceIconCustomization.Add(h,key,rowIndex)));
                        menu.AddItem(new GUIContent("编辑整套调色板…"),false,()=>{ Close(); WorkspacePaletteEditor.Open(h); });
                        session.ResetPreview(); menu.ShowAsContext(); e.Use(); return;
                    }
                    if (e.alt && r.Contains(e.mousePosition)) GUI.Label(new Rect(r.x + 10,r.y + 10,10,10), "↳", EditorStyles.miniLabel);
                }
                y += Mathf.Ceil((row.icons.Count+offset)/(float)columns)*21; first = false;
            }
            float buttonWidth = (position.width-26)/2;
            if (GUI.Button(new Rect(12,position.height-27,buttonWidth,21),new GUIContent("编辑图标…","更换图标选项、图标行和颜色"),EditorStyles.miniButton)) { bool h = session.hierarchy; Close(); WorkspacePaletteEditor.Open(h); return; }
            if (GUI.Button(new Rect(14+buttonWidth,position.height-27,buttonWidth,21),new GUIContent("自定义图片…","选择工程贴图 / Sprite，或导入 PNG / JPG，并应用到当前目标"),EditorStyles.miniButton))
            {
                bool h = session.hierarchy, recursive = e.alt; var targets = session.initial.Keys.ToArray();
                OpenPicker(key=>{ WorkspaceIconCustomization.Add(h,key); WorkspaceIconCustomization.Apply(h,targets,key,recursive); }); return;
            }
            // 每个事件只在悬停格子改变时刷新，避免持续重建场景缓存。
            string signature = hoveredColor + "|" + hoveredIcon + "|" + e.alt;
            if (signature != lastHover)
            {
                lastHover = signature;
                if (hoveredColor >= 0 || hoveredIcon != null) session.Hover(hoveredColor, hoveredIcon, e.alt);
                else session.ResetPreview();
            }
            if (e.type == EventType.MouseDown && e.button == 0 && (hoveredColor >= 0 || hoveredIcon != null)) { GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); e.Use(); }
            if (e.type == EventType.MouseUp && e.button == 0 && (hoveredColor >= 0 || hoveredIcon != null))
            {
                GUIUtility.hotControl = 0; session.Hover(hoveredColor, hoveredIcon, e.alt); committed = true; session.Finish(true); e.Use(); Close(); return;
            }
            if (e.type == EventType.MouseMove || e.type == EventType.KeyDown || e.type == EventType.KeyUp) Repaint();
        }
        void OpenPicker(Action<string> choose) { if (this) Close(); WorkspaceIconPicker.Open(choose); }
        string lastHover;
        void Update()
        {
            if (session == null) return;
            var now = EditorApplication.timeSinceStartup; float dt = (float)Math.Min(.05, now - lastTime); lastTime = now;
            if (WorkspaceAppearanceData.instance.Options(session.hierarchy).animate && Vector2.Distance(position.position, targetPosition) > .5f)
            { var p = Vector2.SmoothDamp(position.position, targetPosition, ref velocity, .1f, Mathf.Infinity, Math.Max(.001f, dt)); position = new Rect(p, position.size); Repaint(); }
        }
        void OnLostFocus() { EditorApplication.delayCall += () => { if (this && focusedWindow != this) Close(); }; }
        void OnDisable() { if (!committed) session?.Finish(false); if (floating == this) floating = null; }
        void OnEnable() { wantsMouseMove = true; }
    }
}
