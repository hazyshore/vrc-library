using System;
using System.IO;
using System.Linq;
using UnityEditor;

namespace Hazyshore.VrcLibrary.Editor
{
    // 场景文件被复制时 local file ID 不变，GUID 改变；只对内容相同的副本复制外观数据。
    internal sealed class WorkspaceSceneCopies : AssetPostprocessor
    {
        static void OnPostprocessAllAssets(string[] imported, string[] deleted, string[] moved, string[] from)
        {
            foreach (var path in imported) WorkspaceHierarchyInsight.AssetChanged(path);
            foreach (var path in deleted) WorkspaceHierarchyInsight.AssetChanged(path);
            foreach (var path in from) WorkspaceHierarchyInsight.AssetChanged(path);
            var paths = imported.Where(p => p.EndsWith(".unity",StringComparison.OrdinalIgnoreCase)).ToArray();
            if (paths.Length > 0) EditorApplication.delayCall += () => Import(paths);
        }
        internal static int Import(string[] paths)
        {
            var data = WorkspaceAppearanceData.instance; int added = 0;
            foreach (var path in paths)
            {
                if (!File.Exists(path)) continue; var guid = AssetDatabase.AssetPathToGUID(path); if (string.IsNullOrEmpty(guid)) continue;
                var grouped = data.objectMarks.Where(m => GlobalObjectId.TryParse(m.key,out _)).GroupBy(m => { GlobalObjectId.TryParse(m.key,out var id); return id.assetGUID.ToString(); }).ToArray();
                if (grouped.Any(g => g.Key == guid)) continue;
                long size = new FileInfo(path).Length; string hash = null; // 大小不同就不是副本，保存大场景时不用读文件
                foreach (var group in grouped)
                {
                    string original = AssetDatabase.GUIDToAssetPath(group.Key);
                    if (original == path || !original.EndsWith(".unity",StringComparison.OrdinalIgnoreCase) || !File.Exists(original) || new FileInfo(original).Length != size) continue;
                    hash = hash ?? WorkspaceMigrationPlan.Hash(File.ReadAllBytes(path));
                    if (WorkspaceMigrationPlan.Hash(File.ReadAllBytes(original)) != hash) continue;
                    if (added == 0) data.Changed("复制场景外观数据");
                    foreach (var mark in group) { var copy = mark.Copy(); copy.key = copy.key.Replace(group.Key,guid); data.objectMarks.Add(copy); added++; }
                    break;
                }
            }
            if (added > 0) data.Persist(); return added;
        }
    }
}
