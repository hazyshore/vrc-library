using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [AttributeUsage(AttributeTargets.Method)] public sealed class WorkspaceRuleAttribute : Attribute { }
    public sealed class WorkspaceFolder
    {
        public string guid { get; }
        public string path => AssetDatabase.GUIDToAssetPath(guid);
        public string name => System.IO.Path.GetFileName(path);
        public string icon;
        public int color;
        internal WorkspaceFolder(string guid) { this.guid = guid; }
    }
    public sealed class WorkspaceGameObject
    {
        public GameObject gameObject { get; }
        public string name => gameObject ? gameObject.name : "";
        public string icon;
        public int color;
        internal WorkspaceGameObject(GameObject go) { gameObject = go; }
    }
    internal static class WorkspaceRules
    {
        static readonly HashSet<MethodInfo> failed = new HashSet<MethodInfo>();
        static MethodInfo[] methods;
        internal static WorkspaceMark Folder(string guid)
        {
            var folder = new WorkspaceFolder(guid); Evaluate(folder); return new WorkspaceMark { icon = folder.icon ?? "", colorIndex = folder.color };
        }
        internal static WorkspaceMark Object(GameObject go)
        {
            var obj = new WorkspaceGameObject(go); Evaluate(obj); return new WorkspaceMark { icon = obj.icon ?? "", colorIndex = obj.color };
        }
        static void Evaluate(object value)
        {
            methods = methods ?? TypeCache.GetMethodsWithAttribute<WorkspaceRuleAttribute>().Where(m => m.IsStatic && m.GetParameters().Length == 1).OrderBy(m => m.DeclaringType.FullName + "." + m.Name,StringComparer.Ordinal).ToArray();
            foreach (var method in methods)
            {
                if (failed.Contains(method) || !method.GetParameters()[0].ParameterType.IsInstanceOfType(value)) continue;
                try { method.Invoke(null,new[] { value }); }
                catch (Exception e) { failed.Add(method); Debug.LogWarning("[VRC 素材库] 外观规则执行失败：" + method.Name + " / " + e.GetBaseException().Message); }
            }
        }
    }
    // 外部工具可设置颜色 / 图标；颜色编号 0 表示清除，1 起对应调色板。
    public static class Workspace
    {
        public static void SetIcon(string folderPath, string icon, bool recursive = false)
        {
            var guid = AssetDatabase.AssetPathToGUID(folderPath); var mark = WorkspaceAppearanceStore.OwnFolder(guid)?.Copy() ?? new WorkspaceMark();
            mark.iconRecursive = recursive; mark.icon = icon ?? ""; mark.colorRecursive |= mark.recursive; mark.recursive = false; WorkspaceAppearanceStore.SetFolders(new[] { guid },mark);
        }
        public static void SetColor(string folderPath, int color, bool recursive = false)
        {
            var guid = AssetDatabase.AssetPathToGUID(folderPath); var mark = WorkspaceAppearanceStore.OwnFolder(guid)?.Copy() ?? new WorkspaceMark();
            mark.colorIndex = color; mark.color = Color.clear; mark.colorRecursive = recursive; mark.iconRecursive |= mark.recursive; mark.recursive = false; WorkspaceAppearanceStore.SetFolders(new[] { guid },mark);
        }
        public static void SetIcon(GameObject go, string icon, bool recursive = false)
        {
            if (!go) return; var mark = WorkspaceAppearanceStore.OwnObject(go)?.Copy() ?? new WorkspaceMark();
            mark.icon = icon ?? ""; mark.iconRecursive = recursive; mark.colorRecursive |= mark.recursive; mark.recursive = false; WorkspaceAppearanceStore.SetObjects(new[] { go },mark);
        }
        public static void SetColor(GameObject go, int color, bool recursive = false)
        {
            if (!go) return; var mark = WorkspaceAppearanceStore.OwnObject(go)?.Copy() ?? new WorkspaceMark();
            mark.colorIndex = color; mark.color = Color.clear; mark.colorRecursive = recursive; mark.iconRecursive |= mark.recursive; mark.recursive = false; WorkspaceAppearanceStore.SetObjects(new[] { go },mark);
        }
    }
}
