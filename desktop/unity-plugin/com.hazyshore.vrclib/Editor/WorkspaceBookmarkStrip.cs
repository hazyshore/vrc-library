using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceBookmarkStrip
    {
        sealed class Drag { internal WorkspaceBookmark bookmark; internal Vector2 down; internal bool moved; internal int insert; internal float width; }
        static readonly Dictionary<int, Drag> drags = new Dictionary<int, Drag>();
        static readonly Dictionary<string, float> positions = new Dictionary<string, float>();
        static readonly Dictionary<int,double> paints = new Dictionary<int,double>();
        internal static string Label(WorkspaceBookmark b)
        {
            var obj = b.hierarchy ? WorkspaceAppearanceStore.ResolveObject(b.key) : AssetDatabase.LoadMainAssetAtPath(AssetDatabase.GUIDToAssetPath(b.key));
            if (obj) return obj.name;
            if (!b.hierarchy) return "Deleted";
            string path = GlobalObjectId.TryParse(b.key,out var id) ? AssetDatabase.GUIDToAssetPath(id.assetGUID.ToString()) : "";
            return string.IsNullOrEmpty(path) ? "Deleted" : "Can't load object";
        }
        internal static void Reorder(bool hierarchy, WorkspaceBookmark bookmark, int localIndex)
        {
            var data = WorkspaceAppearanceData.instance; var list = data.bookmarks.Where(b => b.hierarchy == hierarchy && b != bookmark).ToList();
            data.Changed("排列书签"); data.bookmarks.Remove(bookmark);
            localIndex = Math.Max(0,Math.Min(localIndex,list.Count));
            int at = localIndex < list.Count ? data.bookmarks.IndexOf(list[localIndex]) : data.bookmarks.Count;
            data.bookmarks.Insert(at,bookmark); data.Persist();
        }
        internal static void Draw(Rect area, EditorWindow window, bool hierarchy)
        {
            var data = WorkspaceAppearanceData.instance; var list = data.bookmarks.Where(b => b.hierarchy == hierarchy).Reverse().ToArray();
            var ev = Event.current; int owner = window.GetInstanceID(); drags.TryGetValue(owner,out var drag);
            float fullWidth = list.Sum(b => hierarchy ? 25 : Math.Min(160,EditorStyles.miniLabel.CalcSize(new GUIContent(Label(b))).x + 35));
            bool twoColumns = !hierarchy && Convert.ToInt32(WorkspaceTreeCommands.Member(window,"m_ViewMode") ?? 0) == 1;
            var options = data.Options(hierarchy);
            bool compact = hierarchy || (twoColumns ? options.forceCompact : !options.forceNoCompact);
            float stripWidth = compact ? list.Length * 25 : fullWidth;
            float origin = Math.Max(area.x,area.xMax - stripWidth); float x = origin; int insertion = 0;
            paints.TryGetValue(owner,out var lastPaint); float dt = Mathf.Clamp((float)(EditorApplication.timeSinceStartup-lastPaint),.001f,.05f); if (ev.type == EventType.Repaint) paints[owner] = EditorApplication.timeSinceStartup;
            for (int i = 0; i < list.Length; i++)
            {
                var bookmark = list[i]; float width = compact ? 25 : Math.Min(160,EditorStyles.miniLabel.CalcSize(new GUIContent(Label(bookmark))).x + 35);
                if (ev.mousePosition.x > x+width*.5f) insertion = i + 1;
                float targetX = x;
                if (drag?.moved == true)
                {
                    int at = Array.IndexOf(list,drag.bookmark);
                    if (i > at && i < drag.insert) targetX -= drag.width;
                    if (i < at && i >= drag.insert) targetX += drag.width;
                    if (bookmark == drag.bookmark) targetX = x+ev.mousePosition.x-drag.down.x;
                }
                string positionKey = owner+":"+bookmark.hierarchy+":"+bookmark.key;
                if (!positions.TryGetValue(positionKey,out var current)) current = targetX;
                if (ev.type == EventType.Repaint) { current = !options.animate || bookmark == drag?.bookmark ? targetX : Mathf.Lerp(current,targetX,1-Mathf.Exp(-20*dt)); positions[positionKey] = current; if (Mathf.Abs(current-targetX)>.2f) window.Repaint(); }
                var rect = new Rect(current,area.y + 2,Math.Min(width,area.xMax - current),22); if (rect.width < 12) { x += width; continue; }
                var target = bookmark.hierarchy ? WorkspaceAppearanceStore.ResolveObject(bookmark.key) : AssetDatabase.LoadMainAssetAtPath(AssetDatabase.GUIDToAssetPath(bookmark.key));
                bool missing = !target;
                var old = GUI.color; if (missing) GUI.color = new Color(1,1,1,.4f);
                var folders = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(window,"m_SearchFilter"),"folders") as string[];
                bool activeBookmark = hierarchy ? target && Selection.activeGameObject == target : folders?.Contains(AssetDatabase.GUIDToAssetPath(bookmark.key)) == true;
                if (rect.Contains(ev.mousePosition) || drag?.bookmark == bookmark || activeBookmark) EditorGUI.DrawRect(rect,new Color(1,1,1,activeBookmark ? .12f : .07f));
                string icon = hierarchy ? (target ? WorkspaceAppearanceStore.Object(target as GameObject)?.icon : null) : WorkspaceAppearanceStore.Folder(AssetDatabase.GUIDToAssetPath(bookmark.key))?.icon;
                if (string.IsNullOrEmpty(icon)) icon = hierarchy ? "GameObject Icon" : "Folder Icon";
                if (hierarchy) WorkspaceIcons.Draw(new Rect(rect.x + 4,rect.y + 3,16,16),icon,GUI.color);
                else WorkspaceAppearance.FolderBookmarkIcon(new Rect(rect.x+4,rect.y+3,16,16),AssetDatabase.GUIDToAssetPath(bookmark.key),missing ? .4f : 1);
                if (!compact) GUI.Label(new Rect(rect.x + 22,rect.y + 2,Math.Max(1,rect.width - 24),18),Label(bookmark),EditorStyles.miniLabel);
                GUI.Label(rect,new GUIContent("",Label(bookmark) + (missing ? " · 未加载 / 已删除" : ""))); GUI.color = old;
                if (ev.type == EventType.MouseDown && rect.Contains(ev.mousePosition) && (ev.button == 0 || ev.button == 2))
                { drag = drags[owner] = new Drag { bookmark = bookmark, down = ev.mousePosition, insert = i, width = width }; GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); ev.Use(); }
                if (ev.type == EventType.ContextClick && rect.Contains(ev.mousePosition))
                {
                    var menu = new GenericMenu(); menu.AddItem(new GUIContent("定位"),false,() => WorkspaceNavigation.OpenBookmark(bookmark));
                    menu.AddItem(new GUIContent("移除书签"),false,() => { data.Changed("移除书签"); data.bookmarks.Remove(bookmark); data.Persist(); }); menu.ShowAsContext(); ev.Use();
                }
                x += width;
            }
            if (drag != null)
            {
                if (ev.type == EventType.MouseDrag)
                {
                    drag.moved |= Vector2.Distance(ev.mousePosition,drag.down) > 4; drag.insert = insertion; window.Repaint(); ev.Use();
                }
                if (drag.moved && ev.type == EventType.Repaint)
                {
                    float marker = origin;
                    for (int i = 0; i < Math.Min(insertion,list.Length); i++) marker += compact ? 25 : Math.Min(160,EditorStyles.miniLabel.CalcSize(new GUIContent(Label(list[i]))).x + 35);
                    EditorGUI.DrawRect(new Rect(Math.Min(marker,area.xMax - 2),area.y + 3,2,20),new Color(.4f,.7f,1));
                }
                if (ev.type == EventType.MouseUp)
                {
                    drags.Remove(owner); GUIUtility.hotControl = 0;
                    if (drag.moved)
                    {
                        if (!new Rect(area.x - 20,area.y - 15,area.width + 40,area.height + 30).Contains(ev.mousePosition)) { data.Changed("移除书签"); data.bookmarks.Remove(drag.bookmark); data.Persist(); }
                        else { int visual = Math.Max(0,drag.insert - (Array.IndexOf(list,drag.bookmark) < drag.insert ? 1 : 0)); Reorder(hierarchy,drag.bookmark,Math.Max(0,list.Length-1-visual)); }
                    }
                    else
                    {
                        if (WorkspaceNavigation.OpenBookmark(drag.bookmark) && ev.button == 2 && hierarchy && data.Options(true).defaultParent)
                        { var go = WorkspaceAppearanceStore.ResolveObject(drag.bookmark.key); if (go) EditorUtility.SetDefaultParentObject(go); }
                    }
                    ev.Use();
                }
            }
            if (area.Contains(ev.mousePosition) && (ev.type == EventType.DragUpdated || ev.type == EventType.DragPerform))
            {
                var valid = DragAndDrop.objectReferences.Where(o => hierarchy ? o is GameObject go && !EditorUtility.IsPersistent(go) : AssetDatabase.IsValidFolder(AssetDatabase.GetAssetPath(o))).ToArray();
                DragAndDrop.visualMode = valid.Length > 0 ? DragAndDropVisualMode.Link : DragAndDropVisualMode.Rejected;
                if (valid.Length > 0 && ev.type == EventType.DragPerform)
                { DragAndDrop.AcceptDrag(); foreach (var obj in valid) WorkspaceAppearanceStore.ToggleBookmark(obj,true); }
                ev.Use();
            }
            if (list.Length == 0 && area.width > 70) GUI.Label(new Rect(area.x + 4,area.y + 5,area.width,18),"拖入以收藏",EditorStyles.centeredGreyMiniLabel);
        }
    }

    [InitializeOnLoad]
    internal static class WorkspaceReveals
    {
        static readonly Dictionary<int, double> starts = new Dictionary<int, double>();
        static WorkspaceReveals() { EditorApplication.update += () => { if (starts.Count == 0) return; foreach (var p in starts.ToArray()) if (EditorApplication.timeSinceStartup - p.Value > .8) starts.Remove(p.Key); EditorApplication.RepaintHierarchyWindow(); EditorApplication.RepaintProjectWindow(); }; }
        internal static void Highlight(int id) { starts[id] = EditorApplication.timeSinceStartup; }
        internal static void Draw(int id, Rect rect)
        {
            if (Event.current.type != EventType.Repaint || !starts.TryGetValue(id,out var time)) return;
            float t = Mathf.Clamp01((float)(EditorApplication.timeSinceStartup - time) / .8f);
            EditorGUI.DrawRect(rect,new Color(1,1,1,(1-t)*(1-t)*.18f));
        }
    }
}
