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
            public float flex;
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
            foreach (var chain in PhysBoneWind.Scan(avatar).Where(t => t.supportsMotion &&
                assignment.TryGetValue(t.bone, out var area) && area != Area.Off))
            {
                var area = assignment[chain.bone];
                var members = new HashSet<Transform>(chain.segments);
                var depth = new Dictionary<Transform, int> { [chain.root] = 0 };
                foreach (var segment in chain.segments.Skip(1))
                    depth[segment] = depth[segment.parent] + 1;

                int farthest = depth.Values.Max();
                float phase = Seed(AnimationUtility.CalculateTransformPath(chain.root, avatar.transform));
                foreach (var segment in chain.segments)
                {
                    if (segment == avatar.transform || humanoid.Contains(segment) || added.Contains(segment)) continue;
                    var children = Enumerable.Range(0, segment.childCount).Select(segment.GetChild).Where(members.Contains).ToArray();
                    Vector3 tangent = ChainTangent(children, chain);
                    if (tangent.sqrMagnitude < 0.000001f) continue;
                    added.Add(segment);
                    float d = depth[segment];
                    float flex = children.Length == 0 ? 1f : Mathf.Clamp01(d / Mathf.Max(1f, farthest));
                    // Give the ends more travel without accumulating full-strength turns along a long chain.
                    float gain = Mathf.Lerp(0.83f, 1.30f, flex) / (1f + Mathf.Max(0, farthest - 2) * 0.23f);
                    joints.Add(new Joint
                    {
                        transform = segment,
                        rest = segment.localRotation,
                        tangent = segment.localRotation * tangent.normalized,
                        avatarToParent = Quaternion.Inverse(segment.parent.rotation) * avatar.transform.rotation,
                        area = area,
                        phase = phase,
                        depth = d,
                        flex = flex,
                        gain = gain
                    });
                }
            }
            return joints;
        }

        static Vector3 ChainTangent(Transform[] children, PhysBoneWind.Target chain)
        {
            if (children.Length == 0) return chain.endpoint;
            if (children.Length == 1 || chain.multiChildMode == "First") return children[0].localPosition;
            if (chain.multiChildMode != "Average") return Vector3.zero;
            var direction = Vector3.zero;
            foreach (var child in children) direction += child.localPosition.normalized;
            return direction / children.Length;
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
            WriteCurves(clip, avatar, joints, duration, samples, joint => strength == 0f
                ? new[] { joint.rest, joint.rest }
                : Simulate(joint, heading, strength, samples, duration, true, gust ? 0.85f : 0.25f), true);
        }

        internal static void WriteSequence(AnimationClip clip, Transform avatar, List<Joint> joints,
            Vector3 heading, float strength)
        {
            const int samples = (int)SequenceDuration * 20;
            WriteCurves(clip, avatar, joints, SequenceDuration, samples,
                joint => Simulate(joint, heading, strength, samples, SequenceDuration, false, 0.85f), false);
        }

        internal static void WritePhase(AnimationClip clip, Transform avatar, List<Joint> joints,
            Vector3 heading, Phase phase, float strength)
        {
            const float sampleRate = 20f;
            const int sequenceSamples = (int)(SequenceDuration * sampleRate);
            int first = phase == Phase.Start ? 25 : phase == Phase.Stop ? 151 : 0;
            int samples = phase == Phase.Start ? 35 : phase == Phase.Stop ? 79 : sequenceSamples;
            float duration = samples / sampleRate;
            if (strength == 0f)
            {
                WriteCurves(clip, avatar, joints, duration, 1, joint => new[] { joint.rest, joint.rest }, phase == Phase.Steady);
                return;
            }
            WriteCurves(clip, avatar, joints, duration, samples, joint =>
            {
                var poses = Simulate(joint, heading, strength, sequenceSamples, SequenceDuration, phase == Phase.Steady, 0.85f);
                if (phase == Phase.Steady) return poses;
                return poses.Skip(first).Take(samples + 1).ToArray();
            }, phase == Phase.Steady);
        }

        static Quaternion[] Simulate(Joint joint, Vector3 heading, float strength, int samples, float duration,
            bool loop, float gust)
        {
            const int substeps = 6;
            float dt = duration / (samples * substeps);
            bool cloth = joint.area == Area.Clothes;
            Response(joint, out float stiffness, out float damping);
            float delay = (cloth ? 0.25f : 0.035f) + JointDelay(joint);
            var bend = Vector2.zero;
            var speed = Vector2.zero;
            var poses = new Quaternion[samples + 1];
            poses[0] = joint.rest;
            for (int i = loop ? -samples : 1; i <= samples; i++)
            {
                for (int s = 0; s < substeps; s++)
                {
                    float time = ((i - 1) * substeps + s + 1) * dt;
                    var air = loop ? GustAirflow((time - delay) / duration, joint, gust)
                        : SequenceAirflow(time - delay, joint, gust);
                    Advance(ref bend, ref speed, air, strength * WindGain(joint),
                        stiffness, damping, dt);
                }
                if (i >= 0)
                    poses[i] = WindPose(joint, heading, bend);
            }
            poses[samples] = loop ? poses[0] : joint.rest;
            return poses;
        }

        internal static void Advance(ref Vector2 bend, ref Vector2 speed, Vector2 air, float gain,
            float stiffness, float damping, float delta)
        {
            var relativeAir = air - speed * 0.032f;
            var load = relativeAir * relativeAir.magnitude * gain;
            speed += (stiffness * (load - bend) - damping * speed) * delta;
            bend += speed * delta;
        }

        internal static float JointDelay(Joint joint) =>
            Mathf.Min(0.48f, joint.depth * 0.043f) + joint.flex * 0.09f;

        internal static float WindGain(Joint joint) => joint.gain * (joint.area == Area.Clothes ? 0.25f : 0.48f);

        internal static void Response(Joint joint, out float stiffness, out float damping)
        {
            bool cloth = joint.area == Area.Clothes;
            float frequency = 2f * Mathf.PI * (cloth ? 1.45f : 2.1f) * Mathf.Lerp(1f, 0.62f, joint.flex);
            stiffness = frequency * frequency;
            damping = 2f * frequency * (cloth ? Mathf.Lerp(0.82f, 0.55f, joint.flex) : Mathf.Lerp(0.59f, 0.31f, joint.flex));
        }

        internal static Quaternion WindPose(Joint joint, Vector3 heading, Vector2 bend)
        {
            bool cloth = joint.area == Area.Clothes;
            var flow = joint.avatarToParent * heading;
            var cross = joint.avatarToParent * Vector3.Cross(Vector3.up, heading);
            Vector3 projected = Vector3.ProjectOnPlane(flow * bend.x + cross * bend.y, joint.tangent);
            projected = Vector3.ClampMagnitude(projected, cloth ? 0.24f : 0.61f);
            float alignment = Vector3.Dot(flow, joint.tangent);
            // Strands already pointing downwind can still turn as a gust crosses them.
            float twist = Mathf.Clamp(bend.y * alignment * (0.45f + 0.65f * joint.flex),
                cloth ? -0.08f : -0.18f, cloth ? 0.08f : 0.18f);
            var rotation = Quaternion.FromToRotation(joint.tangent, (joint.tangent + projected).normalized);
            return rotation * Quaternion.AngleAxis(twist * Mathf.Rad2Deg, joint.tangent) * joint.rest;
        }

        static Vector2 SequenceAirflow(float time, Joint joint, float gust)
        {
            float onset = Mathf.SmoothStep(0f, 1f, Mathf.InverseLerp(WindStarts, 2.4f, time));
            float release = 1f - Mathf.SmoothStep(0f, 1f, Mathf.InverseLerp(WindStops, 8.22f, time));
            return GustAirflow(time / SequenceDuration, joint, gust) * (onset * release);
        }

        internal static Vector2 GustAirflow(float cycle, Joint joint, float gust)
        {
            gust = Mathf.Clamp01(gust);
            bool cloth = joint.area == Area.Clothes;
            float pulse = Mathf.Pow(0.5f + 0.5f * Wave(cycle, 3f, -0.22f), 4f);
            float broad = (0.52f + 0.48f * pulse) * (0.79f + 0.21f * Wave(cycle, 1f, 0.11f));
            float front = 0.67f + gust * (0.76f * broad - 0.28f);
            float flutter = Wave(cycle, cloth ? 7f : 11f, joint.phase + joint.flex * 0.16f);
            float eddies = Wave(cycle, 5f, 0.08f + joint.phase * 0.29f) * (0.35f + 0.65f * pulse);
            float cross = gust * (eddies * (cloth ? 0.25f : 0.44f) +
                flutter * Mathf.Lerp(0.04f, cloth ? 0.14f : 0.30f, joint.flex));
            return new Vector2(front + flutter * gust * (cloth ? 0.05f : 0.10f), cross);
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
