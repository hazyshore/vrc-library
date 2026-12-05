using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 只生成 AAO 的合并配置。骨骼和原组件由 AAO 在 Avatar 副本上处理。
    internal static class PhysBoneMerge
    {
        const string BoneTypeName = "VRC.SDK3.Dynamics.PhysBone.Components.VRCPhysBone";
        const string MergeTypeName = "Anatawa12.AvatarOptimizer.MergePhysBone";
        const string UndoName = "合并相同设置的 PhysBone";
        static readonly HashSet<string> Metadata = new HashSet<string>
        {
            "m_ObjectHideFlags", "m_CorrespondingSourceObject", "m_PrefabInstance", "m_PrefabAsset",
            "m_GameObject", "m_Enabled", "m_EditorHideFlags", "m_Script", "m_Name", "m_EditorClassIdentifier",
            "rootTransform"
        };

        internal sealed class Plan
        {
            public string Error;
            public int Count;
            public readonly List<Group> Groups = new List<Group>();
            public readonly Dictionary<string, int> Skipped = new Dictionary<string, int>();

            public void Skip(string reason)
            {
                Skipped.TryGetValue(reason, out var count);
                Skipped[reason] = count + 1;
            }
        }

        internal sealed class Group
        {
            public Transform Parent;
            public int Depth;
            public bool Grabbable;
            public bool Selected;
            public readonly List<Component> Bones = new List<Component>();
            public string Key => (Grabbable ? "grab:" : "") + string.Join(",", Bones.Select(b => b.GetInstanceID()).OrderBy(id => id));
        }

        internal static Type FindType(string name) =>
            AppDomain.CurrentDomain.GetAssemblies().Select(a => a.GetType(name, false)).FirstOrDefault(t => t != null);

        internal static Component AvatarDescriptor(GameObject scope)
        {
            for (var t = scope != null ? scope.transform : null; t != null; t = t.parent)
            {
                var descriptor = t.GetComponents<Component>().FirstOrDefault(c => c != null && c.GetType().Name == "VRCAvatarDescriptor");
                if (descriptor != null) return descriptor;
            }
            return null;
        }

        static Transform Root(SerializedObject bone) =>
            bone.FindProperty("rootTransform")?.objectReferenceValue as Transform ?? ((Component)bone.targetObject).transform;

        static bool IsWithin(Transform target, Transform scope) => target == scope || target.IsChildOf(scope);

        static bool IsSetting(SerializedProperty property, string name)
        {
            if (property == null) return false;
            if (property.propertyType == SerializedPropertyType.Boolean)
                return name == "False" && !property.boolValue;
            if (property.propertyType != SerializedPropertyType.Enum) return false;
            int index = property.enumValueIndex;
            var names = property.enumNames;
            return index >= 0 && index < names.Length && string.Equals(names[index], name, StringComparison.OrdinalIgnoreCase);
        }

        static bool SettingsEqual(SerializedObject a, SerializedObject b)
        {
            var property = a.GetIterator();
            if (!property.Next(true)) return false;
            do
            {
                if (Metadata.Contains(property.name)) continue;
                var other = b.FindProperty(property.propertyPath);
                if (other == null || !SerializedProperty.DataEquals(property, other)) return false;
            } while (property.Next(false));
            return true;
        }

        static int Depth(Transform root, HashSet<Transform> ignored)
        {
            int depth = 0;
            foreach (Transform child in root)
                if (!ignored.Contains(child))
                    depth = Math.Max(depth, 1 + Depth(child, ignored));
            return depth;
        }

        static bool HasCurves(SerializedObject settings)
        {
            var property = settings.GetIterator();
            if (!property.Next(true)) return false;
            do
            {
                if (property.propertyType == SerializedPropertyType.AnimationCurve && property.animationCurveValue?.length > 0)
                    return true;
            } while (property.Next(false));
            return false;
        }

        internal static Plan Scan(GameObject scope)
        {
            var plan = new Plan();
            if (scope == null) return plan;
            if (EditorUtility.IsPersistent(scope) || !scope.scene.IsValid() || !scope.scene.isLoaded)
            {
                plan.Error = "请选择场景里的模型、衣服或头发。";
                return plan;
            }
            var descriptor = AvatarDescriptor(scope);
            if (descriptor == null)
            {
                plan.Error = "所选物体需要位于带 VRChat Avatar Descriptor 的模型下。";
                return plan;
            }
            var boneType = FindType(BoneTypeName);
            var mergeType = FindType(MergeTypeName);
            var sources = mergeType?.GetProperty("PhysBones");
            if (boneType == null || sources?.PropertyType.GetMethod("Add") == null ||
                mergeType.GetMethod("Initialize", new[] { typeof(int) }) == null ||
                mergeType.GetProperty("MakeParent") == null)
            {
                plan.Error = "需要 VRChat Avatars SDK 和 Avatar Optimizer（AAO）1.9 或以上。";
                return plan;
            }

            var avatar = descriptor.transform;
            var bones = avatar.GetComponentsInChildren(boneType, true)
                .Where(b => AvatarDescriptor(b.gameObject) == descriptor).ToArray();
            var roots = new Dictionary<Component, Transform>();
            foreach (var bone in bones)
            {
                using (var settings = new SerializedObject(bone))
                    roots.Add(bone, Root(settings));
            }

            var alreadyMerged = new HashSet<Component>();
            foreach (var merge in avatar.GetComponentsInChildren(mergeType, true))
                if (sources.GetValue(merge) is IEnumerable components)
                    foreach (var source in components)
                        if (source is Component bone) alreadyMerged.Add(bone);

            var animated = FindAnimatedPaths(descriptor, boneType);
            var groups = new List<Group>();
            foreach (var bone in bones)
            {
                var root = roots[bone];
                if (!IsWithin(root, scope.transform)) continue;
                plan.Count++;
                using (var settings = new SerializedObject(bone))
                {
                    string reason = SkipReason(bone, root, avatar, settings, roots, alreadyMerged, animated);
                    if (reason != null)
                    {
                        plan.Skip(reason);
                        continue;
                    }

                    var ignored = new HashSet<Transform>();
                    var ignores = settings.FindProperty("ignoreTransforms");
                    for (int i = 0; ignores != null && i < ignores.arraySize; i++)
                        if (ignores.GetArrayElementAtIndex(i).objectReferenceValue is Transform ignore) ignored.Add(ignore);
                    int depth = HasCurves(settings) ? Depth(root, ignored) : -1;
                    var group = groups.FirstOrDefault(g =>
                    {
                        if (g.Parent != root.parent || g.Depth != depth) return false;
                        using (var first = new SerializedObject(g.Bones[0]))
                            return SettingsEqual(first, settings);
                    });
                    if (group == null)
                    {
                        bool grabbable = !IsSetting(settings.FindProperty("allowGrabbing"), "False") ||
                            !IsSetting(settings.FindProperty("allowPosing"), "False");
                        group = new Group { Parent = root.parent, Depth = depth, Grabbable = grabbable, Selected = !grabbable };
                        groups.Add(group);
                    }
                    group.Bones.Add(bone);
                }
            }
            foreach (var group in groups)
                if (group.Bones.Count > 1) plan.Groups.Add(group);
                else plan.Skip("没有同父级且设置一致的配对");
            return plan;
        }

        static string SkipReason(Component bone, Transform root, Transform avatar, SerializedObject settings,
            Dictionary<Component, Transform> roots, HashSet<Component> merged, List<AnimatedPaths> animated)
        {
            if (merged.Contains(bone)) return "已经在 AAO 合并组中";
            if (!(bone is Behaviour behaviour) || !behaviour.isActiveAndEnabled || !root.gameObject.activeInHierarchy)
                return "组件或根骨骼已停用";
            if (root == avatar || root.parent == null || AvatarDescriptor(root.gameObject)?.transform != avatar)
                return "根骨骼不在同一个模型内部";
            if (!IsSetting(settings.FindProperty("multiChildType"), "Ignore")) return "多子节点模式不是 Ignore";
            if (settings.FindProperty("isAnimated")?.boolValue == true) return "启用了 Is Animated";
            if (!string.IsNullOrEmpty(settings.FindProperty("parameter")?.stringValue)) return "绑定了 PhysBone 参数";
            if (roots.Any(other => other.Key != bone && (IsWithin(other.Value, root) || IsWithin(root, other.Value))))
                return "与其他 PhysBone 的根骨骼重叠";

            foreach (var bindings in animated)
            {
                if (bindings.ControlsBone(bone.transform) ||
                    bindings.ControlsActivation(root, root.parent) ||
                    bindings.ControlsActivation(bone.transform, CommonAncestor(bone.transform, root.parent)))
                    return "动画单独控制组件或分支启停";
            }
            return null;
        }

        static Transform CommonAncestor(Transform a, Transform b)
        {
            for (var t = a; t != null; t = t.parent)
                if (IsWithin(b, t)) return t;
            return null;
        }

        sealed class AnimatedPaths
        {
            public Transform Root;
            public readonly HashSet<string> Bones = new HashSet<string>();
            public readonly HashSet<string> Active = new HashSet<string>();

            public bool ControlsBone(Transform target) =>
                IsWithin(target, Root) && Bones.Contains(AnimationUtility.CalculateTransformPath(target, Root));

            public bool ControlsActivation(Transform target, Transform shared)
            {
                for (var t = target; t != null && t != shared && IsWithin(t, Root); t = t.parent)
                    if (Active.Contains(AnimationUtility.CalculateTransformPath(t, Root))) return true;
                return false;
            }
        }

        static List<AnimatedPaths> FindAnimatedPaths(Component descriptor, Type boneType)
        {
            var controllers = new Dictionary<Transform, HashSet<RuntimeAnimatorController>>();
            void Add(Transform origin, RuntimeAnimatorController controller)
            {
                if (controller == null) return;
                if (!controllers.TryGetValue(origin, out var list))
                    controllers.Add(origin, list = new HashSet<RuntimeAnimatorController>());
                list.Add(controller);
            }

            var avatar = descriptor.transform;
            foreach (var animator in avatar.GetComponentsInChildren<Animator>(true))
                Add(animator.transform, animator.runtimeAnimatorController);

            using (var settings = new SerializedObject(descriptor))
                foreach (string name in new[] { "baseAnimationLayers", "specialAnimationLayers" })
                {
                    var layers = settings.FindProperty(name);
                    for (int i = 0; layers != null && i < layers.arraySize; i++)
                        Add(avatar, layers.GetArrayElementAtIndex(i).FindPropertyRelative("animatorController")?.objectReferenceValue as RuntimeAnimatorController);
                }

            foreach (var component in avatar.GetComponentsInChildren<Component>(true))
            {
                if (component == null || component.GetType().Name != "ModularAvatarMergeAnimator") continue;
                using (var settings = new SerializedObject(component))
                {
                    var controller = settings.FindProperty("animator")?.objectReferenceValue as RuntimeAnimatorController;
                    Add(avatar, controller);
                    Add(component.transform, controller);
                }
            }

            var result = new List<AnimatedPaths>();
            foreach (var pair in controllers)
            {
                var bindings = new AnimatedPaths { Root = pair.Key };
                foreach (var clip in pair.Value.SelectMany(c => c.animationClips).Where(c => c != null).Distinct())
                    foreach (var binding in AnimationUtility.GetCurveBindings(clip))
                    {
                        if (binding.type == boneType) bindings.Bones.Add(binding.path);
                        if (binding.type == typeof(GameObject) && binding.propertyName == "m_IsActive") bindings.Active.Add(binding.path);
                    }
                if (bindings.Bones.Count > 0 || bindings.Active.Count > 0) result.Add(bindings);
            }
            return result;
        }

        internal static int Apply(GameObject scope, HashSet<string> selected)
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode)
                throw new InvalidOperationException("请先退出 Unity 运行模式。");
            var plan = Scan(scope);
            if (plan.Error != null) throw new InvalidOperationException(plan.Error);
            var groups = plan.Groups.Where(g => selected.Contains(g.Key)).ToArray();
            if (groups.Length != selected.Count)
                throw new InvalidOperationException("动骨设置或层级已改变，请重新扫描。");
            if (groups.Length == 0) return 0;

            var type = FindType(MergeTypeName);
            var initialize = type.GetMethod("Initialize", new[] { typeof(int) });
            var makeParent = type.GetProperty("MakeParent");
            var sources = type.GetProperty("PhysBones");
            var add = sources.PropertyType.GetMethod("Add");
            Undo.IncrementCurrentGroup();
            int undo = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(UndoName);
            try
            {
                foreach (var group in groups)
                {
                    var go = new GameObject(GameObjectUtility.GetUniqueNameForSibling(group.Parent, "PhysBone 合并"));
                    Undo.RegisterCreatedObjectUndo(go, UndoName);
                    Undo.SetTransformParent(go.transform, group.Parent, UndoName);
                    go.transform.localPosition = Vector3.zero;
                    go.transform.localRotation = Quaternion.identity;
                    go.transform.localScale = Vector3.one;

                    var merge = Undo.AddComponent(go, type);
                    Undo.RecordObject(merge, UndoName);
                    initialize.Invoke(merge, new object[] { 1 });
                    makeParent.SetValue(merge, false);
                    var list = sources.GetValue(merge);
                    foreach (var bone in group.Bones) add.Invoke(list, new object[] { bone });
                    EditorUtility.SetDirty(merge);
                }
                Undo.FlushUndoRecordObjects();
                Undo.CollapseUndoOperations(undo);
            }
            catch
            {
                Undo.RevertAllDownToGroup(undo);
                throw;
            }
            return groups.Sum(g => g.Bones.Count - 1);
        }
    }
}
