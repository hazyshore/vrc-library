using System;
using UnityEngine;
using UnityEngine.Animations;
using UnityEngine.Playables;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    internal sealed class DancePlayback : IDisposable
    {
        readonly Animator animator;
        readonly Transform hips;
        readonly HumanoidDance dance;
        readonly VmdMotion shots;
        readonly float clipLength, unit;
        PlayableGraph graph;
        AnimationClipPlayable clipPlayer;
        internal float Duration { get; }

        internal static AudioSource CreateAudio(GameObject owner, AudioClip music)
        {
            if (!music) return null;
            var audio = owner.AddComponent<AudioSource>();
            audio.playOnAwake = false;
            audio.clip = music;
            audio.spatialBlend = 0;
            return audio;
        }

        internal static void SetSound(AudioSource audio, float seconds, bool playing, float speed)
        {
            if (!audio) return;
            audio.Stop();
            audio.pitch = speed;
            if (!playing || seconds >= audio.clip.length) return;
            audio.timeSamples = Mathf.Clamp((int)(seconds * audio.clip.frequency), 0, audio.clip.samples - 1);
            audio.Play();
        }

        internal static void Validate(Animator source, VmdMotion motion, AnimationClip clip, VmdMotion camera)
        {
            if (!source || !source.avatar || !source.avatar.isValid || !source.avatar.isHuman)
                throw new ArgumentException("请选择带有效 Humanoid Avatar 的 Animator。");
            if (motion == null && !clip) throw new ArgumentException("请选择舞蹈 VMD 或 AnimationClip。");
            if (clip && clip.legacy) throw new ArgumentException("请选择 Mecanim 或通用 AnimationClip，Legacy 动画请先转换。");
            if (camera != null && camera.camera.Count == 0) throw new ArgumentException("所选镜头 VMD 没有摄像机关键帧。");
        }

        internal DancePlayback(Animator animator, VmdMotion motion, AnimationClip clip, VmdMotion camera, AudioClip music)
        {
            this.animator = animator;
            shots = camera;
            hips = animator.GetBoneTransform(HumanBodyBones.Hips);
            if (clip)
            {
                var root = animator.transform;
                unit = Mathf.Max(.001f, Vector3.Dot(animator.GetBoneTransform(HumanBodyBones.Head).position - root.position, root.up) / 16f);
                clipLength = clip.length;
                try
                {
                    graph = PlayableGraph.Create("MMD local playback");
                    graph.SetTimeUpdateMode(DirectorUpdateMode.Manual);
                    clipPlayer = AnimationClipPlayable.Create(graph, clip);
                    var output = AnimationPlayableOutput.Create(graph, "Dance", animator);
                    output.SetSourcePlayable(clipPlayer);
                    graph.Play();
                }
                catch { Dispose(); throw; }
            }
            else
            {
                dance = new HumanoidDance(animator, motion);
                unit = dance.unit;
            }
            Duration = Mathf.Max(clip ? clipLength : motion.danceSeconds, camera?.cameraSeconds ?? 0, music ? music.length : 0);
        }

        internal void Sample(float seconds, Camera camera)
        {
            if (graph.IsValid())
            {
                clipPlayer.SetTime(Math.Min(seconds, clipLength));
                graph.Evaluate(0);
            }
            else dance.Sample(seconds * 30);
            var root = animator.transform;
            if (shots != null)
            {
                shots.SetCamera(camera, seconds * 30, unit);
                var view = camera.transform;
                view.SetPositionAndRotation(root.position + root.rotation * view.position, root.rotation * view.rotation);
            }
            else
            {
                camera.fieldOfView = 34;
                camera.transform.SetPositionAndRotation(hips.position + root.forward * (38 * unit), root.rotation * Quaternion.Euler(0, 180, 0));
            }
            camera.nearClipPlane = .005f;
            camera.farClipPlane = Mathf.Max(100, unit * 4000);
        }

        public void Dispose()
        {
            if (graph.IsValid()) graph.Destroy();
        }
    }
}
