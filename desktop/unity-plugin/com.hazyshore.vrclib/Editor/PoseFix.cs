// 修复 T-Pose：菜单「VRC 素材库 → 修复 T-Pose」，或在层级窗口里右键模型 →「VRC 素材库 → 修复 T-Pose」。
// 模型在场景里停在某个动作的姿势（预览动画、Gesture Manager、动画窗口录制留下的）时，把骨骼恢复成导入时的姿势。
//   - 默认「原始姿势」：从模型的 Avatar 资源里记下的导入姿势恢复（不用另外准备模型），
//     读不到时改读模型 FBX 本身；
//   - 「照参照模型」：拖一个姿势正常的同款模型进来，按人形骨骼逐根照抄（Avatar Matcher 的做法）。
// 默认只恢复旋转和 Hips 的位置，不动缩放（调过胸、头身比的缩放保留）。只动身体的骨骼（Hips 所在的 Armature 下面）：
// 卡住的姿势只作用在身体骨骼上；衣服、头发自己的 Armature 里有很多同名但不是骨骼的物体（PhysBone 碰撞体、机关）
// 和轴向不同的骨骼，按名字去转会转坏（0.148.15 在辉夜的测试副本里实测过），所以不碰。
// 全部记 Undo，Ctrl+Z 能撤销。
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PoseRestore
    {
        internal struct Pose
        {
            public Vector3 position;
            public Quaternion rotation;
        }

        internal sealed class Result
        {
            public int bones, unchanged;
            public float maxAngle;
            public string source, error;
        }

        // 原始姿势：骨骼名 → 导入时的本地位置、旋转。先读 Avatar 资源里的 skeleton，读不到读 FBX。
        internal static Dictionary<string, Pose> Original(GameObject root, out string source)
        {
            source = null;
            var animator = root.GetComponent<Animator>();
            var avatar = animator != null ? animator.avatar : null;
            var map = new Dictionary<string, Pose>();
            if (avatar != null && avatar.isHuman)
            {
                var skeleton = avatar.humanDescription.skeleton;
                if (skeleton != null)
                    foreach (var b in skeleton) // 包括模型根物体本身，它的名字对不上骨骼，不影响
                        if (!string.IsNullOrEmpty(b.name) && !map.ContainsKey(b.name))
                            map[b.name] = new Pose { position = b.position, rotation = b.rotation };
                if (map.Count > 0) source = "Avatar「" + avatar.name + "」记下的导入姿势";
            }
            if (map.Count == 0 && avatar != null)
            {
                var model = AssetDatabase.LoadAssetAtPath<GameObject>(AssetDatabase.GetAssetPath(avatar));
                if (model != null)
                {
                    foreach (var t in model.GetComponentsInChildren<Transform>(true))
                        if (t != model.transform && !map.ContainsKey(t.name))
                            map[t.name] = new Pose { position = t.localPosition, rotation = t.localRotation };
                    if (map.Count > 0) source = "模型文件「" + model.name + "」";
                }
            }
            return map;
        }

        // 照参照模型：人形骨骼逐根对应
        internal static Dictionary<Transform, Pose> FromReference(GameObject root, GameObject reference, out string error)
        {
            error = null;
            var a = root.GetComponent<Animator>();
            var b = reference.GetComponent<Animator>();
            var map = new Dictionary<Transform, Pose>();
            if (a == null || !a.isHuman || b == null || !b.isHuman)
            {
                error = "两个模型都要是 Humanoid（根物体上有 Humanoid 的 Animator）";
                return map;
            }
            for (int i = 0; i < (int)HumanBodyBones.LastBone; i++)
            {
                var to = a.GetBoneTransform((HumanBodyBones)i);
                var from = b.GetBoneTransform((HumanBodyBones)i);
                if (to != null && from != null) map[to] = new Pose { position = from.localPosition, rotation = from.localRotation };
            }
            return map;
        }

        // 身体的骨骼：Hips 的父物体（Armature）下面的
        internal static Transform Armature(GameObject root)
        {
            var animator = root.GetComponent<Animator>();
            var hips = animator != null && animator.isHuman ? animator.GetBoneTransform(HumanBodyBones.Hips) : null;
            if (hips == null) hips = root.GetComponentsInChildren<Transform>(true).FirstOrDefault(t => t.name == "Hips");
            return hips == null ? null : hips.parent != null && hips.parent != root.transform ? hips.parent : hips;
        }

        // 算出每根骨骼该变成什么样。dryRun 时只统计。
        internal static Result Apply(GameObject root, GameObject reference, bool positions, bool dryRun)
        {
            var result = new Result();
            var targets = new Dictionary<Transform, Pose>();
            var armature = Armature(root);
            if (armature == null) { result.error = "找不到 Hips 骨骼"; return result; }
            var animator = root.GetComponent<Animator>();
            var hips = animator != null && animator.isHuman ? animator.GetBoneTransform(HumanBodyBones.Hips) : null;

            if (reference != null)
            {
                foreach (var pair in FromReference(root, reference, out result.error)) targets[pair.Key] = pair.Value;
                if (result.error != null) return result;
                result.source = "参照模型「" + reference.name + "」";
            }
            else
            {
                var byName = Original(root, out result.source);
                if (byName.Count == 0) { result.error = "读不到这个模型导入时的姿势（Animator 没有 Avatar，或 Avatar 不是 Humanoid）。可以改用「参照模型的姿势」"; return result; }
                var seen = new HashSet<string>();
                foreach (var t in armature.GetComponentsInChildren<Transform>(true).OrderBy(Depth))
                    if (byName.TryGetValue(t.name, out var p) && seen.Add(t.name)) targets[t] = p; // 同名的取最浅的那根
            }

            var changed = new List<(Transform t, Pose p)>();
            foreach (var pair in targets)
            {
                var t = pair.Key;
                float angle = Quaternion.Angle(t.localRotation, pair.Value.rotation);
                bool movePos = (positions || t == hips) && (t.localPosition - pair.Value.position).sqrMagnitude > 1e-10f;
                if (angle < 0.01f && !movePos) { result.unchanged++; continue; }
                result.maxAngle = Mathf.Max(result.maxAngle, angle);
                changed.Add((t, pair.Value));
            }
            result.bones = changed.Count;
            if (dryRun || changed.Count == 0) return result;

            Undo.IncrementCurrentGroup(); // 每次修复自成一步，Ctrl+Z 只撤这一次
            Undo.RecordObjects(changed.Select(c => (Object)c.t).ToArray(), "修复 T-Pose");
            foreach (var (t, p) in changed)
            {
                t.localRotation = p.rotation;
                if (positions || t == hips) t.localPosition = p.position;
                PrefabUtility.RecordPrefabInstancePropertyModifications(t);
            }
            SceneView.RepaintAll();
            return result;
        }

        static int Depth(Transform t)
        {
            int d = 0;
            for (var x = t; x != null; x = x.parent) d++;
            return d;
        }
    }

    internal sealed class PoseFixWindow : EditorWindow
    {
        GameObject target, reference;
        bool useReference, positions;
        string message;
        MessageType messageType = MessageType.Info;
        PoseRestore.Result preview;
        List<GameObject> avatars = new List<GameObject>();

        [MenuItem("VRC 素材库/修复 T-Pose", priority = 5)]
        static void Open() => GetWindow<PoseFixWindow>("修复 T-Pose").Show();

        [MenuItem("GameObject/VRC 素材库/修复 T-Pose", false, 50)]
        static void OpenFromHierarchy()
        {
            var w = GetWindow<PoseFixWindow>("修复 T-Pose");
            w.target = AvatarRoot(Selection.activeGameObject);
            w.Recheck();
            w.Show();
        }

        void OnEnable()
        {
            minSize = new Vector2(380, 280);
            FindAvatars();
            if (target == null) target = AvatarRoot(Selection.activeGameObject) ?? avatars.FirstOrDefault();
            Recheck();
        }

        void OnHierarchyChange() { FindAvatars(); Recheck(); Repaint(); }
        void OnFocus() => Recheck();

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

        // 往上找带 VRC Avatar Descriptor 的物体；找不到就往上找带 Humanoid Animator 的
        static GameObject AvatarRoot(GameObject go)
        {
            if (go == null) return null;
            for (var t = go.transform; t != null; t = t.parent)
                if (t.GetComponents<Component>().Any(c => c != null && c.GetType().Name == "VRCAvatarDescriptor")) return t.gameObject;
            for (var t = go.transform; t != null; t = t.parent)
                if (t.GetComponent<Animator>() is Animator a && a.isHuman) return t.gameObject;
            return null;
        }

        void Recheck()
        {
            preview = target == null || useReference && reference == null ? null : PoseRestore.Apply(target, useReference ? reference : null, positions, true);
        }

        void OnGUI()
        {
            EditorGUILayout.Space(6);
            EditorGUILayout.LabelField("模型停在某个动作的姿势里（预览动画、Gesture Manager、录制动画留下的）时，把身体骨骼恢复成导入时的 T-Pose / A-Pose。", EditorStyles.wordWrappedLabel);
            EditorGUILayout.Space(6);

            EditorGUI.BeginChangeCheck();
            if (avatars.Count > 0)
            {
                int index = Mathf.Max(0, avatars.IndexOf(target));
                int picked = EditorGUILayout.Popup("场景里的模型", index, avatars.Select(a => a.name).ToArray());
                if (picked != index || target == null) target = avatars[picked];
            }
            target = (GameObject)EditorGUILayout.ObjectField("要修的模型", target, typeof(GameObject), true);
            useReference = EditorGUILayout.Popup("恢复成", useReference ? 1 : 0, new[] { "导入时的原始姿势（推荐）", "参照模型的姿势" }) == 1;
            if (useReference)
                reference = (GameObject)EditorGUILayout.ObjectField(new GUIContent("参照模型", "拖一个姿势正常的同款模型（比如把模型的 prefab 或 FBX 再拖一个进场景）"), reference, typeof(GameObject), true);
            positions = EditorGUILayout.ToggleLeft(new GUIContent("连骨骼位置一起恢复", "默认只恢复旋转和 Hips 的位置。勾上会把所有骨骼的位置也恢复，手动挪过的骨骼会被改回去"), positions);
            if (EditorGUI.EndChangeCheck()) { message = null; Recheck(); }

            EditorGUILayout.Space(8);
            if (target == null)
                EditorGUILayout.HelpBox("选一个模型（场景里带 VRC Avatar Descriptor 的，或 Humanoid 的模型）", MessageType.Info);
            else if (useReference && reference == null)
                EditorGUILayout.HelpBox("拖一个姿势正常的同款模型到「参照模型」", MessageType.Info);
            else if (preview != null && preview.error != null)
                EditorGUILayout.HelpBox(preview.error, MessageType.Warning);
            else if (preview != null)
                EditorGUILayout.HelpBox(preview.bones == 0
                    ? $"姿势和{preview.source}一样，不用修"
                    : $"按{preview.source}，有 {preview.bones} 根骨骼不一样（最多差 {preview.maxAngle:0}°）。只差几度的多半是手指，模型本来就这样摆的，不修也行",
                    preview.bones == 0 ? MessageType.Info : MessageType.Warning);

            using (new EditorGUI.DisabledScope(target == null || preview == null || preview.error != null || preview.bones == 0))
                if (GUILayout.Button("修复", GUILayout.Height(30)))
                {
                    var r = PoseRestore.Apply(target, useReference ? reference : null, positions, false);
                    if (r.error != null) { message = r.error; messageType = MessageType.Error; }
                    else { message = $"恢复了 {r.bones} 根骨骼的姿势。不对的话 Ctrl+Z 撤销"; messageType = MessageType.Info; }
                    Recheck();
                }
            if (message != null) EditorGUILayout.HelpBox(message, messageType);
        }
    }
}
