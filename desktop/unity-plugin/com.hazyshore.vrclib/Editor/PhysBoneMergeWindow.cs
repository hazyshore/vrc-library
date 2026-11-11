using System;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PhysBoneMergeWindow : EditorWindow
    {
        const string Title = "合并相同 PhysBone";
        [SerializeField] GameObject scope;
        PhysBoneMerge.Plan plan;
        Vector2 scroll;
        string result;
        MessageType resultType;

        [MenuItem("VRC 素材库/合并相同 PhysBone", priority = 6)]
        [MenuItem("GameObject/VRC 素材库/合并相同 PhysBone", false, 51)]
        static void Open()
        {
            var window = GetWindow<PhysBoneMergeWindow>(Title);
            if (Selection.activeGameObject != null && !EditorUtility.IsPersistent(Selection.activeGameObject))
                window.scope = Selection.activeGameObject;
            window.Scan();
            window.Show();
        }

        void OnEnable()
        {
            minSize = new Vector2(440, 320);
            Undo.undoRedoPerformed += RefreshAfterUndo;
        }

        void OnDisable() => Undo.undoRedoPerformed -= RefreshAfterUndo;
        void OnHierarchyChange() { plan = null; Repaint(); }
        void RefreshAfterUndo() { result = null; Scan(); Repaint(); }

        void Scan()
        {
            plan = PhysBoneMerge.Scan(scope);
            scroll = Vector2.zero;
        }

        void OnGUI()
        {
            EditorGUILayout.Space(6);
            EditorGUILayout.LabelField("拖入整个 Avatar、衣服或头发，扫描范围内可以合并的 PhysBone。", EditorStyles.wordWrappedLabel);
            using (new EditorGUILayout.HorizontalScope())
            {
                var picked = (GameObject)EditorGUILayout.ObjectField("扫描范围", scope, typeof(GameObject), true);
                if (picked != scope) { scope = picked; result = null; Scan(); }
                using (new EditorGUI.DisabledScope(scope == null))
                    if (GUILayout.Button("重新扫描", GUILayout.Width(78))) { result = null; Scan(); }
            }
            if (!string.IsNullOrEmpty(result)) EditorGUILayout.HelpBox(result, resultType);
            if (scope == null)
            {
                EditorGUILayout.HelpBox("请选择层级窗口中的场景物体。", MessageType.Info);
                return;
            }
            if (plan == null)
            {
                EditorGUILayout.HelpBox("层级已更新，点「重新扫描」查看当前分组。", MessageType.Info);
                return;
            }
            if (plan.Error != null)
            {
                EditorGUILayout.HelpBox(plan.Error, MessageType.Warning);
                return;
            }

            EditorGUILayout.Space(6);
            EditorGUILayout.LabelField($"扫描到 {plan.Count} 个 PhysBone · 可合并 {plan.Groups.Count} 组", EditorStyles.boldLabel);
            using (var area = new EditorGUILayout.ScrollViewScope(scroll))
            {
                scroll = area.scrollPosition;
                foreach (var group in plan.Groups)
                {
                    using (new EditorGUILayout.VerticalScope(EditorStyles.helpBox))
                    {
                        var parent = group.Parent != null ? group.Parent.name : "已移除的父级";
                        group.Selected = EditorGUILayout.ToggleLeft($"{parent} · {group.Bones.Count} → 1", group.Selected, EditorStyles.boldLabel);
                        EditorGUILayout.LabelField(string.Join("、", group.Bones.Select(c => c != null ? c.name : "已移除")), EditorStyles.wordWrappedLabel);
                        if (group.Grabbable)
                            EditorGUILayout.HelpBox("可抓取或摆姿势。合并后同组一次只能抓取一条链。", MessageType.Warning);
                    }
                }
                foreach (var entry in plan.Skipped)
                    EditorGUILayout.LabelField($"{entry.Key} · {entry.Value}", EditorStyles.wordWrappedMiniLabel);
                if (plan.Groups.Count == 0 && plan.Skipped.Count == 0)
                    EditorGUILayout.LabelField("这个范围没有 PhysBone。", EditorStyles.wordWrappedLabel);
            }
            int saved = plan.Groups.Where(g => g.Selected).Sum(g => g.Bones.Count - 1);
            EditorGUILayout.LabelField("AAO 在预览或构建副本时合并，原组件保留在场景中。", EditorStyles.wordWrappedMiniLabel);
            using (new EditorGUI.DisabledScope(saved == 0 || EditorApplication.isPlayingOrWillChangePlaymode))
                if (GUILayout.Button(saved == 0 ? "创建合并配置" : $"创建合并配置 · 预计少 {saved} 个组件", GUILayout.Height(30)))
                    Apply();
        }

        void Apply()
        {
            var groups = plan.Groups.Where(g => g.Selected).ToArray();
            if (groups.Any(g => g.Grabbable) &&
                !EditorUtility.DisplayDialog(Title, "勾选的分组包含可抓取或摆姿势的动骨。合并后同组一次只能抓取一条链。", "创建配置", "取消"))
                return;
            try
            {
                int reduction = PhysBoneMerge.Apply(scope, groups.Select(g => g.Key).ToHashSet());
                result = $"已创建 {groups.Length} 组 AAO 合并配置，预计少 {reduction} 个 PhysBone。可用 Ctrl+Z 撤销。";
                resultType = MessageType.Info;
            }
            catch (Exception error)
            {
                result = error.GetBaseException().Message;
                resultType = MessageType.Error;
            }
            Scan();
        }
    }
}
