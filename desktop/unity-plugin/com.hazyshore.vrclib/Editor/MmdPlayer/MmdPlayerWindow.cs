using System;
using System.IO;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    public sealed class MmdPlayerWindow : EditorWindow
    {
        [SerializeField] Animator avatar;
        // Avatar build hooks can replace the Animator on the same GameObject during Play startup.
        [SerializeField] GameObject avatarOwner;
        [SerializeField] string motionPath, cameraPath;
        [SerializeField] AnimationClip clip;
        [SerializeField] AudioClip music;
        [SerializeField] bool useClip, loop;
        [SerializeField] bool playWithUnity = true;
        [SerializeField] bool startOnPlay;
        DancePreview preview;
        SceneDance scene;
        bool playing, audioStarted;
        float playhead;
        double origin;
        string error;
        float Duration => scene != null ? scene.Duration : preview.Duration;
        double Clock => scene != null ? Time.unscaledTimeAsDouble : EditorApplication.timeSinceStartup;

        // Unity 2022.3 exposes audio asset preview only through its editor AudioUtil.
        static readonly Type AudioUtil = typeof(AudioImporter).Assembly.GetType("UnityEditor.AudioUtil");
        static readonly MethodInfo PlayAudio = AudioUtil?.GetMethod("PlayPreviewClip",
            new[] { typeof(AudioClip), typeof(int), typeof(bool) });
        static readonly MethodInfo StopAudio = AudioUtil?.GetMethod("StopAllPreviewClips", Type.EmptyTypes);

        [MenuItem("VRC 素材库/MMD 本地播放器", priority = 8)]
        static void Open()
        {
            var window = GetWindow<MmdPlayerWindow>("MMD 本地播放器");
            window.minSize = new Vector2(380, 350);
            window.ResolveAvatar();
            if (!window.avatarOwner && Selection.activeGameObject)
                window.avatar = Selection.activeGameObject.GetComponentInParent<Animator>();
            window.RememberAvatar();
        }

        void RememberAvatar()
        {
            if (avatar) avatarOwner = avatar.gameObject;
        }

        void ResolveAvatar()
        {
            if (avatarOwner) avatar = avatarOwner.GetComponent<Animator>();
            else RememberAvatar();
        }

        void OnEnable()
        {
            EditorApplication.update += Tick;
            EditorApplication.playModeStateChanged += ModeChanged;
        }

        void OnDisable()
        {
            EditorApplication.delayCall -= StartAfterPlay;
            EditorApplication.update -= Tick;
            EditorApplication.playModeStateChanged -= ModeChanged;
            Clear();
        }

        void ModeChanged(PlayModeStateChange state)
        {
            if (state == PlayModeStateChange.ExitingEditMode)
            {
                RememberAvatar();
                if (playWithUnity && avatarOwner && avatarOwner.scene.IsValid()
                    && (useClip ? clip != null : !string.IsNullOrEmpty(motionPath)))
                    startOnPlay = true;
            }
            if (state == PlayModeStateChange.ExitingEditMode || state == PlayModeStateChange.ExitingPlayMode) Clear();
            if (state == PlayModeStateChange.EnteredPlayMode || state == PlayModeStateChange.EnteredEditMode) ResolveAvatar();
            if (state == PlayModeStateChange.EnteredPlayMode && startOnPlay)
                EditorApplication.delayCall += StartAfterPlay;
            if (state == PlayModeStateChange.EnteredEditMode) startOnPlay = false;
        }

        void StartAfterPlay()
        {
            if (!startOnPlay || !EditorApplication.isPlaying) return;
            startOnPlay = false;
            LoadPreview();
        }

        void EnterScenePlayback()
        {
            if (EditorApplication.isPlaying) { LoadPreview(); return; }
            RememberAvatar();
            if (!avatar || !avatar.isActiveAndEnabled || !avatar.gameObject.scene.IsValid())
            {
                error = "请从 Hierarchy 选择场景中已启用的角色 Animator。";
                return;
            }
            if (useClip ? !clip : !File.Exists(motionPath))
            {
                error = "请先选择有效的舞蹈文件。";
                return;
            }
            startOnPlay = true;
            EditorApplication.EnterPlaymode();
        }

        void StopSound()
        {
            if (audioStarted) StopAudio.Invoke(null, null);
            audioStarted = false;
        }

        void SetSound()
        {
            if (scene != null) { scene.SetSound(playhead, playing); return; }
            StopSound();
            if (!playing || !music || playhead >= music.length) return;
            int sample = Mathf.Clamp((int)(playhead * music.frequency), 0, music.samples - 1);
            PlayAudio.Invoke(null, new object[] { music, sample, false });
            audioStarted = true;
        }

        void Clear()
        {
            playing = false;
            StopSound();
            scene?.Dispose();
            scene = null;
            preview?.Dispose();
            preview = null;
            playhead = 0;
            error = null;
        }

        void LoadPreview()
        {
            Clear();
            try
            {
                ResolveAvatar();
                if (!avatar && avatarOwner) throw new InvalidOperationException($"角色「{avatarOwner.name}」上找不到 Animator。");
                if (!EditorApplication.isPlaying && music && (PlayAudio == null || StopAudio == null)) throw new NotSupportedException("此 Unity 版本缺少音频预览接口。");
                if (!useClip && string.IsNullOrEmpty(motionPath)) throw new ArgumentException("请选择舞蹈 VMD。");
                var motion = useClip ? null : VmdMotion.Read(motionPath);
                var camera = string.IsNullOrEmpty(cameraPath) ? null : VmdMotion.Read(cameraPath);
                if (EditorApplication.isPlaying)
                {
                    scene = new SceneDance(avatar, motion, useClip ? clip : null, camera, music, SceneFrame);
                    playing = true;
                    Seek(0);
                }
                else preview = new DancePreview(avatar, motion, useClip ? clip : null, camera, music);
            }
            catch (Exception e) { Clear(); error = e.Message; }
        }

        void Seek(float seconds)
        {
            playhead = seconds;
            origin = Clock - seconds;
            Sample();
            SetSound();
            Repaint();
        }

        void Tick()
        {
            if (!playing || preview == null) return;
            Advance();
        }

        void Sample()
        {
            if (scene != null) scene.Sample(playhead);
            else preview.Sample(playhead);
        }

        void SceneFrame()
        {
            if (scene == null) return;
            if (!scene.IsValid)
            {
                // Some preprocessors run in Start, after the first scene playback was created.
                bool replaced = !avatar && avatarOwner;
                Clear();
                ResolveAvatar();
                if (replaced && avatar && avatar.isActiveAndEnabled)
                {
                    startOnPlay = true;
                    EditorApplication.delayCall += StartAfterPlay;
                }
                Repaint();
                return;
            }
            if (playing) Advance();
            else Sample(); // Hold the paused pose after the avatar controller evaluates.
        }

        void Advance()
        {
            float elapsed = Mathf.Max(0, (float)(Clock - origin));
            if (elapsed >= Duration)
            {
                playing = loop && Duration > 0;
                Seek(playing ? elapsed % Duration : Duration);
                return;
            }
            playhead = elapsed;
            Sample();
            Repaint();
        }

        static string VmdField(string label, string path)
        {
            using (new EditorGUILayout.HorizontalScope())
            {
                Rect rect = EditorGUI.PrefixLabel(EditorGUILayout.GetControlRect(), new GUIContent(label));
                string text = string.IsNullOrEmpty(path) ? "选择或拖入 .vmd" : Path.GetFileName(path);
                if (GUI.Button(rect, new GUIContent(text, path), EditorStyles.popup))
                {
                    string file = EditorUtility.OpenFilePanel(label, string.IsNullOrEmpty(path) ? "" : Path.GetDirectoryName(path), "vmd");
                    if (file.Length > 0) { GUI.changed = true; path = file; }
                }
                var evt = Event.current;
                if (rect.Contains(evt.mousePosition) && (evt.type == EventType.DragUpdated || evt.type == EventType.DragPerform))
                {
                    var paths = DragAndDrop.paths;
                    if (paths.Length == 1 && string.Equals(Path.GetExtension(paths[0]), ".vmd", StringComparison.OrdinalIgnoreCase))
                    {
                        DragAndDrop.visualMode = DragAndDropVisualMode.Copy;
                        if (evt.type == EventType.DragPerform)
                        {
                            DragAndDrop.AcceptDrag();
                            path = Path.GetFullPath(paths[0]);
                            GUI.changed = true;
                        }
                        evt.Use();
                    }
                }
                using (new EditorGUI.DisabledScope(string.IsNullOrEmpty(path)))
                    if (GUILayout.Button("清除", GUILayout.Width(42))) { GUI.changed = true; path = null; }
            }
            return path;
        }

        void OnGUI()
        {
            bool inPlay = EditorApplication.isPlaying;
            using (new EditorGUI.DisabledScope(scene != null || (EditorApplication.isPlayingOrWillChangePlaymode && !inPlay)))
            {
                EditorGUI.BeginChangeCheck();
                EditorGUI.BeginChangeCheck();
                avatar = (Animator)EditorGUILayout.ObjectField("角色 Animator", avatar, typeof(Animator), true);
                if (EditorGUI.EndChangeCheck()) avatarOwner = avatar ? avatar.gameObject : null;
                useClip = EditorGUILayout.Popup("动作格式", useClip ? 1 : 0, new[] { "VMD", "AnimationClip" }) == 1;
                if (useClip) clip = (AnimationClip)EditorGUILayout.ObjectField("舞蹈动画", clip, typeof(AnimationClip), false);
                else motionPath = VmdField("舞蹈 VMD", motionPath);
                cameraPath = VmdField("镜头 VMD（可选）", cameraPath);
                music = (AudioClip)EditorGUILayout.ObjectField("音乐（可选）", music, typeof(AudioClip), false);
                if (EditorGUI.EndChangeCheck()) Clear();
                if (!inPlay) playWithUnity = EditorGUILayout.Toggle("随 Unity Play 开始", playWithUnity);
                using (new EditorGUILayout.HorizontalScope())
                {
                    if (!inPlay && GUILayout.Button(preview == null ? "载入预览" : "重新载入")) LoadPreview();
                    if (GUILayout.Button(inPlay ? "开始场景播放" : "进入 Play 并跳舞")) EnterScenePlayback();
                }
            }
            if (!string.IsNullOrEmpty(error)) EditorGUILayout.HelpBox(error, MessageType.Warning);
            if (scene != null)
            {
                EditorGUILayout.LabelField("场景播放中 · 在 Game 视图观看");
                if (GUILayout.Button("结束场景播放")) { Clear(); return; }
            }
            else if (preview != null)
            {
                Rect area = GUILayoutUtility.GetRect(10, 80, GUILayout.ExpandWidth(true), GUILayout.ExpandHeight(true));
                float width = Mathf.Min(area.width, area.height * 16 / 9);
                var view = new Rect(0, 0, width, width * 9 / 16) { center = area.center };
                preview.Draw(view);
            }
            else return;
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button(playing ? "暂停" : "播放", GUILayout.Width(60)))
                {
                    playing = !playing;
                    Seek(playing && playhead >= Duration ? 0 : playhead);
                }
                if (GUILayout.Button("回到开头", GUILayout.Width(72))) Seek(0);
                loop = GUILayout.Toggle(loop, "循环", GUILayout.Width(54));
                GUILayout.FlexibleSpace();
                GUILayout.Label($"{playhead:F2} / {Duration:F2} 秒");
            }
            EditorGUI.BeginChangeCheck();
            float time = GUILayout.HorizontalSlider(playhead, 0, Mathf.Max(.001f, Duration));
            if (EditorGUI.EndChangeCheck()) Seek(Mathf.Min(time, Duration));
        }
    }
}
