using System;
using System.Collections.Generic;
using UnityEditor;
using UnityEngine;
using UnityEngine.Profiling;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceHierarchyInsight
    {
        internal sealed class Row
        {
            internal int triangles, materials, subtreeTriangles;
            internal bool mesh, root;
            internal string problem = "", childProblem = "";
            internal string Stats => mesh ? ShortCount(triangles) + " · " + materials + " 材质" : root && subtreeTriangles > 0 ? "共 " + ShortCount(subtreeTriangles) : null;
        }

        sealed class Node
        {
            internal readonly Row row = new Row();
            internal string name;
            internal Transform transform;
            internal bool ready;
            internal int parent, scene, sibling;
            internal HashSet<int> children;
            internal HashSet<string> assets;
        }

        [Flags] enum Work { Aggregate = 1, Inspect = 2, Subtree = 4, Remove = 8 }
        static readonly Dictionary<int, Node> nodes = new Dictionary<int, Node>();
        static readonly Dictionary<string, HashSet<int>> assetUsers = new Dictionary<string, HashSet<int>>(StringComparer.OrdinalIgnoreCase);
        static readonly Queue<int> queue = new Queue<int>();
        static readonly Dictionary<int, Work> pending = new Dictionary<int, Work>();
        static readonly List<Material> materials = new List<Material>();
        static readonly string[] eventSamples = Array.ConvertAll(Enum.GetNames(typeof(ObjectChangeKind)), name => "VrcLibrary.Insight." + name);
        static IEnumerator<int> job;
        static int activeId;
        static bool repaint;
        static bool checkHierarchy;

        internal static string ShortCount(int value) => value < 1000 ? value.ToString() : value < 1000000 ? (value / 1000f).ToString("0.#") + "k" : (value / 1000000f).ToString("0.#") + "M";

        internal static void Clear()
        {
            job?.Dispose();
            job = null;
            activeId = 0;
            repaint = false;
            checkHierarchy = false;
            nodes.Clear();
            assetUsers.Clear();
            pending.Clear();
            queue.Clear();
        }

        static void Schedule(int id, Work work)
        {
            if (pending.TryGetValue(id, out var previous)) pending[id] = previous | work;
            else { pending.Add(id, work); queue.Enqueue(id); }
        }

        internal static Row Get(GameObject go)
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode) return null;
            if (nodes.TryGetValue(go.GetInstanceID(), out var node) && node.ready && node.transform)
            {
                // 编辑器脚本可以直接 SetParent，不一定会发布 Undo 或层级事件。
                if (node.transform.childCount != (node.children?.Count ?? 0)) checkHierarchy = true;
                return node.row;
            }
            int root = go.transform.root.gameObject.GetInstanceID();
            if (!nodes.TryGetValue(root, out var rootNode) || !rootNode.ready)
            {
                if (activeId != root) Schedule(root, Work.Subtree);
            }
            else if (activeId != go.GetInstanceID()) Schedule(go.GetInstanceID(), Work.Subtree);
            return null;
        }

        internal static void Tick()
        {
            if (queue.Count == 0 && job == null && !checkHierarchy) return;
            if (EditorApplication.isPlayingOrWillChangePlaymode) { Clear(); return; }
            double deadline = EditorApplication.timeSinceStartup + .002;
            Profiler.BeginSample("VrcLibrary.Insight.Update");
            try
            {
                do
                {
                    if (job == null)
                    {
                        if (checkHierarchy && queue.Count == 0)
                        {
                            checkHierarchy = false;
                            job = ReconcileHierarchy().GetEnumerator();
                        }
                        else
                        {
                            if (queue.Count == 0) break;
                            activeId = queue.Dequeue();
                            var work = pending[activeId];
                            pending.Remove(activeId);
                            job = Process(activeId, work).GetEnumerator();
                        }
                    }
                    if (!job.MoveNext())
                    {
                        job.Dispose();
                        job = null;
                        activeId = 0;
                    }
                } while (EditorApplication.timeSinceStartup < deadline);
            }
            finally { Profiler.EndSample(); }
            if (repaint) { repaint = false; EditorApplication.RepaintHierarchyWindow(); }
        }

        static IEnumerable<int> Process(int id, Work work)
        {
            var go = EditorUtility.InstanceIDToObject(id) as GameObject;
            if (!go)
            {
                foreach (var step in Forget(id)) yield return step;
                yield break;
            }
            if ((work & Work.Subtree) != 0 || !nodes.TryGetValue(id, out var node))
            {
                foreach (var step in Build(go.transform)) yield return step;
                if (go) ScheduleCachedParent(go.transform);
                yield break;
            }
            bool sum = (work & Work.Aggregate) != 0;
            if ((work & Work.Inspect) != 0)
            {
                var row = node.row;
                int oldTriangles = row.triangles;
                int oldMaterials = row.materials;
                bool oldMesh = row.mesh;
                string oldProblem = row.problem, oldName = node.name;
                Read(go, row, node);
                sum |= oldTriangles != row.triangles;
                repaint |= sum || oldMaterials != row.materials || oldMesh != row.mesh || oldProblem != row.problem;
                if (oldProblem != row.problem || oldName != node.name) ScheduleCachedParent(go.transform);
            }
            if (sum)
            {
                foreach (var step in Aggregate(go.transform, node)) yield return step;
            }
        }

        static void ScheduleCachedParent(Transform t)
        {
            var parent = t.parent;
            if (parent) ScheduleIfCached(parent.gameObject.GetInstanceID(), Work.Aggregate);
        }

        static void ScheduleIfCached(int id, Work work)
        {
            if (nodes.ContainsKey(id)) Schedule(id, work);
        }

        static void BindParent(int id, Node node, Transform t)
        {
            int parent = t.parent ? t.parent.gameObject.GetInstanceID() : 0;
            node.row.root = parent == 0;
            node.scene = t.gameObject.scene.handle;
            node.sibling = t.GetSiblingIndex();
            if (node.parent != parent && nodes.TryGetValue(node.parent, out var old)) old.children?.Remove(id);
            node.parent = parent;
            if (nodes.TryGetValue(parent, out var next))
                (next.children ?? (next.children = new HashSet<int>())).Add(id);
        }

        static IEnumerable<int> Build(Transform t)
        {
            var go = t.gameObject;
            int id = go.GetInstanceID();
            if (!nodes.TryGetValue(id, out var node)) nodes[id] = node = new Node();
            node.transform = t;
            BindParent(id, node, t);
            Read(go, node.row, node);
            yield return id;
            for (int i = 0; t && i < t.childCount; i++)
                foreach (var step in Build(t.GetChild(i))) yield return step;
            if (!t) yield break;
            foreach (var step in Aggregate(t, node, true)) yield return step;
            node.ready = true;
            repaint = true;
        }

        static IEnumerable<int> Aggregate(Transform t, Node node, bool building = false)
        {
            int total = node.row.triangles, count = 0;
            List<string> problems = null;
            // 分块汇总，单个父物体即使有数千个直属子项也能在预算用完时让出主线程。
            int i = 0;
            while (t && i < t.childCount)
            {
                int end = Math.Min(i + 32, t.childCount);
                Profiler.BeginSample("VrcLibrary.Insight.AggregateChildren", t);
                try
                {
                    for (; i < end; i++)
                    {
                        var child = t.GetChild(i);
                        int childId = child.gameObject.GetInstanceID();
                        if (!nodes.TryGetValue(childId, out var info)) Schedule(childId, Work.Subtree);
                        else
                        {
                            total += info.row.subtreeTriangles;
                            if (info.row.problem.Length > 0 && ++count <= 6)
                                (problems ?? (problems = new List<string>())).Add(info.name + "：" + info.row.problem);
                            if (info.row.childProblem.Length > 0 && ++count <= 6)
                                (problems ?? (problems = new List<string>())).Add(info.name + " 的子物体有问题");
                        }
                    }
                }
                finally { Profiler.EndSample(); }
                yield return i;
            }
            if (!t) yield break;
            Profiler.BeginSample("VrcLibrary.Insight.Aggregate", t);
            try
            {
                string summary = problems == null ? "" : string.Join("\n", problems) + (count > 6 ? "\n还有 " + (count - 6) + " 处" : "");
                bool changed = total != node.row.subtreeTriangles || summary != node.row.childProblem;
                node.row.subtreeTriangles = total;
                node.row.childProblem = summary;
                repaint |= changed;
                if (changed && !building) ScheduleCachedParent(t);
            }
            finally { Profiler.EndSample(); }
        }

        // AI 诊断显式扫描当前场景，只需要物体自身的问题。
        internal static string InspectProblem(GameObject go)
        {
            var row = new Row();
            Read(go, row, null);
            return row.problem;
        }

        static void Read(GameObject go, Row row, Node node)
        {
            Profiler.BeginSample("VrcLibrary.Insight.ScanNode", go);
            try
            {
                int id = go.GetInstanceID();
                if (node != null) { Unindex(id, node); node.name = go.name; }
                int missing = GameObjectUtility.GetMonoBehavioursWithMissingScriptCount(go);
                row.problem = missing > 0 ? missing + " 个丢失的脚本" : "";
                go.TryGetComponent<SkinnedMeshRenderer>(out var skin);
                go.TryGetComponent<MeshFilter>(out var filter);
                Renderer renderer = skin;
                if (!renderer && go.TryGetComponent<MeshRenderer>(out var plain)) renderer = plain;
                var mesh = skin ? skin.sharedMesh : filter ? filter.sharedMesh : null;
                row.mesh = mesh;
                row.triangles = row.materials = 0;
                if (mesh)
                {
                    Index(id, node, mesh);
                    for (int i = 0; i < mesh.subMeshCount; i++) row.triangles += (int)(mesh.GetIndexCount(i) / 3);
                }
                else if (skin || filter) AppendProblem(row, "没有 Mesh");
                if (renderer)
                {
                    renderer.GetSharedMaterials(materials);
                    row.materials = materials.Count;
                    int empty = 0;
                    foreach (var mat in materials) { if (!mat) empty++; else Index(id, node, mat); }
                    materials.Clear();
                    if (empty > 0) AppendProblem(row, empty + " 个丢失的材质");
                }
            }
            finally { Profiler.EndSample(); }
        }

        static void AppendProblem(Row row, string text) => row.problem = row.problem.Length == 0 ? text : row.problem + "，" + text;

        static void Index(int id, Node node, UnityEngine.Object asset)
        {
            if (node == null) return;
            string path = AssetDatabase.GetAssetPath(asset);
            if (string.IsNullOrEmpty(path)) return;
            if (!(node.assets ?? (node.assets = new HashSet<string>())).Add(path)) return;
            if (!assetUsers.TryGetValue(path, out var users)) assetUsers[path] = users = new HashSet<int>();
            users.Add(id);
        }

        static void Unindex(int id, Node node)
        {
            if (node.assets == null) return;
            foreach (string path in node.assets)
            {
                var users = assetUsers[path];
                users.Remove(id);
                if (users.Count == 0) assetUsers.Remove(path);
            }
            node.assets.Clear();
        }

        internal static void SceneClosed(UnityEngine.SceneManagement.Scene scene)
        {
            foreach (var pair in nodes)
                if (pair.Value.parent == 0 && pair.Value.scene == scene.handle) Schedule(pair.Key, Work.Remove);
        }

        internal static void HierarchyChanged() => checkHierarchy = nodes.Count != 0;

        // 无 Undo 的层级操作可能只发 hierarchyChanged。仅核对缓存拓扑，组件读取仍局限于变动分支。
        static IEnumerable<int> ReconcileHierarchy()
        {
            foreach (var pair in nodes)
            {
                var node = pair.Value;
                var t = node.transform;
                if (!t)
                {
                    Schedule(pair.Key, Work.Remove);
                    ScheduleIfCached(node.parent, Work.Aggregate);
                }
                else
                {
                    int parent = t.parent ? t.parent.gameObject.GetInstanceID() : 0;
                    if (parent != node.parent)
                    {
                        ScheduleIfCached(node.parent, Work.Aggregate);
                        ScheduleIfCached(parent, Work.Aggregate);
                        BindParent(pair.Key, node, t);
                    }
                    if (t.childCount != (node.children?.Count ?? 0)) Schedule(pair.Key, Work.Aggregate);
                    if (node.row.problem.Length != 0 || node.row.childProblem.Length != 0)
                    {
                        if (t.name != node.name) Schedule(pair.Key, Work.Inspect);
                        int sibling = t.GetSiblingIndex();
                        if (sibling != node.sibling) ScheduleIfCached(parent, Work.Aggregate);
                        node.sibling = sibling;
                    }
                }
                yield return pair.Key;
            }
        }

        internal static void AssetChanged(string path)
        {
            if (assetUsers.TryGetValue(path, out var users))
                foreach (int id in users) Schedule(id, Work.Inspect);
        }

        static IEnumerable<int> Forget(int id)
        {
            if (!nodes.TryGetValue(id, out var node)) yield break;
            nodes.Remove(id);
            Unindex(id, node);
            if (nodes.TryGetValue(node.parent, out var parent)) parent.children?.Remove(id);
            yield return id;
            if (node.children == null) yield break;
            foreach (int child in new List<int>(node.children))
                if (!EditorUtility.InstanceIDToObject(child))
                    foreach (var step in Forget(child)) yield return step;
        }

        internal static void Changes(ref ObjectChangeEventStream stream)
        {
            if (nodes.Count == 0) return;
            Profiler.BeginSample("VrcLibrary.Insight.Invalidate");
            try
            {
                for (int i = 0; i < stream.length; i++)
                {
                    var kind = stream.GetEventType(i);
                    Profiler.BeginSample((uint)kind < eventSamples.Length ? eventSamples[(int)kind] : "VrcLibrary.Insight.Other");
                    try { HandleChange(kind, ref stream, i); }
                    finally { Profiler.EndSample(); }
                }
            }
            finally { Profiler.EndSample(); }
        }

        static void HandleChange(ObjectChangeKind kind, ref ObjectChangeEventStream stream, int i)
        {
            switch (kind)
            {
                case ObjectChangeKind.ChangeGameObjectOrComponentProperties:
                    stream.GetChangeGameObjectOrComponentPropertiesEvent(i, out var property);
                    var obj = EditorUtility.InstanceIDToObject(property.instanceId);
                    if (obj is GameObject go) ScheduleIfCached(go.GetInstanceID(), Work.Inspect);
                    else if (obj is Renderer || obj is MeshFilter)
                        ScheduleIfCached(((Component)obj).gameObject.GetInstanceID(), Work.Inspect);
                    break;
                case ObjectChangeKind.ChangeGameObjectStructure:
                    stream.GetChangeGameObjectStructureEvent(i, out var structure);
                    ScheduleIfCached(structure.instanceId, Work.Inspect);
                    break;
                case ObjectChangeKind.CreateGameObjectHierarchy:
                    stream.GetCreateGameObjectHierarchyEvent(i, out var created);
                    var added = EditorUtility.InstanceIDToObject(created.instanceId) as GameObject;
                    if (added) ScheduleCachedParent(added.transform);
                    break;
                case ObjectChangeKind.DestroyGameObjectHierarchy:
                    stream.GetDestroyGameObjectHierarchyEvent(i, out var removed);
                    ScheduleIfCached(removed.instanceId, Work.Remove);
                    ScheduleIfCached(removed.parentInstanceId, Work.Aggregate);
                    break;
                case ObjectChangeKind.ChangeGameObjectParent:
                    stream.GetChangeGameObjectParentEvent(i, out var moved);
                    var target = EditorUtility.InstanceIDToObject(moved.instanceId) as GameObject;
                    if (target && nodes.TryGetValue(moved.instanceId, out var existing)) BindParent(moved.instanceId, existing, target.transform);
                    ScheduleIfCached(moved.previousParentInstanceId, Work.Aggregate);
                    ScheduleIfCached(moved.newParentInstanceId, Work.Aggregate);
                    break;
                case ObjectChangeKind.ChangeChildrenOrder:
                    stream.GetChangeChildrenOrderEvent(i, out var order);
                    ScheduleIfCached(order.instanceId, Work.Aggregate);
                    break;
                case ObjectChangeKind.ChangeGameObjectStructureHierarchy:
                    stream.GetChangeGameObjectStructureHierarchyEvent(i, out var branch);
                    ScheduleIfCached(branch.instanceId, Work.Subtree);
                    break;
                case ObjectChangeKind.UpdatePrefabInstances:
                    stream.GetUpdatePrefabInstancesEvent(i, out var prefab);
                    foreach (int id in prefab.instanceIds) ScheduleIfCached(id, Work.Subtree);
                    break;
                case ObjectChangeKind.ChangeAssetObjectProperties:
                    stream.GetChangeAssetObjectPropertiesEvent(i, out var asset);
                    AssetChanged(AssetDatabase.GUIDToAssetPath(asset.guid.ToString()));
                    break;
            }
        }
    }
}
