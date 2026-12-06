using System;
using System.Collections.Generic;
using System.Text;
using UnityEditor;
using UnityEngine;
using UnityEngine.LowLevel;
using UnityEngine.PlayerLoop;
using UnityEngine.SceneManagement;
using Object = UnityEngine.Object;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    // Installed for this performance only, between Mecanim evaluation and script LateUpdate.
    internal sealed class SceneDance : IDisposable
    {
        readonly Animator avatar;
        readonly AnimatorCullingMode originalCulling;
        readonly Action tick;
        readonly List<(Transform bone, Vector3 position, Quaternion rotation)> rest = new List<(Transform, Vector3, Quaternion)>();
        readonly List<(SkinnedMeshRenderer mesh, int index, float weight)> shapes = new List<(SkinnedMeshRenderer, int, float)>();
        AnimationClip restoreClip;
        GameObject stage;
        DancePlayback playback;
        Camera camera;
        AudioSource audio;
        bool installed;
        internal float Duration => playback.Duration;
        internal bool IsValid => avatar && avatar.isActiveAndEnabled && stage;

        internal SceneDance(Animator avatar, VmdMotion motion, AnimationClip clip, VmdMotion shots, AudioClip music, Action tick)
        {
            DancePlayback.Validate(avatar, motion, clip, shots);
            if (!Application.isPlaying || !avatar.gameObject.scene.IsValid() || !avatar.isActiveAndEnabled)
                throw new ArgumentException("请选中播放场景里已启用的角色 Animator。");
            if (!avatar.hasTransformHierarchy && !clip)
                throw new ArgumentException("播放 VMD 需要可访问的骨骼，请在模型导入设置中关闭 Optimize Game Objects。");
            this.avatar = avatar;
            this.tick = tick;
            originalCulling = avatar.cullingMode;
            for (int i = 0; i < (int)HumanBodyBones.LastBone; i++)
            {
                var bone = avatar.GetBoneTransform((HumanBodyBones)i);
                if (bone) rest.Add((bone, bone.localPosition, bone.localRotation));
            }
            try
            {
                if (clip) CaptureClipBindings(clip);
                else
                {
                    foreach (var mesh in avatar.GetComponentsInChildren<SkinnedMeshRenderer>(true))
                    {
                        if (!mesh.sharedMesh) continue;
                        for (int i = 0; i < mesh.sharedMesh.blendShapeCount; i++)
                            if (motion.expressions.ContainsKey(mesh.sharedMesh.GetBlendShapeName(i).Normalize(NormalizationForm.FormKC)))
                                shapes.Add((mesh, i, mesh.GetBlendShapeWeight(i)));
                    }
                }
                stage = new GameObject("MMD 场景播放") { hideFlags = HideFlags.DontSave };
                SceneManager.MoveGameObjectToScene(stage, avatar.gameObject.scene);
                var main = Camera.main;
                float depth = 0;
                foreach (var other in Camera.allCameras)
                    if (!other.targetTexture && other.targetDisplay == 0) depth = Mathf.Max(depth, other.depth);
                camera = stage.AddComponent<Camera>();
                if (main) camera.CopyFrom(main);
                camera.targetTexture = null;
                camera.targetDisplay = 0;
                camera.rect = new Rect(0, 0, 1, 1);
                camera.depth = depth + 1;
                camera.clearFlags = CameraClearFlags.Skybox;
                camera.orthographic = false;
                if (music)
                {
                    audio = stage.AddComponent<AudioSource>();
                    audio.playOnAwake = false;
                    audio.clip = music;
                    audio.spatialBlend = 0;
                    if (!Array.Exists(Object.FindObjectsOfType<AudioListener>(), l => l.isActiveAndEnabled))
                        stage.AddComponent<AudioListener>();
                }
                avatar.cullingMode = AnimatorCullingMode.AlwaysAnimate;
                playback = new DancePlayback(avatar, motion, clip, shots, music);
                Sample(0);
                var loop = PlayerLoop.GetCurrentPlayerLoop();
                if (!UpdateLoop(ref loop, true)) throw new InvalidOperationException("无法接入当前工程的动画更新循环。");
                PlayerLoop.SetPlayerLoop(loop);
                installed = true;
            }
            catch { Dispose(); throw; }
        }

        void CaptureClipBindings(AnimationClip clip)
        {
            // A generic clip can also animate object activation, scale or material references.
            restoreClip = new AnimationClip { hideFlags = HideFlags.HideAndDontSave };
            foreach (var binding in AnimationUtility.GetCurveBindings(clip))
                if (binding.type != typeof(Animator) && AnimationUtility.GetFloatValue(avatar.gameObject, binding, out var value))
                    AnimationUtility.SetEditorCurve(restoreClip, binding, AnimationCurve.Constant(0, 1, value));
            foreach (var binding in AnimationUtility.GetObjectReferenceCurveBindings(clip))
                if (AnimationUtility.GetObjectReferenceValue(avatar.gameObject, binding, out var value))
                    AnimationUtility.SetObjectReferenceCurve(restoreClip, binding, new[] { new ObjectReferenceKeyframe { value = value } });
        }

        bool UpdateLoop(ref PlayerLoopSystem loop, bool add)
        {
            var systems = loop.subSystemList;
            if (systems == null) return false;
            for (int i = 0; i < systems.Length; i++)
            {
                if (add && systems[i].type == typeof(PreLateUpdate.ScriptRunBehaviourLateUpdate))
                {
                    Array.Resize(ref systems, systems.Length + 1);
                    Array.Copy(systems, i, systems, i + 1, systems.Length - i - 1);
                    systems[i] = new PlayerLoopSystem { type = typeof(SceneDance), updateDelegate = tick.Invoke };
                    loop.subSystemList = systems;
                    return true;
                }
                if (!add && systems[i].type == typeof(SceneDance) && systems[i].updateDelegate == tick.Invoke)
                {
                    Array.Copy(systems, i + 1, systems, i, systems.Length - i - 1);
                    Array.Resize(ref systems, systems.Length - 1);
                    loop.subSystemList = systems;
                    return true;
                }
                if (UpdateLoop(ref systems[i], add)) return true;
            }
            return false;
        }

        internal void Sample(float seconds) => playback.Sample(seconds, camera);

        internal void SetSound(float seconds, bool playing)
        {
            if (!audio) return;
            audio.Stop();
            if (!playing || seconds >= audio.clip.length) return;
            audio.timeSamples = Mathf.Clamp((int)(seconds * audio.clip.frequency), 0, audio.clip.samples - 1);
            audio.Play();
        }

        public void Dispose()
        {
            if (installed)
            {
                var loop = PlayerLoop.GetCurrentPlayerLoop();
                if (UpdateLoop(ref loop, false)) PlayerLoop.SetPlayerLoop(loop);
                installed = false;
            }
            playback?.Dispose();
            if (stage) Object.DestroyImmediate(stage);
            if (avatar) avatar.cullingMode = originalCulling;
            if (restoreClip)
            {
                if (avatar && !restoreClip.empty) restoreClip.SampleAnimation(avatar.gameObject, 0);
                Object.DestroyImmediate(restoreClip);
            }
            foreach (var saved in rest)
                if (saved.bone) saved.bone.SetLocalPositionAndRotation(saved.position, saved.rotation);
            foreach (var saved in shapes)
                if (saved.mesh && saved.mesh.sharedMesh && saved.index < saved.mesh.sharedMesh.blendShapeCount)
                    saved.mesh.SetBlendShapeWeight(saved.index, saved.weight);
        }
    }
}
