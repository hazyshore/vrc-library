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
    internal static class PhysBoneWindMotion
    {
        const string UndoName = "创建自然风试拍副本";
        internal const float SequenceDuration = 12f;
        internal const float WindStarts = 1.25f;
        internal const float WindStops = 7.55f;
        internal enum Phase { Start, Steady, Stop }

        internal sealed class Joint
        {
            public Transform transform;
            public Quaternion rest;
            public Vector3 tangent;
            public Quaternion avatarToParent;
            public Area area;
            public float phase;
            public float depth;
            public float gain;
        }

        internal static List<Joint> Capture(Component avatar, Dictionary<Component, Area> assignment)
        {
            var humanoid = new HashSet<Transform>();
            var animator = avatar.GetComponent<Animator>();
            if (animator != null && animator.isHuman)
                for (int i = 0; i < (int)HumanBodyBones.LastBone; i++)
                {
                    var bone = animator.GetBoneTransform((HumanBodyBones)i);
                    if (bone != null) humanoid.Add(bone);
                }

            var joints = new List<Joint>();
            var added = new HashSet<Transform>();
            foreach (var chain in PhysBoneWind.Scan(avatar).Where(t => assignment.TryGetValue(t.bone, out var area) && area != Area.Off))
            {
                var area = assignment[chain.bone];
                var members = new HashSet<Transform>(chain.segments);
                var depth = new Dictionary<Transform, int> { [chain.root] = 0 };
                foreach (var segment in chain.segments.Skip(1))
                    depth[segment] = depth[segment.parent] + 1;

                float phase = Seed(AnimationUtility.CalculateTransformPath(chain.root, avatar.transform));
                foreach (var segment in chain.segments)
                {
                    if (segment == avatar.transform || humanoid.Contains(segment) || added.Contains(segment)) continue;
                    var children = Enumerable.Range(0, segment.childCount).Select(segment.GetChild).Where(members.Contains).ToArray();
                    Vector3 tangent;
                    if (children.Length == 1) tangent = children[0].localPosition;
                    else if (children.Length == 0 && segment == chain.root)
                    {
                        using var properties = new SerializedObject(chain.bone);
                        tangent = properties.FindProperty("endpointPosition")?.vector3Value ?? Vector3.zero;
                    }
                    else continue;
                    if (tangent.sqrMagnitude < 0.000001f) continue;
                    added.Add(segment);
                    float d = depth[segment];
                    float gain = 1f / (1f + d * (area == Area.Clothes ? 0.60f : 0.30f));
                    joints.Add(new Joint
                    {
                        transform = segment,
                        rest = segment.localRotation,
                        tangent = segment.localRotation * tangent.normalized,
                        avatarToParent = Quaternion.Inverse(segment.parent.rotation) * avatar.transform.rotation,
                        area = area,
                        phase = phase,
                        depth = d,
                        gain = gain
                    });
                }
            }
            return joints;
        }

        internal static void SetAnimated(Component bone, bool animated, bool undo)
        {
            if (bone == null) return;
            using var properties = new SerializedObject(bone);
            var flag = properties.FindProperty("isAnimated");
            if (flag == null || flag.boolValue == animated) return;
            flag.boolValue = animated;
            if (undo) properties.ApplyModifiedProperties();
            else properties.ApplyModifiedPropertiesWithoutUndo();
        }

        internal static float Period(Tuning tuning) => Mathf.Clamp(tuning.interval * 2.4f, 8f, 24f);

        internal static Quaternion Rotation(Joint joint, Vector3 heading, float seconds, float period, float strength, bool gust)
        {
            bool cloth = joint.area == Area.Clothes;
            float t = seconds / period - 0.018f * joint.depth - (cloth ? 0.045f : 0f);
            float phase = joint.phase;
            float broad = 0.5f + 0.5f * Wave(t, 1f, -0.16f);
            float pulse = Mathf.SmoothStep(0f, 1f, Mathf.InverseLerp(0.16f, 0.91f, broad));
            float drift = gust ? 0.23f + 0.52f * pulse : 0.38f + 0.17f * pulse;
            float flutter = Wave(t, cloth ? 4f : 6f, phase) * (cloth ? 0.08f : 0.15f) +
                Wave(t, cloth ? 7f : 11f, phase * 1.7f) * (cloth ? 0.037f : 0.06f);
            float cross = Wave(t, 3f, phase + 0.12f) * (cloth ? 0.05f : 0.11f) * (0.55f + 0.45f * pulse);
            Vector3 localHeading = joint.avatarToParent * heading;
            Vector3 across = joint.avatarToParent * Vector3.Cross(Vector3.up, heading);
            Vector3 driftVector = Vector3.ProjectOnPlane(localHeading * (drift + flutter) + across * cross, joint.tangent);
            float bend = strength * joint.gain * (cloth ? 0.17f : 0.33f);
            return Quaternion.FromToRotation(joint.tangent, (joint.tangent + driftVector * bend).normalized) * joint.rest;
        }

        static float Wave(float t, float frequency, float phase) => Mathf.Sin((t * frequency + phase) * 2f * Mathf.PI);

        static float Seed(string path)
        {
            uint value = 2166136261;
            foreach (char ch in path) value = unchecked((value ^ ch) * 16777619);
            return (value % 4093) / 4093f;
        }

        internal static void Write(AnimationClip clip, Transform avatar, List<Joint> joints, Tuning tuning,
            Vector3 heading, float strength, bool gust)
        {
            float duration = Period(tuning);
            int samples = strength == 0f ? 1 : Mathf.CeilToInt(duration * 20f);
            WriteCurves(clip, avatar, joints, duration, samples, joint =>
            {
                var poses = new Quaternion[samples + 1];
                for (int i = 0; i < samples; i++)
                    poses[i] = Rotation(joint, heading, duration * i / samples, duration, strength, gust);
                poses[samples] = poses[0];
                return poses;
            }, true);
        }

        internal static void WriteSequence(AnimationClip clip, Transform avatar, List<Joint> joints,
            Vector3 heading, float strength)
        {
            const int samples = (int)SequenceDuration * 20;
            WriteCurves(clip, avatar, joints, SequenceDuration, samples,
                joint => Simulate(joint, heading, strength, samples), false);
        }

        internal static void WritePhase(AnimationClip clip, Transform avatar, List<Joint> joints,
            Vector3 heading, Phase phase)
        {
            const float sampleRate = 20f;
            const int sequenceSamples = (int)(SequenceDuration * sampleRate);
            int first = phase == Phase.Start ? 25 : phase == Phase.Stop ? 151 : 0;
            int samples = phase == Phase.Start ? 35 : phase == Phase.Stop ? 79 : sequenceSamples;
            WriteCurves(clip, avatar, joints, samples / sampleRate, samples, joint =>
            {
                var poses = Simulate(joint, heading, 1f, sequenceSamples, phase == Phase.Steady);
                if (phase == Phase.Steady) return poses;
                return poses.Skip(first).Take(samples + 1).ToArray();
            }, phase == Phase.Steady);
        }

        static Quaternion[] Simulate(Joint joint, Vector3 heading, float strength, int samples, bool loop = false)
        {
            const int substeps = 6;
            float dt = SequenceDuration / (samples * substeps);
            bool cloth = joint.area == Area.Clothes;
            float frequency = cloth ? 1.3f : 2.05f;
            float response = 2f * Mathf.PI * frequency / (1f + joint.depth * 0.12f);
            float damping = 2f * response * (cloth ? 0.84f : 0.66f);
            float stiffness = response * response;
            float delay = (cloth ? 0.25f : 0.035f) + joint.depth * (cloth ? 0.115f : 0.055f);
            var across = Vector3.Cross(Vector3.up, heading);
            var localHeading = joint.avatarToParent * heading;
            var localAcross = joint.avatarToParent * across;
            var bend = Vector2.zero;
            var speed = Vector2.zero;
            var poses = new Quaternion[samples + 1];
            poses[0] = joint.rest;
            for (int i = loop ? -samples : 1; i <= samples; i++)
            {
                for (int s = 0; s < substeps; s++)
                {
                    float time = ((i - 1) * substeps + s + 1) * dt;
                    var air = loop ? SteadyAirflow((time - delay) / SequenceDuration, joint.phase, cloth)
                        : Airflow(time - delay, joint.phase, joint.depth, cloth);
                    Advance(ref bend, ref speed, air, strength * joint.gain * (cloth ? 0.21f : 0.38f),
                        stiffness, damping, dt);
                }
                Vector3 force = Vector3.ProjectOnPlane(localHeading * bend.x + localAcross * bend.y, joint.tangent);
                if (i >= 0)
                    poses[i] = Quaternion.FromToRotation(joint.tangent, (joint.tangent + force).normalized) * joint.rest;
            }
            poses[samples] = loop ? poses[0] : joint.rest;
            return poses;
        }

        internal static void Advance(ref Vector2 bend, ref Vector2 speed, Vector2 air, float gain,
            float stiffness, float damping, float delta)
        {
            var relativeAir = air - speed * 0.065f;
            var load = relativeAir * relativeAir.magnitude * gain;
            speed += (stiffness * (load - bend) - damping * speed) * delta;
            bend += speed * delta;
        }

        static Vector2 Airflow(float time, float phase, float depth, bool cloth)
        {
            float onset = Mathf.SmoothStep(0f, 1f, Mathf.InverseLerp(WindStarts, 2.4f, time));
            float release = 1f - Mathf.SmoothStep(0f, 1f, Mathf.InverseLerp(WindStops, 8.22f, time));
            float broad = 0.61f + 0.17f * Gust(time, 3.82f, 0.73f) + 0.21f * Gust(time, 6.25f, 0.58f);
            float ripples = Wave(time, cloth ? 1.1f : 2.15f, phase + depth * 0.12f) * (cloth ? 0.033f : 0.075f) +
                Wave(time, cloth ? 1.68f : 3.02f, phase * 1.55f) * (cloth ? 0.018f : 0.038f);
            float drift = 0.079f * Wave(time, 0.39f, phase * 0.2f) + 0.041f * Wave(time, 1.27f, phase);
            return new Vector2(broad + ripples, drift) * (onset * release);
        }

        static float Gust(float time, float peak, float width)
        {
            float distance = (time - peak) / width;
            return Mathf.Exp(-distance * distance);
        }

        static Vector2 SteadyAirflow(float time, float phase, bool cloth)
        {
            float forward = 0.68f + 0.09f * Wave(time, 2f, -0.20f) + 0.08f * Wave(time, 3f, 0.05f) +
                (cloth ? 0.038f : 0.075f) * Wave(time, cloth ? 6f : 9f, phase);
            return new Vector2(forward, 0.08f * Wave(time, 4f, phase * 0.3f));
        }

        static void WriteCurves(AnimationClip clip, Transform avatar, List<Joint> joints, float duration,
            int samples, Func<Joint, Quaternion[]> evaluate, bool loop)
        {
            var bindings = new List<EditorCurveBinding>(joints.Count * 4);
            var curves = new List<AnimationCurve>(joints.Count * 4);
            foreach (var joint in joints)
            {
                string path = AnimationUtility.CalculateTransformPath(joint.transform, avatar);
                var poses = evaluate(joint);
                for (int i = 1; i <= samples; i++)
                {
                    var pose = poses[i];
                    if (Quaternion.Dot(poses[i - 1], pose) < 0f)
                        poses[i] = new Quaternion(-pose.x, -pose.y, -pose.z, -pose.w);
                }
                var keep = new bool[poses.Length];
                keep[0] = keep[samples] = true;
                KeepBends(poses, keep, 0, samples);
                var indices = Enumerable.Range(0, poses.Length).Where(i => keep[i]).ToArray();
                for (int axis = 0; axis < 4; axis++)
                {
                    int channel = axis;
                    var curve = new AnimationCurve(indices.Select(i =>
                        new Keyframe(duration * i / samples, poses[i][channel])).ToArray());
                    for (int i = 0; i < indices.Length; i++)
                    {
                        AnimationUtility.SetKeyLeftTangentMode(curve, i, AnimationUtility.TangentMode.Linear);
                        AnimationUtility.SetKeyRightTangentMode(curve, i, AnimationUtility.TangentMode.Linear);
                    }
                    bindings.Add(EditorCurveBinding.FloatCurve(path, typeof(Transform), "m_LocalRotation." + "xyzw"[axis]));
                    curves.Add(curve);
                }
            }
            foreach (var binding in AnimationUtility.GetCurveBindings(clip))
                if (!bindings.Contains(binding)) AnimationUtility.SetEditorCurve(clip, binding, null);
            AnimationUtility.SetEditorCurves(clip, bindings.ToArray(), curves.ToArray());
            clip.EnsureQuaternionContinuity();
            PhysBonePhotoRig.SetLoop(clip, loop);
        }

        static void KeepBends(Quaternion[] poses, bool[] keep, int first, int last)
        {
            // Match Unity's linear quaternion channels within a fraction of a degree.
            const float errorSquared = 0.0000017f;
            float worst = errorSquared;
            int split = -1;
            for (int i = first + 1; i < last; i++)
            {
                var fit = Quaternion.Lerp(poses[first], poses[last], (float)(i - first) / (last - first));
                var actual = poses[i];
                float dx = fit.x - actual.x, dy = fit.y - actual.y, dz = fit.z - actual.z, dw = fit.w - actual.w;
                float error = dx * dx + dy * dy + dz * dz + dw * dw;
                if (error <= worst) continue;
                worst = error;
                split = i;
            }
            if (split < 0) return;
            keep[split] = true;
            KeepBends(poses, keep, first, split);
            KeepBends(poses, keep, split, last);
        }

        internal static GameObject CreatePhotoCopy(Component avatar, Dictionary<Component, Area> assignment,
            Tuning tuning, Vector3 heading, float strength, bool gust)
            => CreateCopy(avatar, assignment, tuning, heading, strength, gust, false);

        internal static GameObject CreateSequenceCopy(Component avatar, Dictionary<Component, Area> assignment,
            Tuning tuning, Vector3 heading, float strength)
            => CreateCopy(avatar, assignment, tuning, heading, strength, true, true);

        static GameObject CreateCopy(Component avatar, Dictionary<Component, Area> assignment,
            Tuning tuning, Vector3 heading, float strength, bool gust, bool sequence)
        {
            if (avatar == null || EditorUtility.IsPersistent(avatar) || !avatar.gameObject.scene.isLoaded)
                throw new InvalidOperationException("请选择场景中的 Avatar。");
            if (assignment.Count == 0)
                throw new InvalidOperationException("请先选出要受风的头发和衣摆。");
            var boneType = PhysBoneMerge.FindType(PhysBoneWind.BoneName);
            if (boneType == null) throw new InvalidOperationException("需要 VRChat Avatars SDK。");
            Undo.IncrementCurrentGroup();
            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(UndoName);
            string assetPath = null;
            try
            {
                var clone = UnityEngine.Object.Instantiate(avatar.gameObject, avatar.transform.parent);
                if (clone.scene != avatar.gameObject.scene)
                    UnityEngine.SceneManagement.SceneManager.MoveGameObjectToScene(clone, avatar.gameObject.scene);
                clone.name = GameObjectUtility.GetUniqueNameForSibling(clone.transform.parent, avatar.name + "（自然风试拍）");
                Undo.RegisterCreatedObjectUndo(clone, UndoName);
                ClearAvatarId(clone);
                var copyDescriptor = PhysBoneMerge.AvatarDescriptor(clone);
                var originalBones = avatar.GetComponentsInChildren(boneType, true);
                var copiedBones = clone.GetComponentsInChildren(boneType, true);
                var copiedAssignment = new Dictionary<Component, Area>();
                for (int i = 0; i < originalBones.Length; i++)
                    if (assignment.TryGetValue(originalBones[i], out var area)) copiedAssignment.Add(copiedBones[i], area);

                var old = PhysBoneWind.Find(copyDescriptor);
                if (old != null) PhysBoneWind.Detach(copyDescriptor, old);
                RemoveSceneWindLinks(copiedBones);

                var joints = Capture(copyDescriptor, copiedAssignment);
                if (joints.Count == 0)
                    throw new InvalidOperationException("所选 PhysBone 没有可安全添加动画的骨骼。");
                foreach (var bone in copiedAssignment.Keys) SetAnimated(bone, true, true);

                PhysBoneWind.EnsureFolder("Assets", "VrcLibrary");
                PhysBoneWind.EnsureFolder("Assets/VrcLibrary", "PhysBoneWind");
                assetPath = AssetDatabase.GenerateUniqueAssetPath(PhysBoneWind.AssetFolder + "/NaturalWind.controller");
                var controller = AnimatorController.CreateAnimatorControllerAtPath(assetPath);
                var rest = PhysBonePhotoRig.NewClip(controller, "自然风关闭");
                var active = PhysBonePhotoRig.NewClip(controller, sequence ? "起风、持续、停风" : "自然风循环");
                Write(rest, clone.transform, joints, tuning, heading, 0f, gust);
                if (sequence) WriteSequence(active, clone.transform, joints, heading, strength);
                else Write(active, clone.transform, joints, tuning, heading, strength, gust);
                controller.AddParameter(new AnimatorControllerParameter
                {
                    name = "Natural Wind", type = AnimatorControllerParameterType.Bool, defaultBool = true
                });
                var machine = controller.layers[0].stateMachine;
                var off = machine.AddState("关闭");
                var on = machine.AddState("自然风");
                off.motion = rest;
                on.motion = active;
                off.writeDefaultValues = on.writeDefaultValues = false;
                machine.defaultState = on;
                AddSwitch(off, on, AnimatorConditionMode.If);
                AddSwitch(on, off, AnimatorConditionMode.IfNot);

                var animator = clone.GetComponent<Animator>();
                if (animator == null) animator = Undo.AddComponent<Animator>(clone);
                Undo.RecordObject(animator, UndoName);
                animator.runtimeAnimatorController = controller;
                animator.cullingMode = AnimatorCullingMode.AlwaysAnimate;
                var visible = avatar.GetComponentsInChildren<SkinnedMeshRenderer>().Select(r => r.bounds).ToArray();
                float spacing = visible.Length > 0 ? Mathf.Max(1.5f, visible.Max(b => b.max.x) - visible.Min(b => b.min.x) + 0.5f) : 1.8f;
                clone.transform.position += avatar.transform.right * spacing;
                EditorSceneManager.MarkSceneDirty(clone.scene);
                Undo.FlushUndoRecordObjects();
                AssetDatabase.SaveAssets();
                Undo.CollapseUndoOperations(group);
                return clone;
            }
            catch
            {
                Undo.RevertAllDownToGroup(group);
                if (assetPath != null) AssetDatabase.DeleteAsset(assetPath);
                throw;
            }
        }

        static void AddSwitch(AnimatorState source, AnimatorState target, AnimatorConditionMode condition)
        {
            var transition = source.AddTransition(target);
            transition.hasExitTime = false;
            transition.hasFixedDuration = true;
            transition.duration = 0.7f;
            transition.AddCondition(condition, 0f, "Natural Wind");
        }

        static void ClearAvatarId(GameObject copy)
        {
            var type = PhysBoneMerge.FindType("VRC.Core.PipelineManager");
            if (type == null || copy.GetComponent(type) is not Component pipeline || pipeline == null) return;
            using var properties = new SerializedObject(pipeline);
            var id = properties.FindProperty("blueprintId");
            if (id == null) return;
            id.stringValue = "";
            properties.ApplyModifiedProperties();
        }

        static void RemoveSceneWindLinks(IEnumerable<Component> bones)
        {
            foreach (var bone in bones)
            {
                using var properties = new SerializedObject(bone);
                var list = properties.FindProperty("colliders");
                if (list == null) continue;
                var colliders = Enumerable.Range(0, list.arraySize)
                    .Select(i => list.GetArrayElementAtIndex(i).objectReferenceValue as Component)
                    .Where(c => c != null).ToArray();
                foreach (var collider in colliders)
                {
                    var sourceAnimator = collider.GetComponentInParent<Animator>();
                    if (sourceAnimator != null && PhysBoneSceneWind.Read(sourceAnimator.gameObject) != null)
                        PhysBoneWind.Link(bone, collider, false, true);
                }
            }
        }
    }
}
