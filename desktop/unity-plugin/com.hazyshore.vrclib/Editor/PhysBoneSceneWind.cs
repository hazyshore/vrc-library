using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using Tuning = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings.Tuning;
using Band = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings.SceneBand;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PhysBoneSceneWind
    {
        const int Schema = 2;
        internal const string Bank = "Airflow";
        const string Portrait = "Portrait Airflow";
        const string UndoName = "场景风源";

        internal const string SecondBank = "Clothes Airflow";
        static float ColumnRadius(float width, int columns) => width / (2f + 0.85f * (columns - 1));
        static float ColumnOffset(float radius, int columns, int index) => (index - (columns - 1) * 0.5f) * radius * 0.85f;

        internal static void FitForAvatar(Component avatar, bool fromBack, out Vector3 position, out Quaternion rotation,
            Tuning tuning)
        {
            var targets = PhysBoneWind.Scan(avatar);
            var selected = targets.Where(t => t.usable && t.suggested != PhysBoneWind.Area.Off)
                .ToDictionary(t => t.bone, t => t.suggested);
            var samples = PhysBonePhotoRig.Sample(avatar.gameObject, Vector3.zero, Quaternion.identity, targets, selected);
            var forward = Vector3.ProjectOnPlane(avatar.transform.forward, Vector3.up).normalized;
            if (forward.sqrMagnitude < 0.5f) forward = Vector3.forward;
            if (!fromBack) forward = -forward;
            rotation = Quaternion.LookRotation(forward);
            var right = rotation * Vector3.right;
            var bands = samples.Where(pair => pair.Value.Length > 0)
                .Select(pair => FitBand(avatar.transform, pair.Value, forward, right, tuning,
                    pair.Key == PhysBoneWind.Area.Clothes)).ToArray();
            if (bands.Length == 0) throw new InvalidOperationException("未找到可对准的头发或衣服 PhysBone。");

            var center = bands.Select(b => b.center).Aggregate(Vector3.zero, (sum, p) => sum + p) / bands.Length;
            position = right * center.x + Vector3.up * center.y + forward * center.z;
            for (int i = 0; i < bands.Length; i++) bands[i].center -= center;
            tuning.sceneBands = bands;
        }

        static Band FitBand(Transform avatar, PhysBonePhotoRig.SamplePoint[] points, Vector3 forward, Vector3 right,
            Tuning tuning, bool clothes)
        {
            float scale = Mathf.Abs(avatar.lossyScale.x);
            var samples = points.Select(p =>
            {
                var world = avatar.TransformPoint(p.location);
                return (x: Vector3.Dot(world, right), y: world.y, z: Vector3.Dot(world, forward), radius: p.radius * scale);
            }).ToArray();
            float left = samples.Min(p => p.x), rightmost = samples.Max(p => p.x);
            float centerX = (left + rightmost) * 0.5f;
            float bottom = samples.Min(p => p.y), top = samples.Max(p => p.y);
            float width = Mathf.Clamp(rightmost - left + 0.20f, 0.4f, tuning.width);
            float height = Mathf.Clamp(top - bottom + 0.20f, 0.40f, tuning.height);
            float radius = ColumnRadius(width, tuning.columns);
            var offsets = Enumerable.Range(0, tuning.columns).Select(i => centerX + ColumnOffset(radius, tuning.columns, i)).ToArray();
            var leadingFaces = samples.Select(p =>
            {
                float dx = offsets.Min(x => Mathf.Abs(x - p.x));
                float combined = radius + p.radius;
                return p.z - Mathf.Sqrt(Mathf.Max(0f, combined * combined - dx * dx)) + radius;
            }).OrderBy(z => z).ToArray();
            return new Band
            {
                center = new Vector3(centerX, (bottom + top) * 0.5f, PhysBonePhotoRig.Approach(leadingFaces, 0.05f) - 0.002f),
                width = width,
                height = height,
                clothes = clothes
            };
        }

        internal static PhysBoneWindSettings Read(GameObject source)
        {
            var animator = source != null ? source.GetComponent<Animator>() : null;
            var controller = animator != null ? animator.runtimeAnimatorController : null;
            if (controller == null) return null;
            string path = AssetDatabase.GetAssetPath(controller);
            if (string.IsNullOrEmpty(path)) return null;
            return AssetDatabase.LoadAllAssetsAtPath(path).OfType<PhysBoneWindSettings>()
                .FirstOrDefault(s => s.schema == Schema);
        }

        internal static GameObject Apply(GameObject source, Vector3 position, Quaternion rotation, Tuning tuning,
            Component subject)
        {
            string error = PhysBoneWind.DependencyError(false);
            if (error != null) throw new InvalidOperationException(error);
            var old = Read(source);
            if (source != null && old == null) throw new InvalidOperationException("请选择用插件生成的场景风源。");
            if (tuning.scenePortrait && (subject == null || EditorUtility.IsPersistent(subject) ||
                !subject.gameObject.scene.IsValid() || (source != null && subject.gameObject.scene != source.scene)))
                throw new InvalidOperationException("定向拍照需要一个与风源位于同一场景的 Avatar。");
            Undo.IncrementCurrentGroup();
            int undo = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(UndoName);
            string newPath = null;
            try
            {
                if (source == null)
                {
                    source = new GameObject("VrcLib Scene Wind");
                    if (tuning.scenePortrait && source.scene != subject.gameObject.scene)
                        UnityEngine.SceneManagement.SceneManager.MoveGameObjectToScene(source, subject.gameObject.scene);
                    Undo.RegisterCreatedObjectUndo(source, UndoName);
                }
                Undo.RecordObject(source.transform, UndoName);
                var heading = rotation * Vector3.forward;
                source.transform.SetPositionAndRotation(position,
                    Quaternion.Euler(0f, Mathf.Atan2(heading.x, heading.z) * Mathf.Rad2Deg, 0f));
                var bands = tuning.sceneBands != null && tuning.sceneBands.Length > 0
                    ? tuning.sceneBands : new[] { new Band { width = tuning.width, height = tuning.height } };
                if (!tuning.scenePortrait) RemovePortrait(source);
                var secondary = source.transform.Find(SecondBank);
                if ((tuning.scenePortrait || bands.Length == 1) && secondary != null)
                    Undo.DestroyObjectImmediate(secondary.gameObject);
                if (tuning.scenePortrait)
                {
                    var global = source.transform.Find(Bank);
                    if (global != null) Undo.DestroyObjectImmediate(global.gameObject);
                }
                else
                {
                    for (int i = 0; i < bands.Length; i++)
                        ConfigureBank(source.transform, i == 0 ? Bank : SecondBank, bands[i], tuning.columns);
                }

                var animator = source.GetComponent<Animator>();
                if (animator == null) animator = Undo.AddComponent<Animator>(source);
                var controller = animator.runtimeAnimatorController as AnimatorController;
                string owner = GlobalObjectId.GetGlobalObjectIdSlow(source).ToString();
                if (old == null || old.owner != owner || Resources.FindObjectsOfTypeAll<Animator>()
                    .Any(a => a != animator && a.runtimeAnimatorController == controller))
                {
                    PhysBoneWind.EnsureFolder("Assets", "VrcLibrary");
                    PhysBoneWind.EnsureFolder("Assets/VrcLibrary", "PhysBoneWind");
                    newPath = AssetDatabase.GenerateUniqueAssetPath(PhysBoneWind.AssetFolder + "/SceneWind.controller");
                    controller = AnimatorController.CreateAnimatorControllerAtPath(newPath);
                    old = ScriptableObject.CreateInstance<PhysBoneWindSettings>();
                    old.name = "Scene Wind Settings";
                    old.schema = Schema;
                    old.owner = owner;
                    old.clips = new[] { PhysBonePhotoRig.NewClip(controller, "Scene Airflow") };
                    AssetDatabase.AddObjectToAsset(old, controller);
                    var state = controller.layers[0].stateMachine.AddState("Airflow");
                    state.motion = old.clips[0];
                    state.writeDefaultValues = false;
                    Undo.RecordObject(animator, UndoName);
                    animator.runtimeAnimatorController = controller;
                    animator.cullingMode = AnimatorCullingMode.AlwaysAnimate;
                }
                Undo.RegisterCompleteObjectUndo(new UnityEngine.Object[] { old, old.clips[0] }, UndoName);
                old.tuning = tuning.Copy();
                var clip = old.clips[0];
                var guides = tuning.scenePortrait
                    ? ConfigurePortrait(source.transform, subject, tuning)
                    : bands.Select((band, i) =>
                    {
                        float radius = ColumnRadius(band.width, tuning.columns);
                        return new PhysBoneWindSettings.SceneGuide
                        {
                            path = i == 0 ? Bank : SecondBank,
                            center = band.center - Vector3.forward * radius,
                            size = new Vector2(band.width, band.height),
                            surfaceOffset = radius,
                            strength = 1f,
                            clothes = band.clothes
                        };
                    }).ToArray();
                old.sceneGuides = guides;
                var usedPaths = new HashSet<string>(guides.Select(g => g.path));
                foreach (var binding in AnimationUtility.GetCurveBindings(clip))
                    if (!usedPaths.Contains(binding.path))
                        AnimationUtility.SetEditorCurve(clip, binding, null);
                foreach (var guide in guides)
                {
                    var curve = GuideCurve(guide, tuning);
                    var keys = curve.keys;
                    for (int key = 0; key < keys.Length; key++) keys[key].value += guide.center.z;
                    curve.keys = keys;
                    var bank = source.transform.Find(guide.path);
                    Vector3 start = new Vector3(tuning.scenePortrait ? 0f : guide.center.x,
                        tuning.scenePortrait ? 0f : guide.center.y, keys[0].value);
                    Undo.RecordObject(bank, UndoName);
                    bank.localPosition = start;
                    float duration = keys[keys.Length - 1].time;
                    PhysBonePhotoRig.Bind(clip, guide.path, typeof(Transform), "m_LocalPosition.x",
                        AnimationCurve.Constant(0f, duration, start.x));
                    PhysBonePhotoRig.Bind(clip, guide.path, typeof(Transform), "m_LocalPosition.y",
                        AnimationCurve.Constant(0f, duration, start.y));
                    PhysBonePhotoRig.Bind(clip, guide.path, typeof(Transform), "m_LocalPosition.z", curve);
                }
                PhysBonePhotoRig.SetLoop(old.clips[0], true);
                EditorUtility.SetDirty(old);
                EditorSceneManager.MarkSceneDirty(source.scene);
                Undo.FlushUndoRecordObjects();
                AssetDatabase.SaveAssets();
                Undo.CollapseUndoOperations(undo);
                return source;
            }
            catch
            {
                Undo.RevertAllDownToGroup(undo);
                if (newPath != null) AssetDatabase.DeleteAsset(newPath);
                throw;
            }
        }

        internal static AnimationCurve GuideCurve(PhysBoneWindSettings.SceneGuide guide, Tuning tuning)
        {
            return PhysBoneWindSettings.PhotoAirflow(tuning, guide.strength, tuning.gust,
                guide.clothes ? PhysBoneWind.Area.Clothes : PhysBoneWind.Area.Hair, tuning.scenePortrait);
        }

        sealed class PortraitChain
        {
            public Component bone;
            public PhysBoneWind.Area area;
            public PhysBonePhotoRig.SamplePoint[] points;
            public float depth;
        }

        static PhysBoneWindSettings.SceneGuide[] ConfigurePortrait(Transform source, Component subject, Tuning tuning)
        {
            var avatar = subject.transform;
            float scale = Mathf.Abs(avatar.lossyScale.x / Mathf.Max(0.0001f, Mathf.Abs(source.lossyScale.x)));
            var chains = PhysBoneWind.Scan(subject).Where(t => t.usable && t.suggested != PhysBoneWind.Area.Off)
                .Select(t => new PortraitChain
                {
                    bone = t.bone,
                    area = t.suggested,
                    points = PhysBonePhotoRig.SampleChain(avatar.gameObject, Vector3.zero, Quaternion.identity, t)
                        .Select(p => new PhysBonePhotoRig.SamplePoint(
                            source.InverseTransformPoint(avatar.TransformPoint(p.location)), p.radius * scale)).ToArray()
                }).Where(c => c.points.Length > 0).ToList();
            if (chains.Count == 0) throw new InvalidOperationException("这个 Avatar 没有可受风的头发或衣服 PhysBone。");
            foreach (var chain in chains)
                chain.depth = chain.points.Min(p => p.location.z - p.radius);

            var rig = source.Find(Portrait);
            if (rig == null)
            {
                rig = PhysBonePhotoRig.Child(source, Portrait);
                Undo.RegisterCreatedObjectUndo(rig.gameObject, UndoName);
            }
            var oldPlanes = rig.Cast<Transform>().ToArray();
            var recipients = new Dictionary<Component, Component>();
            var kept = new HashSet<Transform>();
            var guides = new List<PhysBoneWindSettings.SceneGuide>();
            foreach (var group in chains.GroupBy(c => c.area))
            {
                float min = group.Min(c => c.depth), max = group.Max(c => c.depth);
                float width = Mathf.Max(0.025f, (max - min) / 3f);
                foreach (var band in group.GroupBy(c => Mathf.Min(2, Mathf.FloorToInt((c.depth - min) / width))))
                {
                    string name = group.Key + " " + (band.Key + 1);
                    var plane = rig.Find(name);
                    Component collider;
                    if (plane == null)
                    {
                        plane = PhysBonePhotoRig.Child(rig, name);
                        plane.localRotation = Quaternion.Euler(90f, 0f, 0f);
                        collider = PhysBonePhotoRig.AddPlaneCollider(plane.gameObject);
                        Undo.RegisterCreatedObjectUndo(plane.gameObject, UndoName);
                    }
                    else
                    {
                        collider = plane.GetComponent(PhysBoneWind.ColliderType);
                        if (collider == null)
                            collider = PhysBonePhotoRig.AddPlaneCollider(plane.gameObject, true);
                    }
                    kept.Add(plane);
                    var points = band.SelectMany(chain => chain.points).ToArray();
                    bool clothes = group.Key == PhysBoneWind.Area.Clothes;
                    // Trailing fabric sits in the wake of the windward layers.
                    float strength = clothes ? 1f - 0.32f * band.Key : 1f - 0.07f * band.Key;
                    float depth = PhysBonePhotoRig.BaseDepth(points, 0f, PhysBonePhotoRig.Trim(tuning, group.Key),
                        group.Key, clothes ? 0.010f : 0.035f);
                    float left = points.Min(p => p.location.x), right = points.Max(p => p.location.x);
                    float bottom = points.Min(p => p.location.y), top = points.Max(p => p.location.y);
                    guides.Add(new PhysBoneWindSettings.SceneGuide
                    {
                        path = Portrait + "/" + name,
                        center = new Vector3((left + right) * 0.5f, (bottom + top) * 0.5f, depth),
                        size = new Vector2(Mathf.Max(0.17f, right - left + 0.09f), Mathf.Max(0.14f, top - bottom + 0.06f)),
                        strength = strength,
                        clothes = clothes
                    });
                    foreach (var chain in band) recipients.Add(chain.bone, collider);
                }
            }
            var colliders = rig.GetComponentsInChildren(PhysBoneWind.ColliderType, true);
            var owned = new HashSet<Component>(colliders);
            foreach (var bone in SceneBones(source.gameObject))
            {
                recipients.TryGetValue(bone, out var target);
                UpdatePortraitLinks(bone, owned, target);
            }
            foreach (var plane in oldPlanes)
                if (!kept.Contains(plane)) Undo.DestroyObjectImmediate(plane.gameObject);
            return guides.ToArray();
        }

        static void UpdatePortraitLinks(Component bone, HashSet<Component> owned, Component target)
        {
            using var properties = new SerializedObject(bone);
            var list = properties.FindProperty("colliders");
            if (list == null) return;
            bool kept = false;
            for (int index = list.arraySize - 1; index >= 0; index--)
            {
                var entry = list.GetArrayElementAtIndex(index);
                if (!(entry.objectReferenceValue is Component linked) || !owned.Contains(linked)) continue;
                if (linked == target && !kept)
                {
                    kept = true;
                    continue;
                }
                entry.objectReferenceValue = null;
                list.DeleteArrayElementAtIndex(index);
            }
            if (!kept && target != null)
            {
                int index = list.arraySize;
                list.InsertArrayElementAtIndex(index);
                list.GetArrayElementAtIndex(index).objectReferenceValue = target;
            }
            properties.ApplyModifiedProperties();
        }

        static IEnumerable<Component> SceneBones(GameObject source)
        {
            var boneType = PhysBoneMerge.FindType(PhysBoneWind.BoneName);
            if (boneType != null)
                foreach (var root in source.scene.GetRootGameObjects())
                    foreach (var bone in root.GetComponentsInChildren(boneType, true))
                        yield return bone;
        }

        internal static GameObject PortraitSubject(GameObject source)
        {
            var rig = source != null ? source.transform.Find(Portrait) : null;
            if (rig == null || PhysBoneWind.ColliderType == null) return null;
            var colliders = rig.GetComponentsInChildren(PhysBoneWind.ColliderType, true);
            foreach (var bone in SceneBones(source))
            {
                if (!colliders.Any(c => PhysBoneWind.Linked(bone, c))) continue;
                var subject = PhysBoneMerge.AvatarDescriptor(bone.gameObject);
                if (subject != null) return subject.gameObject;
            }
            return null;
        }

        static void RemovePortrait(GameObject source)
        {
            var rig = source.transform.Find(Portrait);
            if (rig == null) return;
            var colliders = rig.GetComponentsInChildren(PhysBoneWind.ColliderType, true);
            foreach (var bone in SceneBones(source))
                foreach (var collider in colliders)
                    PhysBoneWind.Link(bone, collider, false, true);
            Undo.DestroyObjectImmediate(rig.gameObject);
        }

        static void ConfigureBank(Transform source, string path, Band profile, int columns)
        {
            var bank = source.Find(path);
            if (bank == null)
            {
                bank = PhysBonePhotoRig.Child(source, path);
                Undo.RegisterCreatedObjectUndo(bank.gameObject, UndoName);
            }
            while (bank.childCount > columns)
                Undo.DestroyObjectImmediate(bank.GetChild(bank.childCount - 1).gameObject);
            float radius = ColumnRadius(profile.width, columns);
            for (int i = 0; i < columns; i++)
            {
                Transform column;
                Component collider;
                if (i == bank.childCount)
                {
                    column = PhysBonePhotoRig.Child(bank, "Column " + (i + 1));
                    collider = column.gameObject.AddComponent(PhysBoneWind.ColliderType);
                    Undo.RegisterCreatedObjectUndo(column.gameObject, UndoName);
                }
                else
                {
                    column = bank.GetChild(i);
                    collider = column.GetComponent(PhysBoneWind.ColliderType);
                    if (collider == null) collider = Undo.AddComponent(column.gameObject, PhysBoneWind.ColliderType);
                }
                Undo.RecordObject(column, UndoName);
                column.localPosition = Vector3.right * ColumnOffset(radius, columns, i);
                using var properties = new SerializedObject(collider);
                PhysBoneWind.SetEnum(properties, "shapeType", "Capsule");
                var global = properties.FindProperty("globalCollision");
                if (global == null) throw new InvalidOperationException("场景风源需要支持 Global Collision 的 VRChat SDK。");
                if (global.propertyType == SerializedPropertyType.Boolean) global.boolValue = true;
                else PhysBoneWind.SetEnum(global, "True");
                properties.FindProperty("insideBounds").boolValue = false;
                properties.FindProperty("radius").floatValue = radius;
                // Place both rounded caps outside the vertical working area.
                properties.FindProperty("height").floatValue = profile.height + radius * 2f;
                properties.ApplyModifiedProperties();
            }
        }

        internal static void Remove(GameObject source)
        {
            var scene = source.scene;
            Undo.IncrementCurrentGroup();
            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(UndoName);
            RemovePortrait(source);
            Undo.DestroyObjectImmediate(source);
            if (scene.IsValid()) EditorSceneManager.MarkSceneDirty(scene);
            Undo.CollapseUndoOperations(group);
        }
    }
}
