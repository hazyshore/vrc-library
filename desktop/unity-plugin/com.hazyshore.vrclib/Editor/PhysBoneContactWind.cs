using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using Area = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Area;
using Phase = Hazyshore.VrcLibrary.Editor.PhysBoneWindMotion.Phase;
using Tuning = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings.Tuning;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PhysBoneContactWind
    {
        internal const int Schema = 5;
        internal const int ParameterBits = 20;
        const string ContactSpace = "VRC.SDK3.Dynamics.Contact.Components.";
        const string ReceiverName = ContactSpace + "VRCContactReceiver";
        const string SenderName = ContactSpace + "VRCContactSender";
        const string UndoName = "安装接触感应自然风";
        const float SourceOffset = 0.50f;
        const float FullPowerStrength = 1.65f;
        const float DefaultPower = 0.52f;
        static readonly string[] Controls = { "开风", "风力", "风向", "从背后吹", "固定到地图", "显示风向箭头" };
        static readonly string[] Names = { "On", "Power", "Angle", "Back", "Fixed", "Guide", "Range" };
        static readonly Vector2[] Compass = { Vector2.up, Vector2.right, Vector2.down, Vector2.left };

        internal static string DependencyError()
        {
            var error = PhysBonePhotoRig.MissingDependency();
            if (error != null) return error;
            return PhysBoneMerge.FindType(ReceiverName)?.GetField("advancedParameters") == null
                ? "接触感应自然风需要支持高级 Contact 参数的 VRChat SDK 3.10.6 或以上。" : null;
        }

        static bool IsFloat(int index) => index == 1 || index == 2 || index == 6;
        static float Default(int index) => index == 1 ? DefaultPower : index == 2 ? 0.5f : 0f;

        internal static void Apply(Component avatar, Vector3 position, Tuning tuning, Dictionary<Component, Area> assignment)
        {
            string error = DependencyError();
            if (error != null) throw new InvalidOperationException(error);
            if (avatar == null || EditorUtility.IsPersistent(avatar) || !avatar.gameObject.scene.isLoaded)
                throw new InvalidOperationException("请选择场景中的 Avatar。");
            var installed = PhysBoneWind.Find(avatar);
            PhysBoneWind.CheckAvatarParameterBudget(avatar, installed, tuning.syncAvatarParameters ? ParameterBits : 0);

            Undo.IncrementCurrentGroup();
            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(UndoName);
            string path = null;
            try
            {
                if (installed != null) PhysBoneWind.Detach(avatar, installed);
                var joints = PhysBoneWindMotion.Capture(avatar, assignment);
                if (joints.Count == 0) throw new InvalidOperationException("所选发束或衣摆没有可添加自然风的骨骼。");

                var source = PhysBonePhotoRig.Child(avatar.transform,
                    GameObjectUtility.GetUniqueNameForSibling(avatar.transform, "VrcLib Natural Wind"));
                source.SetLocalPositionAndRotation(position, PhysBonePhotoRig.Front);
                var placement = PhysBonePhotoRig.Child(source, PhysBonePhotoRig.Placement);
                PhysBonePhotoRig.Child(placement, "Bearing");
                Undo.RegisterCreatedObjectUndo(source.gameObject, UndoName);

                PhysBoneWind.EnsureFolder("Assets", "VrcLibrary");
                PhysBoneWind.EnsureFolder("Assets/VrcLibrary", "PhysBoneWind");
                path = AssetDatabase.GenerateUniqueAssetPath(PhysBoneWind.AssetFolder + "/AvatarNaturalWind.controller");
                var controller = AnimatorController.CreateAnimatorControllerAtPath(path);
                var settings = ScriptableObject.CreateInstance<PhysBoneWindSettings>();
                settings.name = "Natural Avatar Wind Settings";
                settings.schema = Schema;
                settings.owner = GlobalObjectId.GetGlobalObjectIdSlow(source.gameObject).ToString();
                settings.parameter = "VrcLib/NaturalWind/" + Guid.NewGuid().ToString("N").Substring(0, 10);
                settings.tuning = tuning.Copy();
                settings.animatedBones = RememberFlags(avatar, assignment);
                AssetDatabase.AddObjectToAsset(settings, controller);
                foreach (var bone in assignment.Keys) PhysBoneWindMotion.SetAnimated(bone, true, true);

                var parameters = Names.Select(name => settings.parameter + "/" + name).ToArray();
                for (int i = 0; i < parameters.Length; i++)
                    controller.AddParameter(new AnimatorControllerParameter
                    {
                        name = parameters[i],
                        type = IsFloat(i) ? AnimatorControllerParameterType.Float : AnimatorControllerParameterType.Bool,
                        defaultFloat = Default(i)
                    });
                var coordinates = new[] { parameters[6] + "_SenderLocalPositionX", parameters[6] + "_SenderLocalPositionZ" };
                foreach (var coordinate in coordinates) controller.AddParameter(coordinate, AnimatorControllerParameterType.Float);
                controller.AddParameter(parameters[6] + "_SenderLocalPositionY", AnimatorControllerParameterType.Float);
                controller.layers[0].stateMachine.AddState("Natural Wind Controls").writeDefaultValues = false;

                PhysBonePhotoRig.AddPlacementConstraint(source.gameObject);
                ConfigureContacts(source, parameters[6], tuning.range);
                PhysBonePhotoRig.AddMarker(source.gameObject, controller);
                AddControlLayers(controller, avatar.transform, source, tuning, parameters);
                AddMotionLayer(controller, avatar.transform, joints, tuning, parameters, coordinates);
                settings.menu = CreateMenu(controller, parameters);
                AddModularAvatar(source.gameObject, controller, settings.menu, parameters);
                PhysBoneWind.SetAvatarParameterSync(source.gameObject, settings, tuning.syncAvatarParameters);
                EditorUtility.SetDirty(settings);
                EditorSceneManager.MarkSceneDirty(source.gameObject.scene);
                Undo.FlushUndoRecordObjects();
                AssetDatabase.SaveAssets();
                Undo.CollapseUndoOperations(group);
            }
            catch
            {
                Undo.RevertAllDownToGroup(group);
                if (path != null) AssetDatabase.DeleteAsset(path);
                throw;
            }
        }

        static PhysBoneWindSettings.AnimatedBone[] RememberFlags(Component avatar, Dictionary<Component, Area> assignment)
        {
            var type = PhysBoneMerge.FindType(PhysBoneWind.BoneName);
            return assignment.Select(pair =>
            {
                using var properties = new SerializedObject(pair.Key);
                return new PhysBoneWindSettings.AnimatedBone
                {
                    path = AnimationUtility.CalculateTransformPath(pair.Key.transform, avatar.transform),
                    slot = Array.IndexOf(pair.Key.GetComponents(type), pair.Key),
                    area = pair.Value,
                    originallyAnimated = properties.FindProperty("isAnimated")?.boolValue == true
                };
            }).ToArray();
        }

        internal static IEnumerable<(Component bone, Area area)> ReadAssignments(Component avatar, PhysBoneWindSettings settings)
        {
            if (settings.schema != Schema || settings.animatedBones == null) yield break;
            foreach (var entry in settings.animatedBones)
            {
                var bone = GetBone(avatar, entry);
                if (bone != null) yield return (bone, entry.area);
            }
        }

        internal static void RestoreOriginalFlags(Component avatar, PhysBoneWindSettings settings)
        {
            if (settings.schema != Schema || settings.animatedBones == null) return;
            foreach (var entry in settings.animatedBones)
                if (!entry.originallyAnimated) PhysBoneWindMotion.SetAnimated(GetBone(avatar, entry), false, true);
        }

        static Component GetBone(Component avatar, PhysBoneWindSettings.AnimatedBone entry)
        {
            var type = PhysBoneMerge.FindType(PhysBoneWind.BoneName);
            var target = string.IsNullOrEmpty(entry.path) ? avatar.transform : avatar.transform.Find(entry.path);
            if (type == null || target == null) return null;
            var components = target.GetComponents(type);
            return entry.slot >= 0 && entry.slot < components.Length ? components[entry.slot] : null;
        }

        static void ConfigureContacts(Transform source, string parameter, float range)
        {
            var origin = PhysBonePhotoRig.Child(source.Find(PhysBonePhotoRig.Bearing), "Wind Origin");
            origin.localPosition = Vector3.back * SourceOffset;
            Undo.RegisterCreatedObjectUndo(origin.gameObject, UndoName);
            using (var sender = new SerializedObject(Undo.AddComponent(origin.gameObject, PhysBoneMerge.FindType(SenderName))))
            {
                PhysBonePhotoRig.ConfigureTag(sender, parameter);
                sender.FindProperty("radius").floatValue = 0.025f;
                sender.ApplyModifiedProperties();
            }

            var probe = PhysBonePhotoRig.Child(source, "Wind Receiver");
            probe.localRotation = Quaternion.Inverse(PhysBonePhotoRig.Front);
            Undo.RegisterCreatedObjectUndo(probe.gameObject, UndoName);
            using var receiver = new SerializedObject(Undo.AddComponent(probe.gameObject, PhysBoneMerge.FindType(ReceiverName)));
            PhysBonePhotoRig.ConfigureTag(receiver, parameter);
            receiver.FindProperty("allowSelf").boolValue = true;
            receiver.FindProperty("allowOthers").boolValue = false;
            receiver.FindProperty("radius").floatValue = Mathf.Max(0.7f, range);
            receiver.FindProperty("parameter").stringValue = parameter;
            PhysBoneWind.SetEnum(receiver, "receiverType", "Proximity");
            var advanced = receiver.FindProperty("advancedParameters");
            var selected = Array.IndexOf(advanced.enumNames, "SenderLocalPosition");
            if (selected < 0) throw new InvalidOperationException("当前 SDK 缺少 Contact 相对位置参数。");
            advanced.enumValueIndex = selected;
            receiver.ApplyModifiedProperties();
        }

        static void AddControlLayers(AnimatorController controller, Transform avatar, Transform source, Tuning tuning,
            string[] parameters)
        {
            string path = AnimationUtility.CalculateTransformPath(source, avatar) + "/";
            var fixedType = PhysBoneMerge.FindType("VRC.SDK3.Dynamics.Constraint.Components.VRCParentConstraint");
            AnimationClip Constant(string name, string target, Type type, string property, float value)
            {
                var clip = PhysBonePhotoRig.NewClip(controller, name);
                PhysBonePhotoRig.Bind(clip, path + target, type, property, AnimationCurve.Constant(0f, 1f, value));
                return clip;
            }

            var forward = PhysBonePhotoRig.NewClip(controller, "正面自然风");
            var backward = PhysBonePhotoRig.NewClip(controller, "背面自然风");
            float range = Mathf.Clamp(tuning.directionRange, 15f, 180f);
            PhysBonePhotoRig.Bind(forward, path + PhysBonePhotoRig.Bearing, typeof(Transform), "localEulerAnglesRaw.y",
                AnimationCurve.Linear(0f, -range, 1f, range));
            PhysBonePhotoRig.Bind(backward, path + PhysBonePhotoRig.Bearing, typeof(Transform), "localEulerAnglesRaw.y",
                AnimationCurve.Linear(0f, 180f - range, 1f, 180f + range));
            PhysBonePhotoRig.AddToggleLayer(controller, "自然风方向", parameters[3], forward, backward, parameters[2]);
            var follow = Constant("随身", PhysBonePhotoRig.Placement, fixedType, "FreezeToWorld", 0f);
            var freeze = Constant("固定", PhysBonePhotoRig.Placement, fixedType, "FreezeToWorld", 1f);
            PhysBonePhotoRig.AddToggleLayer(controller, "自然风固定", parameters[4], follow, freeze);
            var hidden = Constant("隐藏箭头", PhysBonePhotoRig.Marker, typeof(GameObject), "m_IsActive", 0f);
            var visible = Constant("显示箭头", PhysBonePhotoRig.Marker, typeof(GameObject), "m_IsActive", 1f);
            PhysBonePhotoRig.AddToggleLayer(controller, "自然风箭头", parameters[5], hidden, visible);
        }

        static void AddMotionLayer(AnimatorController controller, Transform avatar, List<PhysBoneWindMotion.Joint> joints,
            Tuning tuning, string[] parameters, string[] coordinates)
        {
            var rest = PhysBonePhotoRig.NewClip(controller, "原姿态");
            PhysBoneWindMotion.Write(rest, avatar, joints, tuning, Vector3.back, 0f, false);
            var machine = PhysBonePhotoRig.AddLayer(controller, "接触感应自然风");

            var off = machine.AddState("无风");
            off.motion = rest;
            off.writeDefaultValues = false;
            machine.defaultState = off;
            AnimatorState MakePhase(Phase phase, string stateName)
            {
                var neutral = PhysBonePhotoRig.NewClip(controller, stateName + "原姿态");
                // Match the phase length so a lower wheel setting changes the force without slowing the transition.
                PhysBoneWindMotion.WritePhase(neutral, avatar, joints, Vector3.back, phase, 0f);
                var directional = new BlendTree { name = stateName + "方向", blendType = BlendTreeType.SimpleDirectional2D,
                    blendParameter = coordinates[0], blendParameterY = coordinates[1] };
                AssetDatabase.AddObjectToAsset(directional, controller);
                directional.AddChild(neutral, Vector2.zero);
                foreach (var compass in Compass)
                {
                    var clip = PhysBonePhotoRig.NewClip(controller, stateName + " " + compass);
                    PhysBoneWindMotion.WritePhase(clip, avatar, joints,
                        -new Vector3(compass.x, 0f, compass.y), phase, FullPowerStrength);
                    directional.AddChild(clip, 0.24f * compass);
                }
                var proximity = WeightTree(controller, stateName + "范围", parameters[6], 0.7f, neutral, directional);
                var power = WeightTree(controller, stateName + "风力", parameters[1], 1f, neutral, proximity);
                var state = machine.AddState(stateName);
                state.writeDefaultValues = false;
                state.motion = power;
                return state;
            }
            var start = MakePhase(Phase.Start, "起风");
            var steady = MakePhase(Phase.Steady, "持续");
            var stop = MakePhase(Phase.Stop, "停风");
            foreach (var from in new[] { off, stop })
            {
                var next = Move(from, start, false, 0.12f);
                next.AddCondition(AnimatorConditionMode.If, 0f, parameters[0]);
                next.AddCondition(AnimatorConditionMode.Greater, 0.005f, parameters[1]);
                next.AddCondition(AnimatorConditionMode.Greater, 0.005f, parameters[6]);
            }
            foreach (var from in new[] { start, steady })
            {
                Move(from, stop, false, 0.20f).AddCondition(AnimatorConditionMode.IfNot, 0f, parameters[0]);
                Move(from, stop, false, 0.20f).AddCondition(AnimatorConditionMode.Less, 0.005f, parameters[1]);
                Move(from, stop, false, 0.20f).AddCondition(AnimatorConditionMode.Less, 0.005f, parameters[6]);
            }
            Move(start, steady, true, 0.32f);
            Move(stop, off, true, 0.32f);
        }

        static BlendTree WeightTree(AnimatorController controller, string name, string parameter, float full,
            Motion neutral, Motion active)
        {
            var tree = new BlendTree { name = name, blendType = BlendTreeType.Simple1D,
                blendParameter = parameter, useAutomaticThresholds = false };
            tree.AddChild(neutral, 0f);
            tree.AddChild(active, full);
            AssetDatabase.AddObjectToAsset(tree, controller);
            return tree;
        }

        static AnimatorStateTransition Move(AnimatorState from, AnimatorState to, bool complete, float duration)
        {
            var transition = from.AddTransition(to);
            transition.hasExitTime = complete;
            transition.exitTime = 1f;
            transition.hasFixedDuration = true;
            transition.duration = duration;
            return transition;
        }

        static ScriptableObject CreateMenu(AnimatorController controller, string[] parameters)
        {
            var type = PhysBoneMerge.FindType(PhysBoneWind.MenuTypeName);
            var root = ScriptableObject.CreateInstance(type);
            root.name = "自然风入口";
            var menu = ScriptableObject.CreateInstance(type);
            menu.name = "拍照自然风";
            AssetDatabase.AddObjectToAsset(root, controller);
            AssetDatabase.AddObjectToAsset(menu, controller);
            using (var data = new SerializedObject(root))
            {
                var entries = data.FindProperty("controls");
                entries.arraySize = 1;
                var entry = entries.GetArrayElementAtIndex(0);
                entry.FindPropertyRelative("name").stringValue = menu.name;
                PhysBoneWind.SetEnum(entry.FindPropertyRelative("type"), "SubMenu");
                entry.FindPropertyRelative("subMenu").objectReferenceValue = menu;
                data.ApplyModifiedPropertiesWithoutUndo();
            }
            using (var data = new SerializedObject(menu))
            {
                var entries = data.FindProperty("controls");
                entries.arraySize = Controls.Length;
                for (int i = 0; i < Controls.Length; i++)
                {
                    var control = entries.GetArrayElementAtIndex(i);
                    control.FindPropertyRelative("name").stringValue = Controls[i];
                    PhysBoneWind.SetEnum(control.FindPropertyRelative("type"), IsFloat(i) ? "RadialPuppet" : "Toggle");
                    if (IsFloat(i))
                    {
                        var sub = control.FindPropertyRelative("subParameters");
                        sub.arraySize = 1;
                        sub.GetArrayElementAtIndex(0).FindPropertyRelative("name").stringValue = parameters[i];
                    }
                    else
                    {
                        control.FindPropertyRelative("parameter").FindPropertyRelative("name").stringValue = parameters[i];
                        control.FindPropertyRelative("value").floatValue = 1f;
                    }
                }
                data.ApplyModifiedPropertiesWithoutUndo();
            }
            return root;
        }

        static void AddModularAvatar(GameObject source, AnimatorController controller, ScriptableObject menu, string[] names)
        {
            using (var merge = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaMerge))))
            {
                merge.FindProperty("animator").objectReferenceValue = controller;
                PhysBoneWind.SetEnum(merge, "layerType", "FX");
                PhysBoneWind.SetEnum(merge, "pathMode", "Absolute");
                merge.FindProperty("matchAvatarWriteDefaults").boolValue = false;
                merge.ApplyModifiedProperties();
            }
            using (var data = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaParameters))))
            {
                var entries = data.FindProperty("parameters");
                entries.arraySize = Controls.Length;
                for (int i = 0; i < Controls.Length; i++)
                {
                    var parameter = entries.GetArrayElementAtIndex(i);
                    parameter.FindPropertyRelative("nameOrPrefix").stringValue = names[i];
                    parameter.FindPropertyRelative("hasExplicitDefaultValue").boolValue = true;
                    parameter.FindPropertyRelative("defaultValue").floatValue = Default(i);
                    PhysBoneWind.SetEnum(parameter.FindPropertyRelative("syncType"), IsFloat(i) ? "Float" : "Bool");
                }
                data.ApplyModifiedProperties();
            }
            using var installer = new SerializedObject(Undo.AddComponent(source, PhysBoneMerge.FindType(PhysBoneWind.MaMenu)));
            installer.FindProperty("menuToAppend").objectReferenceValue = menu;
            installer.ApplyModifiedProperties();
        }
    }
}
