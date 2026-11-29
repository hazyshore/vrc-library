using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class WorkspaceViewSnapshot
    {
        public string folder;
        public int[] expanded = Array.Empty<int>();
        public Vector2 scroll;
    }
    [Serializable] internal sealed class WorkspaceViewHistory
    {
        public List<WorkspaceViewSnapshot> entries = new List<WorkspaceViewSnapshot>();
        public int index = -1;
        [NonSerialized] internal double suppress, lastScroll;
    }
    internal static class WorkspaceWindowHistory
    {
        static readonly Dictionary<int, WorkspaceViewHistory> histories = new Dictionary<int, WorkspaceViewHistory>();
        static string Key(EditorWindow w) => "vrclib.workspace.windowHistory." + w.GetInstanceID();
        internal static WorkspaceViewHistory Get(EditorWindow w)
        {
            if (!histories.TryGetValue(w.GetInstanceID(),out var history))
            {
                try { history = JsonUtility.FromJson<WorkspaceViewHistory>(SessionState.GetString(Key(w),"")); } catch { }
                histories[w.GetInstanceID()] = history ?? (history = new WorkspaceViewHistory());
            }
            return history;
        }
        internal static void Save(EditorWindow w) => SessionState.SetString(Key(w),JsonUtility.ToJson(Get(w)));
        internal static WorkspaceViewSnapshot Capture(EditorWindow w, bool hierarchy)
        {
            string folder = "";
            if (!hierarchy && Convert.ToInt32(WorkspaceTreeCommands.Member(w,"m_ViewMode") ?? 0) == 1)
            {
                var paths = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(w,"m_SearchFilter"),"folders") as string[];
                folder = paths?.FirstOrDefault() ?? "";
            }
            return new WorkspaceViewSnapshot { folder = string.IsNullOrEmpty(folder) ? "" : AssetDatabase.AssetPathToGUID(folder), expanded = WorkspaceTreeCommands.Expanded(w,hierarchy), scroll = WorkspaceTreeCommands.Scroll(w,hierarchy) };
        }
        internal static void Tick(EditorWindow w, bool hierarchy)
        {
            if (hierarchy || Event.current.type != EventType.Layout || WorkspaceTreeCommands.Tree(w,false) == null || WorkspaceTreeAnimation.Running(w)) return;
            if (WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Tree(w,false),"m_ExpansionAnimator"),"isAnimating") is bool expanding && expanding) return;
            var h = Get(w); if (h.suppress > EditorApplication.timeSinceStartup) return;
            var snapshot = Capture(w,false);
            if (h.index >= 0)
            {
                var previous = h.entries[h.index];
                bool sameFolder = previous.folder == snapshot.folder, sameExpansion = previous.expanded.OrderBy(i => i).SequenceEqual(snapshot.expanded.OrderBy(i => i));
                if (!string.IsNullOrEmpty(snapshot.folder) && sameFolder) return;
                if (sameFolder && sameExpansion && Vector2.Distance(previous.scroll,snapshot.scroll) < 1) return;
                if (sameFolder && sameExpansion && EditorApplication.timeSinceStartup - h.lastScroll < 2)
                { h.entries[h.index] = snapshot; h.lastScroll = EditorApplication.timeSinceStartup; Save(w); return; }
                if (sameFolder && sameExpansion) h.lastScroll = EditorApplication.timeSinceStartup;
            }
            if (h.index + 1 < h.entries.Count) h.entries.RemoveRange(h.index + 1,h.entries.Count - h.index - 1);
            h.entries.Add(snapshot); if (h.entries.Count > 50) h.entries.RemoveAt(0); h.index = h.entries.Count - 1; Save(w);
        }
        internal static bool Move(EditorWindow w, int delta)
        {
            if (!w) return false;
            var h = Get(w); int next = h.index + delta; if (next < 0 || next >= h.entries.Count) return false;
            var state = h.entries[next]; h.index = next; h.suppress = EditorApplication.timeSinceStartup + .5;
            if (!string.IsNullOrEmpty(state.folder))
            {
                var path = AssetDatabase.GUIDToAssetPath(state.folder); var asset = AssetDatabase.LoadAssetAtPath<DefaultAsset>(path);
                if (asset) WorkspaceTreeCommands.Call(w,"ShowFolderContents",asset.GetInstanceID(),true);
            }
            WorkspaceTreeAnimation.Set(w,false,state.expanded,state.scroll); Save(w); w.Repaint(); return true;
        }
        internal static void ForgetMemoryForTests() => histories.Clear();
    }
}
