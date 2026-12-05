using System;
using System.Linq;
using UnityEngine;
using Settings = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PhysBoneSceneWindPreview
    {
        sealed class Channel
        {
            public Transform target;
            public Settings.SceneGuide guide;
            public Vector3 original;
            public AnimationCurve curve;
            public float duration;
        }

        readonly Animator animator;
        readonly Vector3 originalPosition;
        readonly Quaternion originalRotation;
        readonly bool wasEnabled;
        readonly Channel[] channels;
        float phase;
        double lastTime;

        internal PhysBoneSceneWindPreview(GameObject source, Settings.SceneGuide[] guides, double now)
        {
            animator = source.GetComponent<Animator>();
            originalPosition = source.transform.position;
            originalRotation = source.transform.rotation;
            wasEnabled = animator.enabled;
            if (animator.isActiveAndEnabled && animator.layerCount > 0)
                phase = Mathf.Repeat(animator.GetCurrentAnimatorStateInfo(0).normalizedTime, 1f);
            channels = guides.Select(g => new Channel { target = source.transform.Find(g.path), guide = g })
                .Where(c => c.target != null).ToArray();
            foreach (var channel in channels) channel.original = channel.target.localPosition;
            lastTime = now;
            animator.enabled = false;
        }

        internal void SetTuning(Settings.Tuning tuning)
        {
            foreach (var channel in channels)
            {
                channel.curve = PhysBoneSceneWind.GuideCurve(channel.guide, tuning);
                channel.duration = channel.curve[channel.curve.length - 1].time;
            }
        }

        internal void Tick(double now)
        {
            double elapsed = Math.Min(0.2d, now - lastTime);
            lastTime = now;
            if (channels.Length == 0 || channels[0].duration <= 0f) return;
            phase = Mathf.Repeat(phase + (float)elapsed / channels[0].duration, 1f);
            foreach (var channel in channels)
            {
                if (channel.target == null) continue;
                Vector3 position = channel.original;
                position.z = channel.guide.center.z + channel.curve.Evaluate(phase * channel.duration);
                channel.target.localPosition = position;
            }
        }

        internal void Restore()
        {
            if (animator == null) return;
            animator.transform.SetPositionAndRotation(originalPosition, originalRotation);
            foreach (var channel in channels)
                if (channel.target != null) channel.target.localPosition = channel.original;
            animator.enabled = wasEnabled;
        }
    }
}
