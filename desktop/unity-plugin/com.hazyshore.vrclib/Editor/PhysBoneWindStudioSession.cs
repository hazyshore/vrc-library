using System;
using System.Collections.Generic;
using System.Linq;
using Unity.Collections;
using UnityEditor;
using UnityEngine;
using UnityEngine.Animations;
using UnityEngine.Experimental.Animations;
using UnityEngine.Playables;
using Area = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Area;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PhysBoneWindStudioSession : IDisposable
    {
        [Serializable]
        internal sealed class Settings
        {
            public float direction;
            public float strength = 0.8f;
            public float gust = 0.42f;
            public float period = 4.5f;
            public float rise = 0.85f;
            public float settle = 0.85f;
            public float hairWeight = 1f;
            public float clothesWeight = 0.8f;
            public float clothesLag = 0.28f;
        }

        struct PoseJob : IAnimationJob
        {
            [ReadOnly] public NativeArray<TransformStreamHandle> handles;
            [ReadOnly] public NativeArray<Quaternion> poses;

            public void ProcessRootMotion(AnimationStream stream) { }
            public void ProcessAnimation(AnimationStream stream)
            {
                for (int i = 0; i < handles.Length; i++)
                {
                    var handle = handles[i];
                    if (handle.IsValid(stream)) handle.SetLocalRotation(stream, poses[i]);
                }
            }
        }

        readonly Animator animator;
        readonly List<PhysBoneWindMotion.Joint> joints;
        readonly Dictionary<Component, bool> originalAnimation = new Dictionary<Component, bool>();
        readonly Vector2[] bend;
        readonly Vector2[] speed;
        readonly float[] envelopes;
        readonly bool addedAnimator;
        readonly AnimatorCullingMode originalCulling;
        NativeArray<TransformStreamHandle> handles;
        NativeArray<Quaternion> poses;
        PlayableGraph graph;
        float wavePhase;
        float direction;
        bool disposed;

        internal int JointCount => joints.Count;
        internal bool IsValid => !disposed && animator != null && graph.IsValid();

        internal PhysBoneWindStudioSession(Component avatar, Dictionary<Component, Area> selected, float initialDirection)
        {
            joints = PhysBoneWindMotion.Capture(avatar, selected)
                .Where(j => j.transform.gameObject.activeInHierarchy).ToList();
            if (joints.Count == 0) throw new InvalidOperationException("所选 PhysBone 没有可试吹的发束或衣摆骨骼。");
            animator = avatar.GetComponent<Animator>();
            if (animator == null)
            {
                animator = avatar.gameObject.AddComponent<Animator>();
                addedAnimator = true;
            }
            originalCulling = animator.cullingMode;
            bend = new Vector2[joints.Count];
            speed = new Vector2[joints.Count];
            envelopes = new float[joints.Count];
            direction = initialDirection;

            try
            {
                animator.cullingMode = AnimatorCullingMode.AlwaysAnimate;
                foreach (var bone in selected.Keys)
                {
                    using var properties = new SerializedObject(bone);
                    var animated = properties.FindProperty("isAnimated");
                    if (animated == null) continue;
                    originalAnimation.Add(bone, animated.boolValue);
                    ChangeAnimated(bone, true);
                }
                handles = new NativeArray<TransformStreamHandle>(joints.Count, Allocator.Persistent);
                poses = new NativeArray<Quaternion>(joints.Count, Allocator.Persistent);
                for (int i = 0; i < joints.Count; i++)
                {
                    handles[i] = animator.BindStreamTransform(joints[i].transform);
                    poses[i] = joints[i].rest;
                }
                graph = PlayableGraph.Create("VrcLib Unity Wind Studio");
                graph.SetTimeUpdateMode(DirectorUpdateMode.GameTime);
                var job = new PoseJob { handles = handles, poses = poses };
                var root = AnimationScriptPlayable.Create(graph, job);
                var output = AnimationPlayableOutput.Create(graph, "Natural photo wind", animator);
                output.SetAnimationStreamSource(AnimationStreamSource.PreviousInputs);
                output.SetSortingOrder(1000);
                output.SetSourcePlayable(root);
                graph.Play();
            }
            catch
            {
                Dispose();
                throw;
            }
        }

        internal void Step(Settings settings, bool windOn, float delta)
        {
            if (!IsValid || delta <= 0f) return;
            delta = Mathf.Min(delta, 0.08f);
            float cycleDuration = 3f * Mathf.Max(0.5f, settings.period);
            wavePhase = Mathf.Repeat(wavePhase + delta / cycleDuration, 1f);
            direction = Mathf.LerpAngle(direction, settings.direction, 1f - Mathf.Exp(-delta * 8f));
            Vector3 flow = Quaternion.Euler(0f, 180f + direction, 0f) * Vector3.forward;
            int steps = Mathf.Max(1, Mathf.CeilToInt(delta * 120f));
            float step = delta / steps;
            for (int i = 0; i < joints.Count; i++)
            {
                var joint = joints[i];
                bool clothes = joint.area == Area.Clothes;
                float delay = (clothes ? settings.clothesLag : 0f) + PhysBoneWindMotion.JointDelay(joint);
                float rise = Mathf.Max(0.1f, settings.rise + delay);
                float fall = Mathf.Max(0.1f, settings.settle + delay);
                envelopes[i] = Mathf.MoveTowards(envelopes[i], windOn ? 1f : 0f, delta / (windOn ? rise : fall));
                float envelope = Mathf.SmoothStep(0f, 1f, envelopes[i]);
                var air = PhysBoneWindMotion.GustAirflow(wavePhase - delay / cycleDuration, joint, settings.gust) *
                    (envelope * Mathf.Sqrt(settings.strength));
                PhysBoneWindMotion.Response(joint, out float stiffness, out float damping);
                float gain = PhysBoneWindMotion.WindGain(joint) * (clothes ? settings.clothesWeight : settings.hairWeight);
                for (int s = 0; s < steps; s++)
                    PhysBoneWindMotion.Advance(ref bend[i], ref speed[i], air, gain, stiffness, damping, step);
                poses[i] = PhysBoneWindMotion.WindPose(joint, flow, bend[i]);
            }
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            if (graph.IsValid()) graph.Destroy();
            if (handles.IsCreated) handles.Dispose();
            if (poses.IsCreated) poses.Dispose();
            foreach (var joint in joints)
                if (joint.transform != null) joint.transform.localRotation = joint.rest;
            foreach (var pair in originalAnimation)
                if (pair.Key != null) ChangeAnimated(pair.Key, pair.Value);
            if (animator == null) return;
            if (addedAnimator) UnityEngine.Object.DestroyImmediate(animator);
            else animator.cullingMode = originalCulling;
        }

        static void ChangeAnimated(Component bone, bool animated)
        {
            PhysBoneWindMotion.SetAnimated(bone, animated, false);
            bone.GetType().GetMethod("ApplyConfigurationChanges", Type.EmptyTypes)?.Invoke(bone, null);
        }
    }
}
