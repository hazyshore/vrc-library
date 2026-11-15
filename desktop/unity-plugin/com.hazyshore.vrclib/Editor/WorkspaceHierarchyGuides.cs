using System.Collections.Generic;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceHierarchyGuides
    {
        internal readonly struct Branches
        {
            internal readonly uint vertical;
            internal readonly bool last;
            internal Branches(uint vertical, bool last) { this.vertical = vertical; this.last = last; }
        }

        sealed class Guides
        {
            readonly bool alphabetical;
            readonly Dictionary<int, Branches> rows = new Dictionary<int, Branches>();
            readonly Dictionary<int, int> lastChildren = new Dictionary<int, int>();
            readonly Dictionary<int, int> lastRoots = new Dictionary<int, int>();
            readonly List<GameObject> roots = new List<GameObject>();

            internal Guides(bool alphabetical) { this.alphabetical = alphabetical; }

            internal Branches Get(Transform transform)
            {
                int id = transform.GetInstanceID();
                if (rows.TryGetValue(id, out var cached)) return cached;

                // Unity 只展开并绘制可见行。这里查 Transform 与同级末项，避免原生树 FindItem 强制初始化全部行。
                uint vertical = 1;
                var ancestor = transform.parent;
                bool last = IsLast(transform, ancestor);
                for (int depth = 1; ancestor && depth < 32; depth++)
                {
                    var parent = ancestor.parent;
                    if (!IsLast(ancestor, parent)) vertical |= 1u << depth;
                    ancestor = parent;
                }
                var result = new Branches(vertical, last);
                rows.Add(id, result);
                return result;
            }

            bool IsLast(Transform child, Transform parent)
            {
                if (parent)
                {
                    int parentId = parent.GetInstanceID();
                    if (!lastChildren.TryGetValue(parentId, out int lastId))
                    {
                        Transform last = null;
                        for (int i = parent.childCount - 1; i >= 0; i--)
                        {
                            var candidate = parent.GetChild(i);
                            if (!Visible(candidate.gameObject)) continue;
                            if (IsLater(candidate, last)) last = candidate;
                            if (!alphabetical) break;
                        }
                        lastId = last ? last.GetInstanceID() : 0;
                        lastChildren.Add(parentId, lastId);
                    }
                    return lastId == child.GetInstanceID();
                }

                var scene = child.gameObject.scene;
                if (!scene.IsValid() || !scene.isLoaded) return true;
                if (!lastRoots.TryGetValue(scene.handle, out int lastRoot))
                {
                    scene.GetRootGameObjects(roots);
                    Transform last = null;
                    for (int i = roots.Count - 1; i >= 0; i--)
                    {
                        if (!Visible(roots[i])) continue;
                        var candidate = roots[i].transform;
                        if (IsLater(candidate, last)) last = candidate;
                        if (!alphabetical) break;
                    }
                    lastRoot = last ? last.GetInstanceID() : 0;
                    lastRoots.Add(scene.handle, lastRoot);
                    roots.Clear();
                }
                return lastRoot == child.GetInstanceID();
            }

            bool IsLater(Transform candidate, Transform last) => !last || EditorUtility.NaturalCompare(candidate.name, last.name) > 0;
            static bool Visible(GameObject go) => (go.hideFlags & HideFlags.HideInHierarchy) == 0;

            internal void Clear()
            {
                rows.Clear();
                lastChildren.Clear();
                lastRoots.Clear();
            }
        }

        internal readonly struct View
        {
            internal readonly bool alphabetical, searching;
            internal View(bool alphabetical, bool searching) { this.alphabetical = alphabetical; this.searching = searching; }
        }

        static readonly Guides transformOrder = new Guides(false);
        static readonly Guides alphabeticalOrder = new Guides(true);

        internal static View ReadView(EditorWindow window)
        {
            var tree = WorkspaceTreeCommands.Tree(window, true);
            var data = WorkspaceTreeCommands.Member(tree, "data");
            var sorting = WorkspaceTreeCommands.Member(data, "sortingState");
            bool alphabetical = sorting != null && sorting.GetType().Name == "AlphabeticalSorting";
            return new View(alphabetical, !string.IsNullOrEmpty(WorkspaceTreeCommands.Member(data, "searchString") as string));
        }

        internal static Branches Get(Transform transform, bool alphabetical) =>
            (alphabetical ? alphabeticalOrder : transformOrder).Get(transform);

        internal static void Clear()
        {
            transformOrder.Clear();
            alphabeticalOrder.Clear();
        }

        internal static void Draw(Rect rect, Transform transform, EditorWindow window)
        {
            if (rect.height > 22) return;
            var view = window && WorkspaceNativeWindow.Current == window
                ? WorkspaceNativeWindow.HierarchyGuideView : ReadView(window);
            if (view.searching) return;
            var branches = Get(transform, view.alphabetical);
            var line = new Color(.5f, .5f, .5f, .3f);
            float x = rect.x - 21;
            if (x < 0) return;
            EditorGUI.DrawRect(new Rect(x, rect.y, 1, branches.last ? rect.height * .5f : rect.height), line);
            EditorGUI.DrawRect(new Rect(x, rect.center.y, 16, 1), line);
            for (uint vertical = branches.vertical >> 1; vertical != 0 && x >= 14; vertical >>= 1)
            {
                x -= 14;
                if ((vertical & 1) != 0)
                    EditorGUI.DrawRect(new Rect(x, rect.y, 1, rect.height), line);
            }
        }
    }
}
