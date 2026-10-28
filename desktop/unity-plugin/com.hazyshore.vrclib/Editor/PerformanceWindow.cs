// 性能检查窗口：菜单「VRC 素材库 → 性能检查」，或在层级窗口里右键 Avatar →「VRC 素材库 → 性能检查」。
// 选一个 Avatar（场景里带 VRC Avatar Descriptor 的物体会列出来），逐项显示数值和等级，超标的给改法提示，
// 点「选中」在层级窗口里选出是哪些物体（贴图是在项目窗口里选出贴图）。场景改了会自动重新统计。
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PerformanceWindow : EditorWindow
    {
        GameObject target;
        List<StatRow> rows;
        Vector2 scroll;
        bool onlyIssues;
        bool dirty = true;
        double nextRefresh;
        List<GameObject> avatars = new List<GameObject>();

        static readonly Color[] RankColors =
        {
            new Color(0.25f, 0.75f, 0.45f), // Excellent
            new Color(0.35f, 0.65f, 0.85f), // Good
            new Color(0.95f, 0.75f, 0.25f), // Medium
            new Color(0.95f, 0.55f, 0.25f), // Poor
            new Color(0.90f, 0.30f, 0.30f), // Very Poor
        };
        static readonly string[] RankNames = { "Excellent", "Good", "Medium", "Poor", "Very Poor" };

        [MenuItem("VRC 素材库/性能检查", priority = 1)]
        static void Open() => GetWindow<PerformanceWindow>("性能检查").Show();

        [MenuItem("GameObject/VRC 素材库/性能检查", false, 49)]
        static void OpenFromHierarchy()
        {
            var w = GetWindow<PerformanceWindow>("性能检查");
            w.target = AvatarRoot(Selection.activeGameObject);
            w.dirty = true;
            w.Show();
        }

        void OnEnable()
        {
            minSize = new Vector2(420, 360);
            FindAvatars();
            if (target == null) target = AvatarRoot(Selection.activeGameObject) ?? avatars.FirstOrDefault();
        }

        // 场景一改（加删物体、改组件）就标记要重算，过 0.5 秒再算（拖动滑条时不每帧都算）
        void OnHierarchyChange() { dirty = true; FindAvatars(); Repaint(); }
        void OnSelectionChange()
        {
            var root = AvatarRoot(Selection.activeGameObject);
            if (root != null && root != target && avatars.Contains(root)) { target = root; dirty = true; Repaint(); } // 只在选到别的 Avatar 里时跟着换
        }
        void OnFocus() { dirty = true; }

        void Update()
        {
            if (dirty && EditorApplication.timeSinceStartup > nextRefresh) Repaint();
        }

        void FindAvatars()
        {
            avatars.Clear();
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i);
                if (!scene.isLoaded) continue;
                foreach (var go in scene.GetRootGameObjects())
                    foreach (var c in go.GetComponentsInChildren<Component>(true))
                        if (c != null && c.GetType().Name == "VRCAvatarDescriptor") avatars.Add(c.gameObject);
            }
        }

        // 往上找带 VRC Avatar Descriptor 的物体；找不到就用选中的物体所在的最顶层物体
        static GameObject AvatarRoot(GameObject go)
        {
            if (go == null) return null;
            for (var t = go.transform; t != null; t = t.parent)
                foreach (var c in t.GetComponents<Component>())
                    if (c != null && c.GetType().Name == "VRCAvatarDescriptor") return t.gameObject;
            return go.transform.root.gameObject;
        }

        void OnGUI()
        {
            if (dirty && target != null && EditorApplication.timeSinceStartup > nextRefresh)
            {
                rows = PerformanceStats.Analyze(target);
                dirty = false;
                nextRefresh = EditorApplication.timeSinceStartup + 0.5;
            }

            // ---------- 选 Avatar ----------
            using (new EditorGUILayout.HorizontalScope(EditorStyles.toolbar))
            {
                if (avatars.Count > 0)
                {
                    int cur = avatars.IndexOf(target);
                    int pick = EditorGUILayout.Popup(cur, avatars.Select(a => a.name).ToArray(), EditorStyles.toolbarPopup, GUILayout.MaxWidth(220));
                    if (pick != cur && pick >= 0) { target = avatars[pick]; dirty = true; }
                }
                GUILayout.FlexibleSpace();
                onlyIssues = GUILayout.Toggle(onlyIssues, "只看超标的", EditorStyles.toolbarButton);
                if (GUILayout.Button("重新检查", EditorStyles.toolbarButton)) { FindAvatars(); dirty = true; nextRefresh = 0; }
            }
            var picked = (GameObject)EditorGUILayout.ObjectField("Avatar", target, typeof(GameObject), true);
            if (picked != target) { target = picked; dirty = true; nextRefresh = 0; }

            if (target == null)
            {
                EditorGUILayout.HelpBox("把 Avatar 拖到上面，或在层级窗口里选中它。场景里带 VRC Avatar Descriptor 的物体会自动列在左上角。", MessageType.Info);
                return;
            }
            if (rows == null) return;

            // ---------- 总评 ----------
            var worst = PerformanceStats.Worst(rows);
            var big = new GUIStyle(EditorStyles.boldLabel) { fontSize = 20 };
            big.normal.textColor = RankColors[(int)worst];
            EditorGUILayout.Space(4);
            using (new EditorGUILayout.HorizontalScope())
            {
                GUILayout.Label(RankNames[(int)worst], big, GUILayout.Height(28));
                GUILayout.FlexibleSpace();
                int bad = rows.Count(r => r.Rank >= Rank.Poor);
                GUILayout.Label(bad > 0 ? $"{bad} 项是 Poor 或更差" : "没有 Poor 以下的项", EditorStyles.miniLabel);
            }
            EditorGUILayout.LabelField((PerformanceStats.FromSdk ? "数值来自 VRChat SDK 自己的性能统计（和上传面板、AAO 一致），" : "没找到 VRChat SDK，数值是插件自己算的，") + "按电脑版（PC）的标准。这是场景里现在的样子：Modular Avatar、AAO 等会在上传时合并 / 优化。", EditorStyles.wordWrappedMiniLabel);
            EditorGUILayout.Space(4);

            // ---------- 逐项 ----------
            scroll = EditorGUILayout.BeginScrollView(scroll);
            foreach (var r in rows.OrderByDescending(r => r.Rank))
            {
                if (onlyIssues && r.Rank <= Rank.Good) continue;
                if (!onlyIssues && r.Value == 0 && r.BoundsLimits == null && r.Rank == Rank.Excellent && r.Sources.Count == 0) continue; // 没有的东西不占地方
                using (new EditorGUILayout.HorizontalScope(EditorStyles.helpBox))
                {
                    var badge = new GUIStyle(EditorStyles.miniBoldLabel) { alignment = TextAnchor.MiddleCenter };
                    badge.normal.textColor = RankColors[(int)r.Rank];
                    GUILayout.Label(RankNames[(int)r.Rank], badge, GUILayout.Width(70));
                    GUILayout.Label(r.Label, GUILayout.Width(150));
                    GUILayout.Label(r.Display, EditorStyles.boldLabel, GUILayout.MinWidth(80));
                    GUILayout.FlexibleSpace();
                    GUILayout.Label(r.NextLimit, EditorStyles.miniLabel);
                    using (new EditorGUI.DisabledScope(r.Sources.Count == 0))
                        if (GUILayout.Button("选中", EditorStyles.miniButton, GUILayout.Width(44)))
                        {
                            Selection.objects = r.Sources.Distinct().ToArray();
                            EditorGUIUtility.PingObject(r.Sources[0]);
                        }
                }
                if (r.Rank >= Rank.Medium && !string.IsNullOrEmpty(r.Tip))
                    EditorGUILayout.LabelField("　" + r.Tip, EditorStyles.wordWrappedMiniLabel);
            }
            EditorGUILayout.EndScrollView();
        }
    }
}
