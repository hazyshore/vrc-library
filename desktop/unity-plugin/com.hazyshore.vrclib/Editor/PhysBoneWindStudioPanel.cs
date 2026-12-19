using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;
using Area = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Area;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable]
    internal sealed class PhysBoneWindStudioPanel
    {
        [SerializeField] GameObject subject;
        [SerializeField] PhysBoneWindStudioSession.Settings settings = new PhysBoneWindStudioSession.Settings();
        [SerializeField] bool startOnPlay;
        [SerializeField] bool windOn = true;
        [SerializeField] bool showDirection = true;
        [SerializeField] bool detailed;
        [SerializeField] bool showChains;
        [SerializeField] List<Component> overrideBones = new List<Component>();
        [SerializeField] List<Area> overrideAreas = new List<Area>();
        List<PhysBoneWind.Target> targets = new List<PhysBoneWind.Target>();
        Dictionary<Component, Area> assignment = new Dictionary<Component, Area>();
        PhysBoneWindStudioSession session;
        double lastFrame;
        string status;
        bool error;

        Action repaint;

        internal void Attach(GameObject model, Action repaintWindow)
        {
            repaint = repaintWindow;
            ChangeSubject(model);
            Scan();
        }

        internal void Detach(bool preservePendingStart = false)
        {
            if (!preservePendingStart) startOnPlay = false;
            EditorApplication.delayCall -= StartAfterPlay;
            Release();
            repaint = null;
        }

        internal void ModeChanged(PlayModeStateChange mode)
        {
            if (mode == PlayModeStateChange.EnteredPlayMode && startOnPlay)
                EditorApplication.delayCall += StartAfterPlay;
            if (mode == PlayModeStateChange.ExitingPlayMode || mode == PlayModeStateChange.EnteredEditMode)
            {
                startOnPlay = false;
                Release();
                Scan();
            }
            repaint?.Invoke();
        }

        void StartAfterPlay()
        {
            if (!startOnPlay || !EditorApplication.isPlaying) return;
            startOnPlay = false;
            StartSession();
        }

        internal void ChangeSubject(GameObject picked)
        {
            var descriptor = GetDescriptor(picked);
            var next = descriptor != null ? descriptor.gameObject : null;
            if (next == subject) return;
            startOnPlay = false;
            Release();
            subject = next;
            overrideBones.Clear();
            overrideAreas.Clear();
            status = null;
            Scan();
            SceneView.RepaintAll();
        }

        static Component GetDescriptor(GameObject model) =>
            model != null && !EditorUtility.IsPersistent(model) && model.scene.isLoaded
                ? PhysBoneMerge.AvatarDescriptor(model) : null;

        internal void Scan()
        {
            var descriptor = GetDescriptor(subject);
            targets = descriptor == null ? new List<PhysBoneWind.Target>()
                : PhysBoneWind.Scan(descriptor).Where(t => t.supportsMotion && t.bone.gameObject.activeInHierarchy).ToList();
            UpdateAssignment();
        }

        Area Assigned(PhysBoneWind.Target target)
        {
            int index = overrideBones.IndexOf(target.bone);
            return index >= 0 ? overrideAreas[index] : target.suggested;
        }

        void UpdateAssignment()
        {
            assignment = targets.Where(t => t.bone != null && Assigned(t) != Area.Off)
                .ToDictionary(t => t.bone, Assigned);
        }

        void SetArea(PhysBoneWind.Target target, Area area)
        {
            int index = overrideBones.IndexOf(target.bone);
            if (area == target.suggested)
            {
                if (index >= 0) { overrideBones.RemoveAt(index); overrideAreas.RemoveAt(index); }
            }
            else if (index >= 0) overrideAreas[index] = area;
            else { overrideBones.Add(target.bone); overrideAreas.Add(area); }
            UpdateAssignment();
        }

        void StartSession()
        {
            Release();
            try
            {
                var descriptor = GetDescriptor(subject);
                if (descriptor == null || !subject.activeInHierarchy)
                    throw new InvalidOperationException("请选择场景中启用的 Avatar。");
                Scan();
                session = new PhysBoneWindStudioSession(descriptor, assignment, settings.direction);
                windOn = true;
                lastFrame = Time.timeAsDouble;
                error = false;
                status = $"正在试吹 {session.JointCount} 个骨骼。";
            }
            catch (Exception ex)
            {
                status = ex.GetBaseException().Message;
                error = true;
            }
            repaint?.Invoke();
        }

        void Release()
        {
            if (session == null) return;
            session.Dispose();
            session = null;
            status = null;
        }

        internal void Tick()
        {
            if (session == null || !EditorApplication.isPlaying) return;
            if (!session.IsValid)
            {
                Release();
                repaint?.Invoke();
                return;
            }
            double now = Time.timeAsDouble;
            if (now <= lastFrame) return;
            session.Step(settings, windOn, (float)(now - lastFrame));
            lastFrame = now;
        }

        internal void Draw()
        {
            if (status != null) EditorGUILayout.HelpBox(status, error ? MessageType.Error : MessageType.Info);
            if (subject == null)
            {
                EditorGUILayout.HelpBox("请选择要拍照的 Avatar。",
                    MessageType.Info);
                return;
            }

            bool playing = EditorApplication.isPlaying;
            using (new EditorGUILayout.HorizontalScope())
            {
                EditorGUILayout.LabelField($"受风 PhysBone · 头发 {assignment.Count(p => p.Value == Area.Hair)} · 衣摆 {assignment.Count(p => p.Value == Area.Clothes)}",
                    EditorStyles.miniLabel);
                if (session == null && GUILayout.Button("重新扫描", GUILayout.Width(76f))) Scan();
            }

            showChains = EditorGUILayout.Foldout(showChains, "选择受风骨链", true);
            if (showChains)
            {
                using var disabled = new EditorGUI.DisabledScope(session != null);
                foreach (var target in targets)
                {
                    if (target.bone == null || target.root == null) continue;
                    var oldArea = Assigned(target);
                    var label = new GUIContent(target.root.name, AnimationUtility.CalculateTransformPath(target.root, subject.transform));
                    var area = (Area)EditorGUILayout.Popup(label, (int)oldArea, new[] { "不受风", "头发", "衣摆" });
                    if (area != oldArea) SetArea(target, area);
                }
            }
            EditorGUI.BeginChangeCheck();
            EditorGUILayout.Space(5);
            EditorGUILayout.LabelField("风", EditorStyles.boldLabel);
            settings.direction = EditorGUILayout.Slider("水平方向（°）", settings.direction, -180f, 180f);
            settings.strength = EditorGUILayout.Slider("风力", settings.strength, 0f, 1f);
            settings.gust = EditorGUILayout.Slider("阵风起伏", settings.gust, 0f, 1f);
            settings.period = EditorGUILayout.Slider("阵风周期（秒）", settings.period, 1f, 12f);
            showDirection = EditorGUILayout.Toggle("Scene 显示风向", showDirection);

            detailed = EditorGUILayout.Foldout(detailed, "精调发束和衣摆", true);
            if (detailed)
            {
                settings.rise = EditorGUILayout.Slider("起风时间（秒）", settings.rise, 0.15f, 3f);
                settings.settle = EditorGUILayout.Slider("停风回落（秒）", settings.settle, 0.15f, 3f);
                settings.hairWeight = EditorGUILayout.Slider("头发响应", settings.hairWeight, 0f, 1.5f);
                settings.clothesWeight = EditorGUILayout.Slider("衣摆响应", settings.clothesWeight, 0f, 1.5f);
                settings.clothesLag = EditorGUILayout.Slider("衣摆延迟（秒）", settings.clothesLag, 0f, 0.85f);
                if (GUILayout.Button("恢复默认参数")) settings = new PhysBoneWindStudioSession.Settings();
            }
            if (EditorGUI.EndChangeCheck()) SceneView.RepaintAll();

            EditorGUILayout.Space(8);
            if (session != null)
            {
                using var row = new EditorGUILayout.HorizontalScope();
                if (GUILayout.Button(windOn ? "停风并回落" : "重新起风", GUILayout.Height(28f))) windOn = !windOn;
                if (GUILayout.Button("结束预览", GUILayout.Height(28f))) Release();
            }
            else
            {
                using var disabled = new EditorGUI.DisabledScope(assignment.Count == 0 ||
                    (!playing && EditorApplication.isPlayingOrWillChangePlaymode));
                if (GUILayout.Button(playing ? "开始试吹" : "进入 Play 并试吹", GUILayout.Height(28f)))
                {
                    if (playing) StartSession();
                    else
                    {
                        startOnPlay = true;
                        EditorApplication.EnterPlaymode();
                    }
                }
            }
        }

        internal void DrawDirection()
        {
            if (!showDirection || subject == null || Event.current.type != EventType.Repaint) return;
            var position = subject.transform.TransformPoint(new Vector3(0f, 1f, 0f));
            var direction = subject.transform.rotation * Quaternion.Euler(0f, 180f + settings.direction, 0f);
            using var scope = new Handles.DrawingScope(new Color(0.19f, 0.85f, 0.94f, 0.85f));
            Handles.ArrowHandleCap(0, position, direction, 0.32f + 0.32f * settings.strength, EventType.Repaint);
        }
    }
}
