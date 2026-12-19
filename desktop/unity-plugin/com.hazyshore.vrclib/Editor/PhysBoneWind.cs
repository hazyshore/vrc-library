using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PhysBoneWind
    {
        internal const string Title = "PhysBone 风场";
        const string LegacyColliderName = "Airflow";
        internal const string AssetFolder = "Assets/VrcLibrary/PhysBoneWind";
        internal const string BoneName = "VRC.SDK3.Dynamics.PhysBone.Components.VRCPhysBone";
        const string ColliderTypeName = "VRC.SDK3.Dynamics.PhysBone.Components.VRCPhysBoneCollider";
        internal const string MaNamespace = "nadena.dev.modular_avatar.core.";
        internal const string MaMerge = MaNamespace + "ModularAvatarMergeAnimator";
        internal const string MaParameters = MaNamespace + "ModularAvatarParameters";
        internal const string MaMenu = MaNamespace + "ModularAvatarMenuInstaller";
        internal const string MenuTypeName = "VRC.SDK3.Avatars.ScriptableObjects.VRCExpressionsMenu";

        internal enum Area { Off, Hair, Clothes }

        internal sealed class Target
        {
            public Component bone;
            public Transform root;
            public List<Transform> segments;
            public Area suggested;
            public bool usable;
            public bool supportsMotion;
            public Vector3 endpoint;
            public string multiChildMode;
        }

        internal sealed class Installation
        {
            public GameObject source;
            public Component legacy;
            public Component[] colliders;
            public AnimatorController controller;
            public PhysBoneWindSettings settings;
        }

        internal static Type ColliderType => PhysBoneMerge.FindType(ColliderTypeName);

        internal static string DependencyError(bool forInstall)
        {
            if (ColliderType == null || PhysBoneMerge.FindType(BoneName) == null)
                return "需要 VRChat Avatars SDK。";
            if (forInstall && new[] { MaMerge, MaParameters, MaMenu, MenuTypeName }.Any(n => PhysBoneMerge.FindType(n) == null))
                return "安装到 Avatar 需要 Modular Avatar。可以先在 Play 模式预览。";
            return null;
        }

        internal static Transform Head(Component avatar)
        {
            var animator = avatar.GetComponent<Animator>();
            return animator != null && animator.isHuman ? animator.GetBoneTransform(HumanBodyBones.Head) : null;
        }

        internal static List<Target> Scan(Component avatar)
        {
            var result = new List<Target>();
            var type = PhysBoneMerge.FindType(BoneName);
            if (type == null) return result;
            var head = Head(avatar);
            var hairBones = new HashSet<Transform>();
            var clothesBones = new HashSet<Transform>();
            foreach (var mesh in avatar.GetComponentsInChildren<SkinnedMeshRenderer>(true))
            {
                var group = NamedArea(mesh.transform, avatar.transform);
                if (group == Area.Off) continue;
                var usedBones = group == Area.Hair ? hairBones : clothesBones;
                if (mesh.sharedMesh == null || !mesh.sharedMesh.isReadable) continue;
                var bones = mesh.bones;
                var used = mesh.sharedMesh.GetAllBoneWeights();
                foreach (var weight in used)
                    if (weight.weight > 0f && weight.boneIndex >= 0 && weight.boneIndex < bones.Length &&
                        bones[weight.boneIndex] != null)
                        usedBones.Add(bones[weight.boneIndex]);
            }

            foreach (var bone in avatar.GetComponentsInChildren(type, true))
            {
                if (PhysBoneMerge.AvatarDescriptor(bone.gameObject) != avatar) continue;
                using var settings = new SerializedObject(bone);
                var root = settings.FindProperty("rootTransform")?.objectReferenceValue as Transform ?? bone.transform;
                if (!root.IsChildOf(avatar.transform)) continue;
                var ignored = new HashSet<Transform>();
                var ignoreList = settings.FindProperty("ignoreTransforms");
                if (ignoreList != null)
                    for (int i = 0; i < ignoreList.arraySize; i++)
                        ignored.Add(ignoreList.GetArrayElementAtIndex(i).objectReferenceValue as Transform);

                var segments = new List<Transform>();
                CollectSegments(root, ignored, segments);
                var endpoint = settings.FindProperty("endpointPosition")?.vector3Value ?? Vector3.zero;
                var multiChild = settings.FindProperty("multiChildType");
                string multiChildMode = multiChild != null && multiChild.enumValueIndex >= 0 &&
                    multiChild.enumValueIndex < multiChild.enumNames.Length ? multiChild.enumNames[multiChild.enumValueIndex] : "Ignore";
                var group = NamedArea(root, avatar.transform);
                if (group == Area.Off && segments.Skip(endpoint.sqrMagnitude > 0f ? 0 : 1).Any(hairBones.Contains)) group = Area.Hair;
                if (group == Area.Off && segments.Skip(endpoint.sqrMagnitude > 0f ? 0 : 1).Any(clothesBones.Contains) &&
                    (head == null || !root.IsChildOf(head))) group = Area.Clothes;
                if (group == Area.Clothes && IsBodyChain(root.name)) group = Area.Off;
                result.Add(new Target
                {
                    bone = bone,
                    root = root,
                    segments = segments,
                    suggested = group,
                    supportsMotion = segments.Count > 1 || (segments.Count == 1 && endpoint.sqrMagnitude > 0f),
                    endpoint = endpoint,
                    multiChildMode = multiChildMode,
                    usable = settings.FindProperty("colliders")?.isArray == true &&
                        (settings.FindProperty("radius")?.floatValue ?? 0f) > 0f &&
                        (segments.Count > 1 || (segments.Count == 1 && endpoint.sqrMagnitude > 0f))
                });
            }
            return result.OrderBy(t => t.suggested == Area.Off).ThenBy(t => t.suggested).ThenBy(t => t.root.name).ToList();
        }

        static readonly string[] HairNames = { "hair", "bang", "ahoge", "髪", "ヘア", "头发", "刘海", "馬尾", "马尾" };
        static readonly string[] ClothesNames =
            { "skirt", "dress", "cape", "cloak", "coat", "sleeve", "scarf", "jacket", "hem", "kimono",
              "衣服", "裙", "袖", "斗篷", "披风", "衣摆", "スカート", "マント", "袖", "裾" };

        static bool IsBodyChain(string name)
        {
            return new[] { "breast", "bust", "boob", "胸", "乳房" }
                .Any(part => name.StartsWith(part, StringComparison.OrdinalIgnoreCase));
        }

        static Area NamedArea(Transform item, Transform avatar)
        {
            for (var node = item; node != null && node != avatar; node = node.parent)
            {
                if (HairNames.Any(word => node.name.IndexOf(word, StringComparison.OrdinalIgnoreCase) >= 0)) return Area.Hair;
                if (ClothesNames.Any(word => node.name.IndexOf(word, StringComparison.OrdinalIgnoreCase) >= 0)) return Area.Clothes;
            }
            return Area.Off;
        }

        static void CollectSegments(Transform root, HashSet<Transform> ignored, List<Transform> segments)
        {
            if (ignored.Contains(root)) return;
            segments.Add(root);
            foreach (Transform child in root)
                CollectSegments(child, ignored, segments);
        }

        internal static bool Linked(Component bone, Component collider)
        {
            if (bone == null || collider == null) return false;
            using var settings = new SerializedObject(bone);
            var links = settings.FindProperty("colliders");
            return links != null && Enumerable.Range(0, links.arraySize)
                .Any(i => links.GetArrayElementAtIndex(i).objectReferenceValue == collider);
        }

        internal static bool Link(Component bone, Component collider, bool add, bool undo)
        {
            using var settings = new SerializedObject(bone);
            var links = settings.FindProperty("colliders");
            if (links == null) return false;
            bool linked = Enumerable.Range(0, links.arraySize)
                .Any(i => links.GetArrayElementAtIndex(i).objectReferenceValue == collider);
            if (linked == add) return false;
            if (add)
            {
                links.InsertArrayElementAtIndex(links.arraySize);
                links.GetArrayElementAtIndex(links.arraySize - 1).objectReferenceValue = collider;
            }
            else
            {
                for (int i = links.arraySize - 1; i >= 0; i--)
                {
                    var element = links.GetArrayElementAtIndex(i);
                    if (element.objectReferenceValue != collider) continue;
                    element.objectReferenceValue = null;
                    links.DeleteArrayElementAtIndex(i);
                }
            }
            if (undo) settings.ApplyModifiedProperties();
            else settings.ApplyModifiedPropertiesWithoutUndo();
            return true;
        }

        internal static Installation Find(Component avatar)
        {
            var type = PhysBoneMerge.FindType(MaMerge);
            if (type == null || ColliderType == null) return null;
            foreach (var merge in avatar.GetComponentsInChildren(type, true))
            {
                if (PhysBoneMerge.AvatarDescriptor(merge.gameObject) != avatar) continue;
                using var properties = new SerializedObject(merge);
                var controller = properties.FindProperty("animator")?.objectReferenceValue as AnimatorController;
                if (controller == null) continue;
                string path = AssetDatabase.GetAssetPath(controller);
                if (string.IsNullOrEmpty(path)) continue;
                var settings = AssetDatabase.LoadAllAssetsAtPath(path).OfType<PhysBoneWindSettings>().FirstOrDefault();
                if (settings == null) continue;
                var child = merge.transform.Find(LegacyColliderName);
                return new Installation
                {
                    source = merge.gameObject,
                    legacy = child != null ? child.GetComponent(ColliderType) : null,
                    colliders = merge.GetComponentsInChildren(ColliderType, true),
                    controller = controller,
                    settings = settings
                };
            }
            return null;
        }

        internal static void SetAvatarParameterSync(GameObject source, PhysBoneWindSettings settings, bool synced)
        {
            var component = source.GetComponent(PhysBoneMerge.FindType(MaParameters));
            if (component == null) throw new InvalidOperationException("风源缺少 Modular Avatar 参数配置。");
            using var properties = new SerializedObject(component);
            var parameters = properties.FindProperty("parameters");
            for (int i = 0; i < parameters.arraySize; i++)
            {
                var entry = parameters.GetArrayElementAtIndex(i);
                if (IsWindParameter(entry, settings))
                    entry.FindPropertyRelative("localOnly").boolValue = !synced;
            }
            properties.ApplyModifiedProperties();
        }

        static bool IsWindParameter(SerializedProperty entry, PhysBoneWindSettings settings)
        {
            string name = entry.FindPropertyRelative("nameOrPrefix").stringValue;
            string prefix = settings.parameter;
            return !string.IsNullOrEmpty(prefix) &&
                (name == prefix || name.StartsWith(prefix + "/", StringComparison.Ordinal));
        }

        static int InstalledParameterBits(Installation installed)
        {
            if (installed == null) return 0;
            var component = installed.source.GetComponent(PhysBoneMerge.FindType(MaParameters));
            if (component == null) return 0;
            using var properties = new SerializedObject(component);
            var parameters = properties.FindProperty("parameters");
            int bits = 0;
            for (int i = 0; i < parameters.arraySize; i++)
            {
                var entry = parameters.GetArrayElementAtIndex(i);
                if (!IsWindParameter(entry, installed.settings) || entry.FindPropertyRelative("localOnly").boolValue) continue;
                var type = entry.FindPropertyRelative("syncType");
                if (type.enumValueIndex < 0 || type.enumValueIndex >= type.enumNames.Length) continue;
                bits += type.enumNames[type.enumValueIndex] switch { "Int" or "Float" => 8, "Bool" => 1, _ => 0 };
            }
            return bits;
        }

        internal static void CheckAvatarParameterBudget(Component avatar, Installation installed, int nextBits)
        {
            if (nextBits == 0) return;
            if (RemainingParameterBits(avatar, nextBits, InstalledParameterBits(installed)) is int remaining && remaining < 0)
                throw new InvalidOperationException("应用后会超过 Avatar 同步参数预算。开启「不同步参数」可在本地使用。");
        }

        static int? RemainingParameterBits(Component avatar, int nextBits, int previousBits)
        {
            using var properties = new SerializedObject(avatar);
            var parameters = properties.FindProperty("expressionParameters")?.objectReferenceValue;
            var type = parameters != null ? parameters.GetType() : null;
            var limit = type?.GetField("MAX_PARAMETER_COST")?.GetValue(null) is int bits ? bits : 256;
            var info = PhysBoneMerge.FindType("nadena.dev.ndmf.ParameterInfo");
            if (info != null)
            {
                var usage = PhysBoneMerge.FindType("nadena.dev.ndmf.ProvidedParameter")?.GetProperty("BitUsage");
                var ui = info.GetField("ForUI")?.GetValue(null);
                var method = info.GetMethod("GetParametersForObject", new[] { typeof(GameObject),
                    info.GetNestedType("ConflictHandler") ?? typeof(Delegate) });
                // NDMF accounts for both the descriptor and parameters supplied by avatar packages.
                if (ui != null && usage != null && method != null &&
                    method.Invoke(ui, new object[] { avatar.gameObject, null }) is IEnumerable supplied)
                    return limit - supplied.Cast<object>().Sum(p => (int)usage.GetValue(p)) - nextBits + previousBits;
            }
            if (parameters == null) return limit - nextBits;
            return type.GetMethod("CalcTotalCost")?.Invoke(parameters, null) is int used ? limit - used - nextBits : (int?)null;
        }

        internal static void EnsureFolder(string parent, string name)
        {
            if (!AssetDatabase.IsValidFolder(parent + "/" + name)) AssetDatabase.CreateFolder(parent, name);
        }

        internal static void SetEnum(SerializedObject obj, string property, string name) => SetEnum(obj.FindProperty(property), name);

        internal static void SetEnum(SerializedProperty property, string name)
        {
            int index = property == null ? -1 : Array.FindIndex(property.enumNames,
                value => string.Equals(value, name, StringComparison.OrdinalIgnoreCase));
            if (index < 0) throw new InvalidOperationException("当前 SDK 或 MA 版本缺少风场配置项 " + name + "。");
            property.enumValueIndex = index;
        }

        internal static void Detach(Component avatar, Installation installed)
        {
            PhysBoneContactWind.RestoreOriginalFlags(avatar, installed.settings);
            foreach (var bone in avatar.GetComponentsInChildren(PhysBoneMerge.FindType(BoneName), true))
                foreach (var collider in installed.colliders)
                    Link(bone, collider, false, true);
            Undo.DestroyObjectImmediate(installed.source);
        }

        internal static void Remove(Component avatar, Installation installed)
        {
            Undo.IncrementCurrentGroup();
            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName("移除 PhysBone 风场");
            try
            {
                Detach(avatar, installed);
                EditorSceneManager.MarkSceneDirty(avatar.gameObject.scene);
                Undo.CollapseUndoOperations(group);
            }
            catch
            {
                Undo.RevertAllDownToGroup(group);
                throw;
            }
        }
    }
}
