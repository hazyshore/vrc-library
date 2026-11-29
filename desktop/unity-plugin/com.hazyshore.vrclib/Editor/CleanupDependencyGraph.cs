// 文件级引用图：保留根的闭包取补集；候选之间可以有引用，保留文件到候选的边不可绕过。
// 对象引用收集思路参考工程中 lilAvatarUtils 2.1.2/CommonAnalyzer，未引入其代码或运行依赖。
using System;
using System.Collections.Generic;
using System.Linq;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class CleanupDependencyGraph
    {
        internal readonly Dictionary<string, string[]> edges = new Dictionary<string, string[]>(StringComparer.OrdinalIgnoreCase);
        internal readonly HashSet<string> roots = new HashSet<string>(StringComparer.OrdinalIgnoreCase);

        internal HashSet<string> Reach(IEnumerable<string> initial)
        {
            var found = new HashSet<string>(initial.Where(p => !string.IsNullOrEmpty(p)), StringComparer.OrdinalIgnoreCase);
            var queue = new Queue<string>(found);
            while (queue.Count > 0)
                if (edges.TryGetValue(queue.Dequeue(), out var deps))
                    foreach (var p in deps) if (found.Add(p)) queue.Enqueue(p);
            return found;
        }

        internal HashSet<string> SafeSelection(IEnumerable<string> chosen)
        {
            var selected = new HashSet<string>(chosen, StringComparer.OrdinalIgnoreCase);
            // 没有选中的候选也必须作为保留根，避免只删贴图却留下引用它的材质。
            var keep = Reach(roots.Concat(edges.Keys.Where(p => !selected.Contains(p))));
            selected.ExceptWith(keep);
            return selected;
        }

        internal int AssignGroups(IEnumerable<TextureCleanupRow> rows)
        {
            var candidates = rows.Where(r => r.candidate).ToDictionary(r => r.path, StringComparer.OrdinalIgnoreCase);
            var links = candidates.Keys.ToDictionary(p => p, p => new List<string>(), StringComparer.OrdinalIgnoreCase);
            foreach (var source in candidates.Keys)
                if (edges.TryGetValue(source, out var deps))
                    foreach (var dep in deps)
                        if (candidates.ContainsKey(dep)) { links[source].Add(dep); links[dep].Add(source); }
            var visited = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            int id = 0;
            foreach (var path in candidates.Keys.OrderBy(p => p, StringComparer.Ordinal))
            {
                if (!visited.Add(path)) continue;
                id++;
                var group = new List<string>(); var queue = new Queue<string>(); queue.Enqueue(path);
                while (queue.Count > 0)
                {
                    var next = queue.Dequeue(); group.Add(next);
                    foreach (var p in links[next]) if (visited.Add(p)) queue.Enqueue(p);
                }
                foreach (var p in group) { candidates[p].groupId = id; candidates[p].groupSize = group.Count; }
            }
            return id;
        }
    }
}
