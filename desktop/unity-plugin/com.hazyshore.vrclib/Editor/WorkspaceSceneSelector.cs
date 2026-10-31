using System;
using System.Collections.Generic;
using System.Linq;
using System.Text;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class WorkspaceSceneSelector : EditorWindow
    {
        internal sealed class Entry { internal string guid, path, name; internal float score; internal int[] matches; }
        List<Entry> all = new List<Entry>(), visible = new List<Entry>();
        string query = "";
        int selected, dragging = -1;
        string replaceGuid;
        Vector2 scroll, down;
        bool focusSearch;
        internal static void Open(Rect rect, Scene replace)
        {
            var w = CreateInstance<WorkspaceSceneSelector>(); w.replaceGuid = AssetDatabase.AssetPathToGUID(replace.path);
            w.all = AssetDatabase.FindAssets("t:Scene",new[] { "Assets" }).Select(g => new Entry { guid = g, path = AssetDatabase.GUIDToAssetPath(g), name = System.IO.Path.GetFileNameWithoutExtension(AssetDatabase.GUIDToAssetPath(g)) }).OrderBy(x => x.name,StringComparer.OrdinalIgnoreCase).ToList();
            w.Filter();
            var point = Event.current != null ? GUIUtility.GUIToScreenPoint(new Vector2(rect.x,rect.yMax)) : rect.position;
            var size = new Vector2(300,Math.Min(520,Math.Max(90,w.all.Count * 22 + 42))); w.position = new Rect(WorkspacePopupGeometry.Fit(point,size),size);
            w.ShowPopup(); w.focusSearch = true; w.Focus();
        }
        internal static float Match(string name, string query, out int[] indexes)
        {
            indexes = Array.Empty<int>(); if (string.IsNullOrWhiteSpace(query)) return 0;
            var text = name.ToLowerInvariant(); var needle = query.ToLowerInvariant().Replace(" ","");
            var found = new List<int>(); float score = 0; int pos = 0, previous = -1;
            foreach (char c in needle)
            {
                int at = text.IndexOf(c,pos); if (at < 0) return float.PositiveInfinity;
                found.Add(at); bool initial = at == 0 || !char.IsLetterOrDigit(name[at - 1]) || char.IsUpper(name[at]) && !char.IsUpper(name[at - 1]);
                score += at == previous + 1 ? 0 : initial ? .25f : 1 + (at - previous) * .1f;
                pos = at + 1; previous = at;
            }
            indexes = found.ToArray(); return score + (text.Length - needle.Length) * .001f;
        }
        void Filter()
        {
            var bookmarks = WorkspaceAppearanceData.instance.bookmarkedScenes;
            visible = new List<Entry>();
            foreach (var entry in all)
            { entry.score = Match(entry.name,query,out entry.matches); if (!float.IsInfinity(entry.score)) visible.Add(entry); }
            visible = string.IsNullOrWhiteSpace(query) ? visible.OrderBy(e => bookmarks.Contains(e.guid) ? 0 : 1).ThenBy(e => bookmarks.IndexOf(e.guid) < 0 ? int.MaxValue : bookmarks.IndexOf(e.guid)).ThenBy(e => e.name,StringComparer.OrdinalIgnoreCase).ToList() : visible.OrderBy(e => e.score).ThenBy(e => e.name,StringComparer.OrdinalIgnoreCase).ToList();
            selected = Math.Min(selected,Math.Max(0,visible.Count - 1)); Repaint();
        }
        void OnGUI()
        {
            var ev = Event.current;
            if (ev.type == EventType.KeyDown)
            {
                if (ev.keyCode == KeyCode.Escape) { ev.Use(); Close(); return; }
                if (ev.keyCode == KeyCode.DownArrow || ev.keyCode == KeyCode.UpArrow)
                { selected = Mathf.Clamp(selected + (ev.keyCode == KeyCode.DownArrow ? 1 : -1),0,Math.Max(0,visible.Count - 1)); scroll.y = Math.Max(0,selected * 22 - (position.height - 65) * .5f); ev.Use(); Repaint(); }
                else if ((ev.keyCode == KeyCode.Return || ev.keyCode == KeyCode.KeypadEnter) && visible.Count > 0)
                { var entry = visible[selected]; bool additive = ev.alt; ev.Use(); if (OpenScene(entry.path,additive,replaceGuid)) Close(); return; }
            }
            GUI.SetNextControlName("scene-search"); EditorGUI.BeginChangeCheck();
            query = EditorGUI.TextField(new Rect(8,8,position.width - 16,20),query,EditorStyles.toolbarSearchField);
            if (EditorGUI.EndChangeCheck()) { selected = 0; Filter(); }
            if (focusSearch) { EditorGUI.FocusTextInControl("scene-search"); focusSearch = false; }
            var area = new Rect(0,34,position.width,position.height - 34);
            scroll = GUI.BeginScrollView(area,scroll,new Rect(0,0,position.width - 18,Math.Max(area.height,visible.Count * 22)));
            try
            {
                if (visible.Count == 0) GUI.Label(new Rect(10,8,position.width - 30,24),"没有匹配的场景",EditorStyles.centeredGreyMiniLabel);
                for (int i = Math.Max(0,(int)(scroll.y / 22)); i < Math.Min(visible.Count,(int)((scroll.y + area.height) / 22) + 2); i++) Row(i,visible[i]);
            }
            finally { GUI.EndScrollView(); }
            if (ev.type == EventType.MouseMove) Repaint();
        }
        void Row(int index, Entry entry)
        {
            var r = new Rect(0,index * 22,position.width - 18,22); var ev = Event.current; var star = new Rect(r.xMax - 24,r.y + 1,22,20);
            bool hover = r.Contains(ev.mousePosition), bookmark = WorkspaceAppearanceData.instance.bookmarkedScenes.Contains(entry.guid);
            if (index == selected) EditorGUI.DrawRect(r,new Color(.19f,.38f,.6f,.85f));
            else if (hover) EditorGUI.DrawRect(r,new Color(1,1,1,.08f));
            WorkspaceIcons.Draw(new Rect(8,r.y + 3,16,16),"SceneAsset Icon",Color.white);
            var style = new GUIStyle(EditorStyles.label) { richText = true };
            var label = new Rect(30,r.y + 2,r.width - 78,18);
            GUI.Label(label,new GUIContent(Highlighted(entry.name,entry.matches),entry.path),style);
            var loaded = SceneManager.GetSceneByPath(entry.path);
            if (loaded.isLoaded) GUI.Label(new Rect(r.xMax - 43,r.y + 3,16,16),new GUIContent("●","已加载"),EditorStyles.miniLabel);
            if (ev.alt && (hover || selected == index)) GUI.Label(new Rect(r.xMax - 60,r.y + 2,16,18),new GUIContent("+","叠加加载"));
            if (GUI.Button(star,bookmark ? "★" : "☆",GUIStyle.none))
            {
                var data = WorkspaceAppearanceData.instance; data.Changed("场景书签");
                if (bookmark) data.bookmarkedScenes.Remove(entry.guid); else data.bookmarkedScenes.Add(entry.guid);
                data.Persist(); Filter(); return;
            }
            if (ev.type == EventType.MouseDown && ev.button == 0 && hover && !star.Contains(ev.mousePosition))
            { selected = index; down = ev.mousePosition; dragging = bookmark && string.IsNullOrEmpty(query) ? index : -1; GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); ev.Use(); }
            if (ev.type == EventType.MouseDrag && GUIUtility.hotControl != 0 && dragging >= 0) { ev.Use(); Repaint(); }
            if (ev.type == EventType.MouseUp && ev.button == 0 && GUIUtility.hotControl != 0)
            {
                if (!hover) return;
                GUIUtility.hotControl = 0; bool moved = Vector2.Distance(down,ev.mousePosition) > 4;
                if (moved && dragging >= 0 && dragging < visible.Count && bookmark)
                {
                    var data = WorkspaceAppearanceData.instance; data.Changed("排列场景书签");
                    var guid = visible[dragging].guid; data.bookmarkedScenes.Remove(guid); int before = data.bookmarkedScenes.IndexOf(entry.guid);
                    data.bookmarkedScenes.Insert(Math.Max(0,before),guid); data.Persist(); Filter();
                }
                else if (!moved && OpenScene(entry.path,ev.alt,replaceGuid)) { Close(); }
                dragging = -1; ev.Use();
            }
        }
        static string Highlighted(string name, int[] indexes)
        {
            var selected = new HashSet<int>(indexes ?? Array.Empty<int>()); var s = new StringBuilder();
            for (int i = 0; i < name.Length; i++)
            { var c = name[i] == '<' ? "‹" : name[i] == '>' ? "›" : name[i].ToString(); if (selected.Contains(i)) s.Append("<b>").Append(c).Append("</b>"); else s.Append(c); }
            return s.ToString();
        }
        internal static bool OpenScene(string path, bool additive, string replaceGuid = null)
        {
            if (!AssetDatabase.LoadAssetAtPath<SceneAsset>(path) || EditorApplication.isCompiling || EditorApplication.isUpdating) return false;
            if (EditorApplication.isPlaying)
            {
                try { SceneManager.LoadScene(path,additive ? LoadSceneMode.Additive : LoadSceneMode.Single); return true; }
                catch (Exception e) { Debug.LogWarning("[VRC 素材库] 场景不能在运行模式加载：" + e.Message); return false; }
            }
            if (!EditorSceneManager.SaveCurrentModifiedScenesIfUserWantsTo()) return false;
            var loaded = SceneManager.GetSceneByPath(path);
            if (loaded.isLoaded) { if (SceneManager.GetActiveScene() != loaded) SceneManager.SetActiveScene(loaded); return true; }
            if (additive) { EditorSceneManager.OpenScene(path,OpenSceneMode.Additive); return true; }
            var replace = string.IsNullOrEmpty(replaceGuid) ? SceneManager.GetActiveScene() : SceneManager.GetSceneByPath(AssetDatabase.GUIDToAssetPath(replaceGuid));
            if (SceneManager.sceneCount <= 1 || !replace.IsValid()) { EditorSceneManager.OpenScene(path,OpenSceneMode.Single); return true; }
            bool active = SceneManager.GetActiveScene() == replace;
            var scene = EditorSceneManager.OpenScene(path,OpenSceneMode.Additive); EditorSceneManager.MoveSceneAfter(scene,replace);
            if (active) SceneManager.SetActiveScene(scene); EditorSceneManager.CloseScene(replace,true); return true;
        }
        void OnEnable() { wantsMouseMove = true; }
        void OnLostFocus() { EditorApplication.delayCall += () => { if (this && focusedWindow != this) Close(); }; }
    }
}
