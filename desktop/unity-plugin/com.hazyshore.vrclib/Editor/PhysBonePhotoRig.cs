using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using Area = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Area;
using Tuning = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings.Tuning;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PhysBonePhotoRig
    {
        internal const int ParameterBits = 21;
        internal const int Schema = 4;
        internal static bool UsesPhotoHierarchy(int schema) => schema == 1 || schema == 3 || schema == Schema;
        internal const string Placement = "Placement";
        internal const string Bearing = Placement + "/Bearing";
        internal const string Marker = Bearing + "/Guide";
        const string ConstraintName = "VRC.SDK3.Dynamics.Constraint.Components.VRCParentConstraint";
        const string ContactNamespace = "VRC.SDK3.Dynamics.Contact.Components.";
        const string ReceiverName = ContactNamespace + "VRCContactReceiver";
        const string SenderName = ContactNamespace + "VRCContactSender";
        internal static readonly Area[] Areas = { Area.Hair, Area.Clothes };
        static readonly string[] ControlNames = { "开风", "风力", "从背后吹", "阵风", "固定到地图", "显示风向箭头", "风向" };
        static readonly string[] ParameterNames = { "On", "Power", "Back", "Gust", "Fixed", "Guide", "Near", "Angle" };
        internal static Quaternion Front => Quaternion.Euler(0f, 180f, 0f);

        internal readonly struct SamplePoint
        {
            public readonly Vector3 location;
            public readonly float radius;

            public SamplePoint(Vector3 location, float radius)
            {
                this.location = location;
                this.radius = radius;
            }
        }

        internal static string Zone(Area area) => Bearing + "/" + area;
        internal static string Plane(Area area) => Zone(area) + "/Airflow";
        internal static string Param(string prefix, int index) => prefix + "/" + ParameterNames[index];
        static bool IsFloat(int index) => index == 1 || index == 7;
        static float DefaultValue(int index) => index == 1 ? 0.65f : index == 7 ? 0.5f : 0f;

        internal static string MissingDependency()
        {
            var message = PhysBoneWind.DependencyError(true);
            if (message != null) return message;
            return new[] { ConstraintName, SenderName, ReceiverName }.Any(n => PhysBoneMerge.FindType(n) == null)
                ? "此版本的 Avatars SDK 缺少 VRChat Constraint 或 Contact。" : null;
        }

        internal static Transform Child(Transform parent, string name)
        {
            var result = new GameObject(name).transform;
            result.SetParent(parent, false);
            return result;
        }

        internal static Transform CreateStructure(GameObject source)
        {
            var placement = Child(source.transform, Placement);
            var bearing = Child(placement, "Bearing");
            foreach (var area in Areas)
            {
                var zone = Child(bearing, area.ToString());
                var plane = Child(zone, "Airflow");
                plane.localRotation = Quaternion.Euler(90f, 0f, 0f);
                AddPlaneCollider(plane.gameObject);
            }
            return placement;
        }

        internal static Component AddPlaneCollider(GameObject plane, bool undo = false)
        {
            var component = undo ? Undo.AddComponent(plane, PhysBoneWind.ColliderType) : plane.AddComponent(PhysBoneWind.ColliderType);
            using var properties = new SerializedObject(component);
            PhysBoneWind.SetEnum(properties, "shapeType", "Plane");
            var global = properties.FindProperty("globalCollision");
            if (global != null && global.propertyType == SerializedPropertyType.Boolean) global.boolValue = false;
            else if (global != null) PhysBoneWind.SetEnum(global, "False");
            properties.FindProperty("insideBounds").boolValue = false;
            if (undo) properties.ApplyModifiedProperties();
            else properties.ApplyModifiedPropertiesWithoutUndo();
            return component;
        }

        internal static Dictionary<Area, SamplePoint[]> Sample(GameObject avatar, Vector3 point, Quaternion rotation,
            IEnumerable<PhysBoneWind.Target> targets, IReadOnlyDictionary<Component, Area> assignment)
        {
            var inverse = Quaternion.Inverse(rotation);
            return Areas.ToDictionary(area => area, area =>
            {
                var matching = targets.Where(t => t.usable &&
                    assignment.TryGetValue(t.bone, out var group) && group == area).ToArray();
                var active = matching.Where(t => t.bone.gameObject.activeInHierarchy).ToArray();
                return (active.Length > 0 ? active : matching).SelectMany(t => SampleChain(avatar, point, inverse, t)).ToArray();
            });
        }

        internal static IEnumerable<SamplePoint> SampleChain(GameObject avatar, Vector3 point, Quaternion inverse,
            PhysBoneWind.Target target)
        {
            using var data = new SerializedObject(target.bone);
            var radius = data.FindProperty("radius").floatValue;
            var curve = data.FindProperty("radiusCurve")?.animationCurveValue;
            float scale = Mathf.Abs(target.root.lossyScale.x / Mathf.Max(0.0001f, Mathf.Abs(avatar.transform.lossyScale.x)));
            var segments = target.segments;
            int maxDepth = 1;
            var depths = new Dictionary<Transform, int> { [target.root] = 0 };
            foreach (var segment in segments.Skip(1))
            {
                int depth = depths[segment.parent] + 1;
                depths.Add(segment, depth);
                maxDepth = Mathf.Max(maxDepth, depth);
            }
            foreach (var segment in segments.Skip(1))
            {
                float multiplier = curve != null && curve.length > 0 ? Mathf.Max(0f, curve.Evaluate((float)depths[segment] / maxDepth)) : 1f;
                yield return new SamplePoint(inverse * (avatar.transform.InverseTransformPoint(segment.position) - point),
                    Mathf.Max(0f, radius) * multiplier * scale);
            }
            if (segments.Count == 1)
            {
                var endpoint = data.FindProperty("endpointPosition");
                if (endpoint != null && endpoint.vector3Value.sqrMagnitude > 0f)
                    yield return new SamplePoint(inverse *
                        (avatar.transform.InverseTransformPoint(target.root.TransformPoint(endpoint.vector3Value)) - point),
                        radius * scale);
            }
        }

        internal static float BaseDepth(SamplePoint[] points, float angle, float trim, Area area, float? overlap = null)
        {
            if (points.Length == 0) return -0.25f;
            var forward = Quaternion.Euler(0f, angle, 0f) * Vector3.forward;
            var depths = points.Select(p => Vector3.Dot(p.location, forward) - p.radius).OrderBy(z => z).ToArray();
            // Reach more than the single most exposed joint, within a fixed overlap limit.
            float contact = Approach(depths, overlap ?? (area == Area.Clothes ? 0.028f : 0.045f));
            return contact - 0.002f + Mathf.Clamp(trim, -0.02f, 0.008f);
        }

        internal static float Approach(float[] ascendingDepths, float limit) =>
            Mathf.Min(ascendingDepths[(ascendingDepths.Length - 1) / 5], ascendingDepths[0] + limit);

        internal static float Trim(Tuning tuning, Area area) => area == Area.Hair ? tuning.hairTrim : tuning.clothesTrim;

        internal static float Park(Tuning tuning, Dictionary<Area, SamplePoint[]> samples) =>
            -Mathf.Max(2f, tuning.range + samples.Values.SelectMany(p => p).Select(p => p.location.magnitude).DefaultIfEmpty().Max() + 1f);

        internal static PhysBoneWind.Installation Apply(Component avatar, Vector3 position,
            Tuning tuning, Dictionary<Component, Area> assignment)
        {
            var rotation = Front;
            var error = MissingDependency();
            if (error != null) throw new InvalidOperationException(error);
            var targets = PhysBoneWind.Scan(avatar);
            if (!targets.Any(t => t.usable && assignment.TryGetValue(t.bone, out var area) && area != Area.Off))
                throw new InvalidOperationException("请至少指定一条带碰撞半径的头发或衣服 PhysBone。");
            var old = PhysBoneWind.Find(avatar);
            bool isCurrent = old?.settings.schema == Schema;
            PhysBoneWind.CheckAvatarParameterBudget(avatar, old, tuning.syncAvatarParameters ? ParameterBits : 0);

            Undo.IncrementCurrentGroup();
            int undo = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(PhysBoneWind.Title);
            string createdPath = null;
            try
            {
                var source = old?.source;
                var owner = source != null ? GlobalObjectId.GetGlobalObjectIdSlow(source).ToString() : "";
                bool reuse = isCurrent && old.settings.owner == owner && Areas.All(a => source.transform.Find(Plane(a)) != null) &&
                    !Resources.FindObjectsOfTypeAll(PhysBoneMerge.FindType(PhysBoneWind.MaMerge)).OfType<Component>()
                        .Any(c => c.gameObject != source && References(c, old.controller));
                if (!reuse)
                {
                    if (old != null) PhysBoneWind.Detach(avatar, old);
                    source = new GameObject(GameObjectUtility.GetUniqueNameForSibling(avatar.transform, "VrcLib Photo Wind"));
                    source.transform.SetParent(avatar.transform, false);
                    source.transform.SetLocalPositionAndRotation(position, rotation);
                    CreateStructure(source);
                    Undo.RegisterCreatedObjectUndo(source, PhysBoneWind.Title);

                    PhysBoneWind.EnsureFolder("Assets", "VrcLibrary");
                    PhysBoneWind.EnsureFolder("Assets/VrcLibrary", "PhysBoneWind");
                    createdPath = AssetDatabase.GenerateUniqueAssetPath(PhysBoneWind.AssetFolder + "/PhotoWind.controller");
                    owner = GlobalObjectId.GetGlobalObjectIdSlow(source).ToString();
                    old = CreateController(source, createdPath, owner);
                }

                Undo.RecordObject(source.transform, PhysBoneWind.Title);
                source.transform.SetLocalPositionAndRotation(position, rotation);
                PrefabUtility.RecordPrefabInstancePropertyModifications(source.transform);
                var samples = Sample(avatar.gameObject, position, rotation, targets, assignment);
                float parked = Park(tuning, samples);
                foreach (var area in Areas)
                {
                    var zone = source.transform.Find(Zone(area));
                    var plane = source.transform.Find(Plane(area));
                    var collider = plane.GetComponent(PhysBoneWind.ColliderType);
                    Undo.RecordObjects(new UnityEngine.Object[] { zone, plane }, PhysBoneWind.Title);
                    zone.localPosition = Vector3.forward * BaseDepth(samples[area], 0f, Trim(tuning, area), area);
                    plane.localPosition = Vector3.forward * parked;
                    foreach (var target in targets)
                        PhysBoneWind.Link(target.bone, collider, target.usable &&
                            assignment.TryGetValue(target.bone, out var picked) && picked == area, true);
                }
                SetRange(source, tuning);
                PhysBoneWind.SetAvatarParameterSync(source, old.settings, tuning.syncAvatarParameters);
                UpdateClips(old.settings, tuning, samples, parked);
                EditorSceneManager.MarkSceneDirty(source.scene);
                Undo.FlushUndoRecordObjects();
                AssetDatabase.SaveAssets();
                Undo.CollapseUndoOperations(undo);
                return old;
            }
            catch
            {
                Undo.RevertAllDownToGroup(undo);
                if (createdPath != null) AssetDatabase.DeleteAsset(createdPath);
                throw;
            }
        }

        static bool References(Component component, AnimatorController controller)
        {
            using var properties = new SerializedObject(component);
            return properties.FindProperty("animator")?.objectReferenceValue == controller;
        }

        static PhysBoneWind.Installation CreateController(GameObject source, string path, string owner)
        {
            var controller = AnimatorController.CreateAnimatorControllerAtPath(path);
            var settings = ScriptableObject.CreateInstance<PhysBoneWindSettings>();
            settings.name = "Photo Wind Settings";
            settings.schema = Schema;
            settings.owner = owner;
            settings.parameter = "VrcLib/PhotoWind/" + Guid.NewGuid().ToString("N").Substring(0, 10);
            AssetDatabase.AddObjectToAsset(settings, controller);
            settings.clips = new[] { "Off", "Steady Zero", "Steady Full", "Gust Zero", "Gust Full",
                "Front", "Follow", "Fixed", "Guide Hidden", "Guide Shown", "Back" }
                .Select(name => NewClip(controller, name)).ToArray();
            string[] parameters = ParameterNames.Select((_, i) => Param(settings.parameter, i)).ToArray();
            for (int i = 0; i < parameters.Length; i++)
                controller.AddParameter(new AnimatorControllerParameter
                {
                    name = parameters[i],
                    type = IsFloat(i) ? AnimatorControllerParameterType.Float : AnimatorControllerParameterType.Bool,
                    defaultFloat = DefaultValue(i)
                });
            AddWindLayer(controller, settings.clips, parameters);
            AddToggleLayer(controller, "Photo Wind Direction", parameters[2], settings.clips[5], settings.clips[10], parameters[7]);
            AddToggleLayer(controller, "Photo Wind Placement", parameters[4], settings.clips[6], settings.clips[7]);
            AddToggleLayer(controller, "Photo Wind Guide", parameters[5], settings.clips[8], settings.clips[9]);

            AddPlacementConstraint(source);
            AddContacts(source, parameters[6]);
            AddMarker(source, controller);
            settings.menu = CreateMenu(controller, parameters);
            using (var merge = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaMerge))))
            {
                merge.FindProperty("animator").objectReferenceValue = controller;
                PhysBoneWind.SetEnum(merge, "layerType", "FX");
                PhysBoneWind.SetEnum(merge, "pathMode", "Relative");
                merge.FindProperty("matchAvatarWriteDefaults").boolValue = false;
                merge.ApplyModifiedProperties();
            }
            using (var installer = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaMenu))))
            {
                installer.FindProperty("menuToAppend").objectReferenceValue = settings.menu;
                installer.ApplyModifiedProperties();
            }
            AddParameters(source, parameters);
            return new PhysBoneWind.Installation { source = source, controller = controller, settings = settings,
                colliders = source.GetComponentsInChildren(PhysBoneWind.ColliderType, true) };
        }

        internal static void AddPlacementConstraint(GameObject source)
        {
            var placement = source.transform.Find(Placement);
            using var constraint = new SerializedObject(Undo.AddComponent(placement.gameObject, PhysBoneMerge.FindType(ConstraintName)));
            constraint.FindProperty("IsActive").boolValue = true;
            constraint.FindProperty("Locked").boolValue = true;
            constraint.FindProperty("GlobalWeight").floatValue = 1f;
            foreach (string axis in new[] { "PositionX", "PositionY", "PositionZ", "RotationX", "RotationY", "RotationZ" })
                constraint.FindProperty("Affects" + axis).boolValue = true;
            var sources = constraint.FindProperty("Sources");
            sources.FindPropertyRelative("totalLength").intValue = 1;
            var first = sources.FindPropertyRelative("source0");
            first.FindPropertyRelative("SourceTransform").objectReferenceValue = source.transform;
            first.FindPropertyRelative("Weight").floatValue = 1f;
            constraint.ApplyModifiedProperties();
        }

        static void AddContacts(GameObject source, string parameter)
        {
            string tag = parameter + "/Range";
            var placement = source.transform.Find(Placement);
            using (var sender = new SerializedObject(Undo.AddComponent(placement.gameObject, PhysBoneMerge.FindType(SenderName))))
            {
                ConfigureTag(sender, tag);
                sender.ApplyModifiedProperties();
            }
            using var receiver = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(ReceiverName)));
            ConfigureTag(receiver, tag);
            receiver.FindProperty("radius").floatValue = 0.03f;
            receiver.FindProperty("allowSelf").boolValue = true;
            receiver.FindProperty("allowOthers").boolValue = false;
            receiver.FindProperty("parameter").stringValue = parameter;
            PhysBoneWind.SetEnum(receiver, "receiverType", "Constant");
            receiver.ApplyModifiedProperties();
        }

        internal static void ConfigureTag(SerializedObject contact, string tag)
        {
            PhysBoneWind.SetEnum(contact, "shapeType", "Sphere");
            contact.FindProperty("localOnly").boolValue = false;
            var tags = contact.FindProperty("collisionTags");
            tags.arraySize = 1;
            tags.GetArrayElementAtIndex(0).stringValue = tag;
        }

        static void SetRange(GameObject source, Tuning tuning)
        {
            var sender = source.transform.Find(Placement).GetComponent(PhysBoneMerge.FindType(SenderName));
            using var properties = new SerializedObject(sender);
            properties.FindProperty("radius").floatValue = tuning.range;
            properties.ApplyModifiedProperties();
        }

        internal static void AddMarker(GameObject source, AnimatorController controller)
        {
            var transform = Child(source.transform.Find(Bearing), "Guide");
            var mesh = new Mesh { name = "Wind Direction Arrow" };
            mesh.vertices = new[]
            {
                new Vector3(-0.025f, 0f, -0.12f), new Vector3(0.025f, 0f, -0.12f), new Vector3(-0.025f, 0f, 0.12f),
                new Vector3(0.025f, 0f, 0.12f), new Vector3(-0.10f, 0f, 0.12f), new Vector3(0.10f, 0f, 0.12f),
                new Vector3(0f, 0f, 0.34f)
            };
            mesh.triangles = new[] { 0, 2, 1, 1, 2, 3, 4, 6, 5, 0, 1, 2, 1, 3, 2, 4, 5, 6 };
            mesh.RecalculateNormals();
            mesh.RecalculateBounds();
            AssetDatabase.AddObjectToAsset(mesh, controller);
            Undo.RegisterCreatedObjectUndo(transform.gameObject, PhysBoneWind.Title);
            Undo.AddComponent<MeshFilter>(transform.gameObject).sharedMesh = mesh;
            var renderer = Undo.AddComponent<MeshRenderer>(transform.gameObject);
            renderer.sharedMaterial = AssetDatabase.GetBuiltinExtraResource<Material>("Default-Material.mat");
            renderer.shadowCastingMode = UnityEngine.Rendering.ShadowCastingMode.Off;
            renderer.receiveShadows = false;
            transform.gameObject.SetActive(false);
        }

        internal static AnimationClip NewClip(AnimatorController controller, string name)
        {
            var clip = new AnimationClip { name = name, frameRate = 60 };
            AssetDatabase.AddObjectToAsset(clip, controller);
            return clip;
        }

        internal static void Bind(AnimationClip clip, string path, Type type, string property, AnimationCurve curve) =>
            AnimationUtility.SetEditorCurve(clip, EditorCurveBinding.FloatCurve(path, type, property), curve);

        internal static void SetLoop(AnimationClip clip, bool loop)
        {
            var clipSettings = AnimationUtility.GetAnimationClipSettings(clip);
            clipSettings.loopTime = loop;
            AnimationUtility.SetAnimationClipSettings(clip, clipSettings);
            EditorUtility.SetDirty(clip);
        }

        static void UpdateClips(PhysBoneWindSettings settings, Tuning tuning, Dictionary<Area, SamplePoint[]> samples, float parked)
        {
            Undo.RegisterCompleteObjectUndo(settings, PhysBoneWind.Title);
            Undo.RegisterCompleteObjectUndo(settings.clips, PhysBoneWind.Title);
            var clips = settings.clips;
            settings.tuning = tuning.Copy();
            for (int i = 0; i < 5; i++)
            {
                foreach (var area in Areas)
                    Bind(clips[i], Plane(area), typeof(Transform), "m_LocalPosition.z", i == 0
                        ? AnimationCurve.Constant(0f, 1f, parked)
                        : PhysBoneWindSettings.PhotoAirflow(tuning, i % 2 == 0 ? 1f : 0f, i >= 3, area));
                SetLoop(clips[i], i != 0);
            }

            for (int direction = 0; direction < 2; direction++)
            {
                var clip = clips[direction == 0 ? 5 : 10];
                float center = direction * 180f;
                float range = Mathf.Clamp(tuning.directionRange, 0f, 180f);
                Bind(clip, Bearing, typeof(Transform), "localEulerAnglesRaw.y",
                    AnimationCurve.Linear(0f, center - range, 1f, center + range));
                foreach (var area in Areas)
                {
                    var keys = Enumerable.Range(0, 25).Select(i =>
                    {
                        float time = i / 24f;
                        float angle = center + Mathf.Lerp(-range, range, time);
                        return new Keyframe(time, BaseDepth(samples[area], angle, Trim(tuning, area), area));
                    }).ToArray();
                    var curve = new AnimationCurve(keys);
                    for (int i = 0; i < keys.Length; i++)
                    {
                        AnimationUtility.SetKeyLeftTangentMode(curve, i, AnimationUtility.TangentMode.Linear);
                        AnimationUtility.SetKeyRightTangentMode(curve, i, AnimationUtility.TangentMode.Linear);
                    }
                    Bind(clip, Zone(area), typeof(Transform), "m_LocalPosition.z", curve);
                }
                SetLoop(clip, false);
            }
            var constraint = PhysBoneMerge.FindType(ConstraintName);
            for (int i = 0; i < 2; i++)
            {
                Bind(clips[6 + i], Placement, constraint, "FreezeToWorld", AnimationCurve.Constant(0f, 1f, i));
                Bind(clips[8 + i], Marker, typeof(GameObject), "m_IsActive", AnimationCurve.Constant(0f, 1f, i));
                EditorUtility.SetDirty(clips[6 + i]);
                EditorUtility.SetDirty(clips[8 + i]);
            }
            EditorUtility.SetDirty(settings);
        }

        internal static AnimatorStateMachine AddLayer(AnimatorController controller, string name)
        {
            controller.AddLayer(name);
            var layers = controller.layers;
            layers[layers.Length - 1].defaultWeight = 1f;
            controller.layers = layers;
            return layers[layers.Length - 1].stateMachine;
        }

        internal static void AddToggleLayer(AnimatorController controller, string name, string parameter, AnimationClip off,
            AnimationClip on, string timeParameter = null)
        {
            var machine = AddLayer(controller, name);
            var disabled = machine.AddState(off.name);
            var enabled = machine.AddState(on.name);
            disabled.motion = off;
            enabled.motion = on;
            machine.defaultState = disabled;
            disabled.writeDefaultValues = enabled.writeDefaultValues = false;
            if (timeParameter != null)
            {
                disabled.timeParameter = enabled.timeParameter = timeParameter;
                disabled.timeParameterActive = enabled.timeParameterActive = true;
            }
            Transition(machine, enabled, 0f).AddCondition(AnimatorConditionMode.If, 0f, parameter);
            Transition(machine, disabled, 0f).AddCondition(AnimatorConditionMode.IfNot, 0f, parameter);
        }

        static void AddWindLayer(AnimatorController controller, AnimationClip[] clips, string[] p)
        {
            var layers = controller.layers;
            layers[0].name = "Photo Wind";
            controller.layers = layers;
            var machine = layers[0].stateMachine;
            var off = machine.AddState("Off");
            off.motion = clips[0];
            off.writeDefaultValues = false;
            machine.defaultState = off;
            var outOfRange = Transition(machine, off, 0.35f);
            outOfRange.AddCondition(AnimatorConditionMode.If, 0f, p[4]);
            outOfRange.AddCondition(AnimatorConditionMode.IfNot, 0f, p[6]);
            Transition(machine, off, 0.35f).AddCondition(AnimatorConditionMode.IfNot, 0f, p[0]);
            Transition(machine, off, 0.35f).AddCondition(AnimatorConditionMode.Less, 0.005f, p[1]);
            for (int index = 0; index < 2; index++)
            {
                bool gust = index == 1;
                var state = machine.AddState(gust ? "Gust" : "Steady");
                state.writeDefaultValues = false;
                var tree = new BlendTree { name = state.name, blendType = BlendTreeType.Simple1D,
                    blendParameter = p[1], useAutomaticThresholds = false };
                tree.AddChild(clips[1 + index * 2], 0f);
                tree.AddChild(clips[2 + index * 2], 1f);
                AssetDatabase.AddObjectToAsset(tree, controller);
                state.motion = tree;
                for (int fix = 0; fix < 2; fix++)
                {
                    var transition = Transition(machine, state, 0.35f);
                    transition.AddCondition(AnimatorConditionMode.If, 0f, p[0]);
                    transition.AddCondition(AnimatorConditionMode.Greater, 0.005f, p[1]);
                    transition.AddCondition(gust ? AnimatorConditionMode.If : AnimatorConditionMode.IfNot, 0f, p[3]);
                    transition.AddCondition(fix == 1 ? AnimatorConditionMode.If : AnimatorConditionMode.IfNot, 0f, p[4]);
                    if (fix == 1) transition.AddCondition(AnimatorConditionMode.If, 0f, p[6]);
                }
            }
        }

        internal static AnimatorStateTransition Transition(AnimatorStateMachine machine, AnimatorState target, float duration)
        {
            var transition = machine.AddAnyStateTransition(target);
            transition.canTransitionToSelf = false;
            transition.hasFixedDuration = true;
            transition.duration = duration;
            transition.interruptionSource = TransitionInterruptionSource.SourceThenDestination;
            return transition;
        }

        static void AddParameters(GameObject source, string[] parameters)
        {
            using var data = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaParameters)));
            var entries = data.FindProperty("parameters");
            entries.arraySize = parameters.Length;
            for (int i = 0; i < parameters.Length; i++)
            {
                var entry = entries.GetArrayElementAtIndex(i);
                entry.FindPropertyRelative("nameOrPrefix").stringValue = parameters[i];
                entry.FindPropertyRelative("internalParameter").boolValue = true;
                entry.FindPropertyRelative("saved").boolValue = false;
                entry.FindPropertyRelative("hasExplicitDefaultValue").boolValue = true;
                entry.FindPropertyRelative("defaultValue").floatValue = DefaultValue(i);
                PhysBoneWind.SetEnum(entry.FindPropertyRelative("syncType"), i == 6 ? "NotSynced" :
                    IsFloat(i) ? "Float" : "Bool");
            }
            data.ApplyModifiedProperties();
        }

        static ScriptableObject CreateMenu(AnimatorController controller, string[] parameters)
        {
            var type = PhysBoneMerge.FindType(PhysBoneWind.MenuTypeName);
            var top = ScriptableObject.CreateInstance(type);
            top.name = "拍照风源入口";
            var menu = ScriptableObject.CreateInstance(type);
            menu.name = "拍照风源";
            AssetDatabase.AddObjectToAsset(top, controller);
            AssetDatabase.AddObjectToAsset(menu, controller);
            using (var properties = new SerializedObject(top))
            {
                var list = properties.FindProperty("controls");
                list.arraySize = 1;
                var item = list.GetArrayElementAtIndex(0);
                item.FindPropertyRelative("name").stringValue = menu.name;
                PhysBoneWind.SetEnum(item.FindPropertyRelative("type"), "SubMenu");
                item.FindPropertyRelative("subMenu").objectReferenceValue = menu;
                properties.ApplyModifiedPropertiesWithoutUndo();
            }
            using (var properties = new SerializedObject(menu))
            {
                var list = properties.FindProperty("controls");
                list.arraySize = ControlNames.Length;
                for (int i = 0; i < list.arraySize; i++)
                {
                    var item = list.GetArrayElementAtIndex(i);
                    item.FindPropertyRelative("name").stringValue = ControlNames[i];
                    int parameterIndex = i == 6 ? 7 : i;
                    bool radial = IsFloat(parameterIndex);
                    PhysBoneWind.SetEnum(item.FindPropertyRelative("type"), radial ? "RadialPuppet" : "Toggle");
                    if (radial)
                    {
                        var sub = item.FindPropertyRelative("subParameters");
                        sub.arraySize = 1;
                        sub.GetArrayElementAtIndex(0).FindPropertyRelative("name").stringValue = parameters[parameterIndex];
                    }
                    else
                    {
                        item.FindPropertyRelative("parameter").FindPropertyRelative("name").stringValue = parameters[parameterIndex];
                        item.FindPropertyRelative("value").floatValue = 1f;
                    }
                }
                properties.ApplyModifiedPropertiesWithoutUndo();
            }
            return top;
        }
    }
}
