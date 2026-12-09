using System;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    internal sealed class DancePreview : IDisposable
    {
        PreviewRenderUtility render;
        DancePlayback playback;
        AudioSource audio;
        bool listening;
        // Edit mode uses the editor listener, which is separate from scene AudioListener components.
        static readonly MethodInfo SetListener = typeof(AudioImporter).Assembly.GetType("UnityEditor.AudioUtil")
            ?.GetMethod("SetListenerTransform", BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic);
        internal float Duration => playback.Duration;

        internal DancePreview(Animator source, VmdMotion motion, AnimationClip clip, VmdMotion camera, AudioClip music)
        {
            DancePlayback.Validate(source, motion, clip, camera);
            try
            {
                render = new PreviewRenderUtility();
                var stage = new GameObject("MMD Preview") { hideFlags = HideFlags.HideAndDontSave };
                stage.SetActive(false);
                render.AddSingleGO(stage);
                audio = DancePlayback.CreateAudio(stage, music);
                var model = UnityEngine.Object.Instantiate(source.gameObject, stage.transform, false);
                model.transform.SetLocalPositionAndRotation(Vector3.zero, Quaternion.identity);
                model.transform.localScale = source.transform.lossyScale;
                var animator = model.GetComponent<Animator>();
                foreach (var behaviour in model.GetComponentsInChildren<Behaviour>(true))
                    if (behaviour) behaviour.enabled = behaviour == animator;
                foreach (var sourceAudio in model.GetComponentsInChildren<AudioSource>(true)) sourceAudio.playOnAwake = false;
                animator.runtimeAnimatorController = null;
                animator.cullingMode = AnimatorCullingMode.AlwaysAnimate;
                model.SetActive(true);
                stage.SetActive(true);
                if (!animator.hasTransformHierarchy) AnimatorUtility.DeoptimizeTransformHierarchy(model);
                playback = new DancePlayback(animator, motion, clip, camera, music);
                render.ambientColor = new Color(.55f, .55f, .55f);
                render.lights[0].intensity = 1.15f;
                render.lights[0].transform.rotation = Quaternion.Euler(35, 145, 0);
                render.lights[1].intensity = .75f;
                render.camera.clearFlags = CameraClearFlags.SolidColor;
                render.camera.backgroundColor = new Color(.17f, .18f, .20f);
                Sample(0);
            }
            catch
            {
                Dispose();
                throw;
            }
        }

        internal void Sample(float seconds)
        {
            playback.Sample(seconds, render.camera);
            if (listening && seconds >= audio.clip.length) ReleaseListener();
        }

        internal void SetSound(float seconds, bool playing, float speed)
        {
            if (audio && playing && seconds < audio.clip.length)
            {
                SetListener?.Invoke(null, new object[] { audio.transform });
                listening = SetListener != null;
            }
            else ReleaseListener();
            DancePlayback.SetSound(audio, seconds, playing, speed);
        }

        void ReleaseListener()
        {
            if (!listening) return;
            Transform original = null;
            foreach (SceneView view in SceneView.sceneViews)
                if (view && view.audioPlay && view.camera) { original = view.camera.transform; break; }
            SetListener.Invoke(null, new object[] { original });
            listening = false;
        }

        internal void Draw(Rect rect)
        {
            if (Event.current.type != EventType.Repaint || rect.width < 2 || rect.height < 2) return;
            render.BeginPreview(rect, GUIStyle.none);
            try { render.Render(); }
            finally { GUI.DrawTexture(rect, render.EndPreview(), ScaleMode.StretchToFill, false); }
        }

        public void Dispose()
        {
            ReleaseListener();
            playback?.Dispose();
            render?.Cleanup();
            render = null;
        }
    }
}
