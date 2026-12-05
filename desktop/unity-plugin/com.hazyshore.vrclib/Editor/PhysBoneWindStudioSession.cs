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
            public float gust = 0.28f;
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
        float time;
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
            time += delta;
            wavePhase = Mathf.Repeat(wavePhase + delta / Mathf.Max(0.5f, settings.period), 1f);
            direction = Mathf.LerpAngle(direction, settings.direction, 1f - Mathf.Exp(-delta * 8f));
            Vector3 flow = Quaternion.Euler(0f, 180f + direction, 0f) * Vector3.forward;
            Vector3 across = Vector3.Cross(Vector3.up, flow);
            int steps = Mathf.Max(1, Mathf.CeilToInt(delta * 120f));
            float step = delta / steps;
            for (int i = 0; i < joints.Count; i++)
            {
                var joint = joints[i];
                bool clothes = joint.area == Area.Clothes;
                float delay = (clothes ? settings.clothesLag : 0f) + joint.depth * (clothes ? 0.08f : 0.045f);
                float rise = Mathf.Max(0.1f, settings.rise + delay);
                float fall = Mathf.Max(0.1f, settings.settle + delay);
                envelopes[i] = Mathf.MoveTowards(envelopes[i], windOn ? 1f : 0f, delta / (windOn ? rise : fall));
                float envelope = Mathf.SmoothStep(0f, 1f, envelopes[i]);
                float phase = wavePhase - delay / Mathf.Max(0.5f, settings.period);
                float gust = 0.5f + 0.5f * Mathf.Sin(phase * 2f * Mathf.PI);
                float flutter = Mathf.Sin((time - delay) * (clothes ? 7.2f : 12.5f) + joint.phase * 2f * Mathf.PI);
                float drift = 0.075f * Mathf.Sin(time * 2.6f + joint.phase * 2f * Mathf.PI);
                float airflow = 0.72f + (gust - 0.35f) * settings.gust + flutter * (clothes ? 0.035f : 0.07f);
                var air = new Vector2(airflow, drift) * (envelope * Mathf.Sqrt(settings.strength));
                float response = 2f * Mathf.PI * (clothes ? 1.3f : 2.05f) / (1f + joint.depth * 0.12f);
                float gain = joint.gain * (clothes ? 0.21f * settings.clothesWeight : 0.38f * settings.hairWeight);
                for (int s = 0; s < steps; s++)
                    PhysBoneWindMotion.Advance(ref bend[i], ref speed[i], air, gain,
                        response * response, 2f * response * (clothes ? 0.84f : 0.66f), step);
                var force = joint.avatarToParent * (flow * bend[i].x + across * bend[i].y);
                var projected = Vector3.ProjectOnPlane(force, joint.tangent);
                poses[i] = Quaternion.FromToRotation(joint.tangent, (joint.tangent + projected).normalized) * joint.rest;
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
