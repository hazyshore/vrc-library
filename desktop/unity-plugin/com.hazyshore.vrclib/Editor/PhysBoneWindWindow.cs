using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;
using Area = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Area;
using Target = Hazyshore.VrcLibrary.Editor.PhysBoneWind.Target;
using Tuning = Hazyshore.VrcLibrary.Editor.PhysBoneWindSettings.Tuning;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PhysBoneWindWindow : EditorWindow
    {
        [SerializeField] int tab;
        [SerializeField] int avatarMode;
        [SerializeField] PhysBoneWindStudioPanel studio = new PhysBoneWindStudioPanel();
        [SerializeField] GameObject avatarObject;
        [SerializeField] GameObject sceneSource;
        [SerializeField] GameObject sceneSubject;
        [SerializeField] Vector3 avatarPosition = Vector3.up;
        [SerializeField] Vector3 scenePosition = Vector3.up;
        [SerializeField] Vector3 sceneAngles;
        [SerializeField] Tuning avatarTuning = new Tuning { contactWind = true };
        [SerializeField] Tuning sceneTuning = new Tuning { scenePortrait = true, push = 0.045f };
        [SerializeField] List<Component> assigned = new List<Component>();
        [SerializeField] List<Area> categories = new List<Area>();
        [SerializeField] bool showChains;
        [SerializeField] bool showMotionStudy;
        [SerializeField] bool recordWindPhases = true;
        [SerializeField] float previewPower = 0.65f;
        [SerializeField] float previewAngle;
        [SerializeField] bool previewFromBack;
        [SerializeField] bool showSceneWind = true;
        [SerializeField] bool showSceneWindHandles = true;
        Vector2 scroll;
        Vector2 studioScroll;
        Component avatar;
        List<Target> targets = new List<Target>();
        PhysBoneWind.Installation installed;
        string message;
        MessageType messageType;
        GameObject preview;
        double previewStart;
        float previewPark;
        Dictionary<Area, PhysBonePhotoRig.SamplePoint[]> previewSamples;
        Dictionary<Component, Area> previewAssignment;
        double? releaseStart;
        float[] releaseOffsets;
        PhysBoneWindSettings sceneSettings;
        PhysBoneSceneWindPreview scenePreview;
        double sceneUpdateDue = -1;
        Vector3 observedScenePosition;
        Quaternion observedSceneRotation;
        Matrix4x4 observedSubjectPose;
        Component observedSubject;
        bool sceneHandleHeld;
        bool ShowingStudio => tab == 0 && avatarMode == 1;

        [MenuItem("VRC 素材库/PhysBone 风场", priority = 7)]
        static void Open()
        {
            var window = GetWindow<PhysBoneWindWindow>("拍照风源");
            var picked = Selection.activeGameObject;
            if (picked != null && !EditorUtility.IsPersistent(picked))
            {
                var source = picked.GetComponentInParent<Animator>();
                if (source != null && PhysBoneSceneWind.Read(source.gameObject) != null)
                {
                    window.SwitchTab(1);
                    window.SelectSceneSource(source.gameObject);
                }
                else if (PhysBoneMerge.AvatarDescriptor(picked) != null)
                {
                    window.SwitchTab(0);
                    window.SelectAvatar(picked);
                }
            }
            window.Show();
        }

        void OnEnable()
        {
            minSize = new Vector2(430f, 410f);
            SceneView.duringSceneGui += DrawScene;
            EditorApplication.playModeStateChanged += PlayModeChanged;
            EditorApplication.update += Tick;
            Undo.undoRedoPerformed += Reload;
            Refresh(false);
            if (ShowingStudio) studio.Attach(avatarObject, Repaint);
            if (sceneSource != null) ReadSceneSource(true);
        }

        void OnDisable()
        {
            StopPreview();
            studio.Detach(true);
            RestoreScenePreview();
            if (!EditorApplication.isPlayingOrWillChangePlaymode && !EditorApplication.isCompiling) FlushSceneUpdate();
            SceneView.duringSceneGui -= DrawScene;
            EditorApplication.playModeStateChanged -= PlayModeChanged;
            EditorApplication.update -= Tick;
            Undo.undoRedoPerformed -= Reload;
        }

        void PlayModeChanged(PlayModeStateChange change)
        {
            if (change == PlayModeStateChange.ExitingEditMode) FlushSceneUpdate();
            if (change == PlayModeStateChange.ExitingPlayMode)
            {
                StopPreview();
                RestoreScenePreview();
            }
            if (change == PlayModeStateChange.EnteredPlayMode || change == PlayModeStateChange.EnteredEditMode)
            {
                Refresh(false);
                if (sceneSource != null) ReadSceneSource(false);
            }
            if (ShowingStudio) studio.ModeChanged(change);
            Repaint();
        }

        void OnHierarchyChange()
        {
            if (!EditorApplication.isPlayingOrWillChangePlaymode)
            {
                Refresh(false);
                if (ShowingStudio) studio.Scan();
            }
            Repaint();
        }

        void Reload()
        {
            sceneUpdateDue = -1;
            Refresh(true);
            if (ShowingStudio) studio.Scan();
            if (sceneSource != null) ReadSceneSource(false);
            Repaint();
        }

        void OnSelectionChange()
        {
            if (tab != 1 || Selection.activeGameObject == null) return;
            var animator = Selection.activeGameObject.GetComponentInParent<Animator>();
            if (animator != null && animator.gameObject != sceneSource &&
                PhysBoneSceneWind.Read(animator.gameObject) != null)
            {
                SelectSceneSource(animator.gameObject);
                Repaint();
            }
        }

        void SelectAvatar(GameObject picked)
        {
            var descriptor = picked != null && !EditorUtility.IsPersistent(picked) && picked.scene.IsValid()
                ? PhysBoneMerge.AvatarDescriptor(picked) : null;
            var next = descriptor != null ? descriptor.gameObject : null;
            if (next == avatarObject) return;
            StopPreview();
            avatarObject = next;
            Refresh(true);
            if (ShowingStudio) studio.ChangeSubject(avatarObject);
        }

        void Refresh(bool readSettings)
        {
            avatar = avatarObject != null ? PhysBoneMerge.AvatarDescriptor(avatarObject) : null;
            targets = avatar != null ? PhysBoneWind.Scan(avatar) : new List<Target>();
            installed = avatar != null && !EditorApplication.isPlaying ? PhysBoneWind.Find(avatar) : null;
            if (!readSettings || avatar == null) return;
            assigned.Clear();
            categories.Clear();
            if (installed?.settings.schema == PhysBoneContactWind.Schema)
            {
                avatarPosition = installed.source.transform.localPosition;
                avatarTuning = installed.settings.tuning.Copy();
                foreach (var (bone, area) in PhysBoneContactWind.ReadAssignments(avatar, installed.settings))
                    SetArea(bone, area);
            }
            else if (installed != null && PhysBonePhotoRig.UsesPhotoHierarchy(installed.settings.schema))
            {
                avatarPosition = installed.source.transform.localPosition;
                avatarTuning = installed.settings.tuning.Copy();
                foreach (var target in targets)
                    foreach (var area in PhysBonePhotoRig.Areas)
                    {
                        var plane = installed.source.transform.Find(PhysBonePhotoRig.Plane(area));
                        if (plane != null && PhysBoneWind.Linked(target.bone, plane.GetComponent(PhysBoneWind.ColliderType)))
                            SetArea(target.bone, area);
                    }
            }
            else
            {
                avatarTuning = installed?.settings.tuning.Copy() ?? new Tuning { contactWind = true };
                Suggest();
                if (installed?.legacy != null)
                    foreach (var target in targets.Where(t => PhysBoneWind.Linked(t.bone, installed.legacy)))
                        SetArea(target.bone, target.suggested == Area.Off ? Area.Hair : target.suggested);
                Center();
            }
            SceneView.RepaintAll();
        }

        void SelectSceneSource(GameObject picked)
        {
            if (sceneSource == picked && sceneSettings != null) return;
            if (!EditorApplication.isPlayingOrWillChangePlaymode) FlushSceneUpdate();
            RestoreScenePreview();
            sceneSource = picked;
            ReadSceneSource(true);
        }

        void ReadSceneSource(bool migrateGuides)
        {
            sceneSettings = PhysBoneSceneWind.Read(sceneSource);
            if (sceneSettings == null) return;
            scenePosition = sceneSource.transform.position;
            sceneAngles = sceneSource.transform.eulerAngles;
            sceneTuning = sceneSettings.tuning.Copy();
            if (sceneTuning.scenePortrait) sceneSubject = PhysBoneSceneWind.PortraitSubject(sceneSource);
            ObserveScenePose();
            if (migrateGuides && !EditorApplication.isPlayingOrWillChangePlaymode && !HasSceneGuides)
                QueueSceneUpdate();
            SceneView.RepaintAll();
        }

        bool HasSceneGuides => sceneSettings?.sceneGuides?.Length > 0;

        Component SceneSubject() => sceneSubject != null && !EditorUtility.IsPersistent(sceneSubject)
            ? PhysBoneMerge.AvatarDescriptor(sceneSubject) : avatar;

        void ObserveScenePose()
        {
            observedScenePosition = sceneSource.transform.position;
            observedSceneRotation = sceneSource.transform.rotation;
            observedSubject = SceneSubject();
            if (observedSubject != null) observedSubjectPose = observedSubject.transform.localToWorldMatrix;
        }

        void QueueSceneUpdate()
        {
            SceneView.RepaintAll();
            if (sceneSource == null || sceneSettings == null) return;
            if (EditorApplication.isPlaying)
            {
                if (!HasSceneGuides) return;
                double now = Time.timeAsDouble;
                scenePreview ??= new PhysBoneSceneWindPreview(sceneSource, sceneSettings.sceneGuides, now);
                scenePreview.SetTuning(sceneTuning);
                sceneSource.transform.SetPositionAndRotation(scenePosition, Quaternion.Euler(0f, sceneAngles.y, 0f));
                ObserveScenePose();
                return;
            }
            sceneUpdateDue = EditorApplication.timeSinceStartup + 0.25d;
            Repaint();
        }

        void Tick()
        {
            if (ShowingStudio) studio.Tick();
            TickSceneWind();
        }

        void TickSceneWind()
        {
            if (sceneSource == null || sceneSettings == null) return;
            if (EditorApplication.isPlaying)
            {
                scenePreview?.Tick(Time.timeAsDouble);
                if (tab == 1 && showSceneWind) SceneView.RepaintAll();
            }
            if (tab != 1 && sceneUpdateDue < 0d) return;
            if (observedScenePosition != sceneSource.transform.position ||
                Mathf.Abs(Quaternion.Dot(observedSceneRotation, sceneSource.transform.rotation)) < 0.9999999f)
            {
                scenePosition = sceneSource.transform.position;
                sceneAngles = sceneSource.transform.eulerAngles;
                ObserveScenePose();
                if (!EditorApplication.isPlayingOrWillChangePlaymode) QueueSceneUpdate();
                Repaint();
            }
            if (EditorApplication.isPlayingOrWillChangePlaymode || EditorApplication.isCompiling) return;

            var subject = SceneSubject();
            if (sceneTuning.scenePortrait && subject != null && (observedSubject != subject ||
                observedSubjectPose != subject.transform.localToWorldMatrix))
            {
                ObserveScenePose();
                QueueSceneUpdate();
            }
            if (!sceneHandleHeld && sceneUpdateDue >= 0d && EditorApplication.timeSinceStartup >= sceneUpdateDue)
                FlushSceneUpdate();
        }

        void FlushSceneUpdate()
        {
            if (sceneUpdateDue < 0d || EditorApplication.isPlaying) return;
            sceneUpdateDue = -1;
            if (sceneSource == null || sceneSettings == null) return;
            var subject = SceneSubject();
            if (sceneTuning.scenePortrait && subject == null)
            {
                message = "选择拍照对象后会自动更新风场。";
                messageType = MessageType.Warning;
                Repaint();
                return;
            }
            Run(() =>
            {
                PhysBoneSceneWind.Apply(sceneSource, scenePosition, Quaternion.Euler(0f, sceneAngles.y, 0f),
                    sceneTuning, subject);
                sceneSettings = PhysBoneSceneWind.Read(sceneSource);
                ObserveScenePose();
            }, null);
            SceneView.RepaintAll();
            Repaint();
        }

        void RestoreScenePreview()
        {
            scenePreview?.Restore();
            scenePreview = null;
        }

        Area Assigned(Component component)
        {
            int i = assigned.IndexOf(component);
            return i < 0 ? Area.Off : categories[i];
        }

        void SetArea(Component component, Area area)
        {
            int i = assigned.IndexOf(component);
            if (i >= 0)
            {
                if (area != Area.Off) categories[i] = area;
                else { assigned.RemoveAt(i); categories.RemoveAt(i); }
            }
            else if (area != Area.Off)
            {
                assigned.Add(component);
                categories.Add(area);
            }
        }

        bool Available(Target target) => avatarTuning.contactWind ? target.supportsMotion : target.usable;

        Dictionary<Component, Area> Assignments(bool forMotion = false) =>
            targets.Where(t => (forMotion ? t.supportsMotion : Available(t)) && Assigned(t.bone) != Area.Off)
                .ToDictionary(t => t.bone, t => Assigned(t.bone));

        void Suggest()
        {
            foreach (var target in targets)
                SetArea(target.bone, Available(target) ? target.suggested : Area.Off);
        }

        void Center()
        {
            var points = targets.Where(t => Available(t) && Assigned(t.bone) != Area.Off)
                .SelectMany(t => t.segments).Distinct().Select(t => avatar.transform.InverseTransformPoint(t.position)).ToArray();
            avatarPosition = points.Length > 0 ? points.Aggregate(Vector3.zero, (sum, p) => sum + p) / points.Length : Vector3.up;
            SceneView.RepaintAll();
        }

        void OnGUI()
        {
            SwitchTab(GUILayout.Toolbar(tab, new[] { "Avatar 风源", "固定场景风源" }));
            if (message != null) EditorGUILayout.HelpBox(message, messageType);
            var missing = PhysBoneWind.DependencyError(false);
            if (missing != null)
            {
                EditorGUILayout.HelpBox(missing, MessageType.Info);
                return;
            }

            if (tab == 0)
            {
                SwitchAvatarMode(GUILayout.Toolbar(avatarMode, new[] { "VRChat 模型", "Unity 拍照" }));
                var picked = (GameObject)EditorGUILayout.ObjectField("场景中的 Avatar", avatarObject, typeof(GameObject), true);
                if (picked != avatarObject) SelectAvatar(picked);
            }
            using var view = new EditorGUILayout.ScrollViewScope(ShowingStudio ? studioScroll : scroll);
            if (ShowingStudio) studioScroll = view.scrollPosition;
            else scroll = view.scrollPosition;
            EditorGUI.BeginChangeCheck();
            if (ShowingStudio) studio.Draw();
            else if (tab == 0) DrawAvatar();
            else DrawWorld();
            if (EditorGUI.EndChangeCheck()) SceneView.RepaintAll();
        }

        void SwitchTab(int next)
        {
            if (tab == next) return;
            if (ShowingStudio) studio.Detach();
            StopPreview();
            if (tab == 1)
            {
                FlushSceneUpdate();
                RestoreScenePreview();
                if (sceneSource != null) ReadSceneSource(false);
            }
            tab = next;
            if (ShowingStudio) studio.Attach(avatarObject, Repaint);
            message = null;
            SceneView.RepaintAll();
        }

        void SwitchAvatarMode(int next)
        {
            if (avatarMode == next) return;
            if (ShowingStudio) studio.Detach();
            StopPreview();
            avatarMode = next;
            if (ShowingStudio) studio.Attach(avatarObject, Repaint);
            message = null;
            SceneView.RepaintAll();
        }

        void DrawAvatar()
        {
            if (avatar == null) return;
            avatarTuning.contactWind = EditorGUILayout.Popup("Avatar 方案", avatarTuning.contactWind ? 0 : 1,
                new[] { "接触感应自然风", "碰撞风源" }) == 0;
            avatarTuning.syncAvatarParameters = !EditorGUILayout.Toggle(
                new GUIContent("不同步参数", "本地表情菜单仍可控制风源，同步参数占用为 0 bit。"),
                !avatarTuning.syncAvatarParameters);
            using (new EditorGUILayout.HorizontalScope())
            {
                EditorGUILayout.LabelField($"受风范围 · 头发 {targets.Count(t => Assigned(t.bone) == Area.Hair)} · 衣服 {targets.Count(t => Assigned(t.bone) == Area.Clothes)}", EditorStyles.boldLabel);
                if (GUILayout.Button("按模型推荐", GUILayout.Width(90f))) { Suggest(); Center(); }
            }
            showChains = EditorGUILayout.Foldout(showChains, "选择参与受风的 PhysBone", true);
            if (showChains)
            {
                foreach (var target in targets)
                {
                    bool available = Available(target);
                    using var off = new EditorGUI.DisabledScope(!available);
                    string path = AnimationUtility.CalculateTransformPath(target.root, avatar.transform);
                    string note = !available ? (avatarTuning.contactWind ? " · 无可用骨链" : " · 无有效碰撞")
                        : !target.bone.gameObject.activeInHierarchy ? " · 隐藏" : "";
                    var value = EditorGUILayout.Popup(new GUIContent(target.root.name + note, path),
                        (int)Assigned(target.bone), new[] { "不受风", "头发", "衣服" });
                    SetArea(target.bone, (Area)value);
                }
            }
            avatarPosition = EditorGUILayout.Vector3Field("风源位置（Avatar 局部）", avatarPosition);
            avatarTuning.directionRange = EditorGUILayout.Slider("游戏内风向范围（±°）", avatarTuning.directionRange, 15f, 180f);
            EditorGUILayout.LabelField("默认从正面水平吹，可在游戏里偏转或切到背面。", EditorStyles.wordWrappedMiniLabel);
            avatarTuning.range = EditorGUILayout.Slider("固定后有效半径", avatarTuning.range,
                avatarTuning.contactWind ? 0.7f : 0.4f, 3f);
            if (!avatarTuning.contactWind)
            {
                avatarTuning.push = EditorGUILayout.Slider("飘动幅度", avatarTuning.push, 0.005f, 0.045f);
                avatarTuning.interval = EditorGUILayout.Slider("阵风周期（秒）", avatarTuning.interval, 1f, 12f);
                avatarTuning.hairTrim = EditorGUILayout.Slider("头发接触微调", avatarTuning.hairTrim, -0.02f, 0.008f);
                avatarTuning.clothesTrim = EditorGUILayout.Slider("衣服接触微调", avatarTuning.clothesTrim, -0.02f, 0.008f);
            }
            if (GUILayout.Button("根据头发和衣服居中")) Center();

            if (EditorApplication.isPlaying)
            {
                if (avatarTuning.contactWind)
                {
                    EditorGUILayout.LabelField("用骨骼自然风试拍副本观看三阶段动作，或在已配置的 Animator 内测试风力和固定开关。", EditorStyles.wordWrappedLabel);
                    return;
                }
                previewPower = EditorGUILayout.Slider("预览风力", previewPower, 0f, 1f);
                previewFromBack = EditorGUILayout.Toggle("预览从背后吹", previewFromBack);
                previewAngle = EditorGUILayout.Slider("预览风向偏转", previewAngle,
                    -avatarTuning.directionRange, avatarTuning.directionRange);
                avatarTuning.gust = EditorGUILayout.Toggle("预览阵风", avatarTuning.gust);
                using var row = new EditorGUILayout.HorizontalScope();
                if (GUILayout.Button(preview == null ? "开始试吹" : "重新校准并试吹"))
                    Run(StartPreview, "正在预览，退出 Play 模式后可安装。");
                if (preview != null && GUILayout.Button("停止试吹")) ReleasePreview();
                return;
            }

            var error = avatarTuning.contactWind ? PhysBoneContactWind.DependencyError() : PhysBonePhotoRig.MissingDependency();
            if (error != null) EditorGUILayout.HelpBox(error, MessageType.Info);
            else
            {
                int bits = avatarTuning.contactWind ? PhysBoneContactWind.ParameterBits : PhysBonePhotoRig.ParameterBits;
                string budget = avatarTuning.syncAvatarParameters
                    ? $"占用 {bits} bit 同步参数。"
                    : "占用 0 bit 同步参数。风源控制只在本地生效。";
                string range = avatarTuning.contactWind
                    ? "风源的位置决定风向，走出范围后风会减弱。"
                    : "固定后，离开风源范围会暂停吹风。";
                EditorGUILayout.LabelField(budget + range, EditorStyles.wordWrappedMiniLabel);
            }
            bool ready = Assignments().Count > 0;
            DrawMotionStudy(Assignments(true).Count > 0);
            using var actions = new EditorGUILayout.HorizontalScope();
            if (!avatarTuning.contactWind)
                using (new EditorGUI.DisabledScope(!ready || EditorApplication.isPlayingOrWillChangePlaymode))
                    if (GUILayout.Button("进入 Play 试吹", GUILayout.Height(28))) EditorApplication.EnterPlaymode();
            using (new EditorGUI.DisabledScope(error != null || !ready || EditorApplication.isPlayingOrWillChangePlaymode))
                if (GUILayout.Button(installed == null ? "应用到 Avatar" : "更新 Avatar 风源", GUILayout.Height(28)))
                    Run(() =>
                    {
                        if (avatarTuning.contactWind) PhysBoneContactWind.Apply(avatar, avatarPosition, avatarTuning, Assignments());
                        else PhysBonePhotoRig.Apply(avatar, avatarPosition, avatarTuning, Assignments());
                        Refresh(true);
                    }, "已应用。上传后可在 Avatar 的表情菜单调节。");
            if (installed != null && GUILayout.Button("移除", GUILayout.Height(28)))
                Run(() => { PhysBoneWind.Remove(avatar, installed); Refresh(true); }, "已移除，可用 Ctrl+Z 撤销。");
        }

        void DrawMotionStudy(bool ready)
        {
            showMotionStudy = EditorGUILayout.Foldout(showMotionStudy, "骨骼自然风试拍", true);
            if (!showMotionStudy) return;
            EditorGUILayout.LabelField("在 Unity 里创建单独的试拍副本，用循环骨骼动画带动发丝和衣摆。", EditorStyles.wordWrappedLabel);
            previewPower = EditorGUILayout.Slider("自然风强度", previewPower, 0.15f, 1f);
            previewFromBack = EditorGUILayout.Toggle("从背面吹", previewFromBack);
            previewAngle = EditorGUILayout.Slider("自然风偏转", previewAngle,
                -avatarTuning.directionRange, avatarTuning.directionRange);
            recordWindPhases = EditorGUILayout.Toggle("试拍起风、持续、停风", recordWindPhases);
            if (!recordWindPhases) avatarTuning.gust = EditorGUILayout.Toggle("使用阵风", avatarTuning.gust);
            using var disabled = new EditorGUI.DisabledScope(!ready || EditorApplication.isPlayingOrWillChangePlaymode);
            if (GUILayout.Button("创建自然风试拍副本", GUILayout.Height(27)))
                Run(() =>
                {
                    Vector3 heading = PhysBonePhotoRig.Front * Quaternion.Euler(0f, PreviewBearing(), 0f) * Vector3.forward;
                    var selection = Assignments(true);
                    var copy = recordWindPhases
                        ? PhysBoneWindMotion.CreateSequenceCopy(avatar, selection, avatarTuning, heading, previewPower)
                        : PhysBoneWindMotion.CreatePhotoCopy(avatar, selection, avatarTuning, heading, previewPower, avatarTuning.gust);
                    Selection.activeGameObject = copy;
                }, "已在旁边创建副本。进入 Play 拍摄，可在副本的 Animator 中开关 Natural Wind。");
        }

        void DrawWorld()
        {
            bool playing = EditorApplication.isPlaying;
            var next = (GameObject)EditorGUILayout.ObjectField("场景风源", sceneSource, typeof(GameObject), true);
            if (next != sceneSource && (next == null || PhysBoneSceneWind.Read(next) != null)) SelectSceneSource(next);
            showSceneWind = EditorGUILayout.Toggle("显示风场", showSceneWind);
            using (new EditorGUI.DisabledScope(!showSceneWind))
                showSceneWindHandles = EditorGUILayout.Toggle("显示风场手柄", showSceneWindHandles);

            EditorGUI.BeginChangeCheck();
            using (new EditorGUI.DisabledScope(EditorApplication.isPlayingOrWillChangePlaymode))
            {
                sceneTuning.scenePortrait = EditorGUILayout.Popup("模式", sceneTuning.scenePortrait ? 0 : 1,
                    new[] { "定向拍照（场景 Avatar）", "World 全局碰撞" }) == 0;
                sceneSubject = (GameObject)EditorGUILayout.ObjectField("拍照对象", sceneSubject, typeof(GameObject), true);
                var fitSubject = SceneSubject();
                using (new EditorGUILayout.HorizontalScope())
                using (new EditorGUI.DisabledScope(fitSubject == null))
                {
                    if (GUILayout.Button("对准角色正面")) FitScene(fitSubject, false);
                    if (GUILayout.Button("对准角色背面")) FitScene(fitSubject, true);
                }
                if (!sceneTuning.scenePortrait)
                {
                    float width = EditorGUILayout.Slider("覆盖宽度", sceneTuning.width, 0.4f, 3f);
                    float height = EditorGUILayout.Slider("覆盖高度", sceneTuning.height, 0.4f, 3f);
                    ResizeSceneBands(width, height);
                    sceneTuning.columns = EditorGUILayout.IntSlider("每区覆盖列数", sceneTuning.columns, 1, 5);
                }
            }
            using (new EditorGUI.DisabledScope(EditorApplication.isPlayingOrWillChangePlaymode && (!playing || !HasSceneGuides)))
            {
                scenePosition = EditorGUILayout.Vector3Field("世界位置", scenePosition);
                sceneAngles = new Vector3(0f, EditorGUILayout.FloatField("水平方向", sceneAngles.y), 0f);
                sceneTuning.push = EditorGUILayout.Slider("飘动幅度", sceneTuning.push, PhysBoneSceneWindHandles.MinimumStrength,
                    PhysBoneSceneWindHandles.MaximumStrength(sceneTuning.scenePortrait));
                sceneTuning.interval = EditorGUILayout.Slider("阵风周期（秒）", sceneTuning.interval, 1f, 12f);
                sceneTuning.gust = EditorGUILayout.Toggle("阵风", sceneTuning.gust);
                if (GUILayout.Button("放到 Scene 视图中心") && SceneView.lastActiveSceneView != null)
                {
                    scenePosition = SceneView.lastActiveSceneView.pivot;
                    QueueSceneUpdate();
                }
            }
            if (EditorGUI.EndChangeCheck()) QueueSceneUpdate();

            if (sceneSource != null)
            {
                string status = playing
                    ? HasSceneGuides ? "实时试吹。退出 Play 后恢复场景参数。" : "退出 Play 后首次选中风源会自动补齐可视化。"
                    : sceneUpdateDue >= 0d ? "正在等待编辑完成…" : "位置、方向和参数自动同步。";
                EditorGUILayout.LabelField(status, EditorStyles.wordWrappedMiniLabel);
                if (sceneTuning.scenePortrait && showSceneWind)
                    EditorGUILayout.LabelField("青色：头发　琥珀色：衣摆", EditorStyles.miniLabel);
            }

            using var disabled = new EditorGUI.DisabledScope(EditorApplication.isPlayingOrWillChangePlaymode);
            if (sceneSource == null)
            {
                var subject = SceneSubject();
                using (new EditorGUI.DisabledScope(sceneTuning.scenePortrait && subject == null))
                    if (GUILayout.Button("创建场景风源", GUILayout.Height(28)))
                        Run(() =>
                        {
                            var created = PhysBoneSceneWind.Apply(null, scenePosition, Quaternion.Euler(0f, sceneAngles.y, 0f),
                                sceneTuning, subject);
                            SelectSceneSource(created);
                            Selection.activeGameObject = created;
                        }, "已创建场景风源。之后调整会自动同步。");
            }
            else if (GUILayout.Button("移除场景风源", GUILayout.Height(25)))
                Run(() =>
                {
                    sceneUpdateDue = -1;
                    PhysBoneSceneWind.Remove(sceneSource);
                    sceneSource = null;
                    sceneSettings = null;
                }, "已移除，可用 Ctrl+Z 撤销。");
        }

        void ResizeSceneBands(float width, float height)
        {
            if (width == sceneTuning.width && height == sceneTuning.height) return;
            if (sceneTuning.sceneBands?.Length > 0)
            {
                float xScale = width / Mathf.Max(0.4f, sceneTuning.width);
                float yScale = height / Mathf.Max(0.4f, sceneTuning.height);
                var bands = (PhysBoneWindSettings.SceneBand[])sceneTuning.sceneBands.Clone();
                for (int i = 0; i < bands.Length; i++)
                {
                    var band = bands[i];
                    band.width = Mathf.Clamp(band.width * xScale, 0.4f, width);
                    band.height = Mathf.Clamp(band.height * yScale, 0.4f, height);
                    band.center.x *= xScale;
                    band.center.y *= yScale;
                    bands[i] = band;
                }
                sceneTuning.sceneBands = bands;
            }
            sceneTuning.width = width;
            sceneTuning.height = height;
        }

        void FitScene(Component subject, bool fromBack)
        {
            Run(() =>
            {
                PhysBoneSceneWind.FitForAvatar(subject, fromBack, out scenePosition, out var rotation, sceneTuning);
                sceneAngles = rotation.eulerAngles;
                QueueSceneUpdate();
            }, "已按拍照对象摆位。");
        }

        static readonly Color HairGuideColor = new Color(0.15f, 0.84f, 0.93f, 0.94f);
        static readonly Color ClothesGuideColor = new Color(1f, 0.69f, 0.30f, 0.95f);

        void DrawScene(SceneView view)
        {
            if (ShowingStudio)
            {
                studio.DrawDirection();
                return;
            }
            if (tab == 0 && avatar == null) return;
            Vector3 position = tab == 0 ? avatar.transform.TransformPoint(avatarPosition) : scenePosition;
            Quaternion rotation = tab == 0
                ? avatar.transform.rotation * PhysBonePhotoRig.Front * Quaternion.Euler(0f, preview != null ? PreviewBearing() : 0f, 0f)
                : Quaternion.Euler(0f, sceneAngles.y, 0f);
            bool showSceneControls = tab == 1 && showSceneWind && showSceneWindHandles &&
                (!EditorApplication.isPlayingOrWillChangePlaymode || EditorApplication.isPlaying && HasSceneGuides);
            if (tab == 0 || showSceneWind)
                using (new Handles.DrawingScope(HairGuideColor, Matrix4x4.TRS(position, rotation, Vector3.one)))
                {
                    if (tab == 1) DrawSceneGuides();
                    else
                    {
                        Handles.DrawWireCube(Vector3.zero, new Vector3(0.65f, 0.85f, 0f));
                        Handles.ArrowHandleCap(0, Vector3.zero, Quaternion.identity, 0.42f, EventType.Repaint);
                    }
                }

            if (tab == 1 && showSceneWind && !showSceneControls)
                PhysBoneSceneWindHandles.DrawArrow(position, rotation, sceneTuning.push);

            if (tab == 0 ? EditorApplication.isPlaying : EditorApplication.isPlaying && !HasSceneGuides) return;
            if (showSceneControls)
            {
                float yaw = sceneAngles.y, strength = sceneTuning.push;
                if (PhysBoneSceneWindHandles.Draw(position, ref yaw, ref strength, sceneTuning.scenePortrait))
                    ApplySceneHandleSettings(yaw, strength);
            }

            if (tab == 1 && sceneSource != null && Selection.activeTransform == sceneSource.transform)
            {
                sceneHandleHeld = GUIUtility.hotControl != 0 && Event.current.rawType != EventType.MouseUp;
                return;
            }
            EditorGUI.BeginChangeCheck();
            bool rotatingSceneSource = tab == 1 && Tools.current == Tool.Rotate && !showSceneControls;
            var moved = rotatingSceneSource ? position : Handles.PositionHandle(position, rotation);
            var turned = rotatingSceneSource ? Handles.RotationHandle(rotation, position) : rotation;
            bool changed = EditorGUI.EndChangeCheck();
            if (tab == 1) sceneHandleHeld = GUIUtility.hotControl != 0 && Event.current.rawType != EventType.MouseUp;
            if (!changed) return;
            if (tab == 0) avatarPosition = avatar.transform.InverseTransformPoint(moved);
            else
            {
                scenePosition = moved;
                sceneAngles = new Vector3(0f, PhysBoneSceneWindHandles.YawOf(turned, sceneAngles.y), 0f);
                QueueSceneUpdate();
            }
            Repaint();
        }

        void ApplySceneHandleSettings(float yaw, float strength)
        {
            sceneAngles = new Vector3(0f, Mathf.Repeat(yaw, 360f), 0f);
            sceneTuning.push = Mathf.Clamp(strength, PhysBoneSceneWindHandles.MinimumStrength,
                PhysBoneSceneWindHandles.MaximumStrength(sceneTuning.scenePortrait));
            QueueSceneUpdate();
            Repaint();
        }

        void DrawSceneGuides()
        {
            if (Event.current.type != EventType.Repaint) return;
            if (!sceneTuning.scenePortrait && sceneUpdateDue >= 0d)
            {
                if (sceneTuning.sceneBands?.Length > 0)
                    foreach (var band in sceneTuning.sceneBands)
                        DrawSection(band.center, new Vector2(band.width, band.height), band.clothes ? ClothesGuideColor : HairGuideColor);
                else DrawSection(Vector3.zero, new Vector2(sceneTuning.width, sceneTuning.height), HairGuideColor);
                return;
            }
            if (HasSceneGuides && sceneSettings.tuning.scenePortrait == sceneTuning.scenePortrait)
            {
                foreach (var guide in sceneSettings.sceneGuides)
                {
                    Vector3 center = guide.center;
                    var child = sceneSource != null ? sceneSource.transform.Find(guide.path) : null;
                    if (child != null)
                    {
                        center.z = child.localPosition.z;
                        if (!sceneTuning.scenePortrait) { center.x = child.localPosition.x; center.y = child.localPosition.y; }
                    }
                    center.z += guide.surfaceOffset;
                    DrawSection(center, guide.size, guide.clothes ? ClothesGuideColor : HairGuideColor);
                }
            }
            else if (sceneTuning.sceneBands?.Length > 0)
                foreach (var band in sceneTuning.sceneBands)
                    DrawSection(band.center, new Vector2(band.width, band.height), band.clothes ? ClothesGuideColor : HairGuideColor);
            else
                DrawSection(Vector3.zero, new Vector2(sceneTuning.width, sceneTuning.height), HairGuideColor);
        }

        void DrawSection(Vector3 center, Vector2 size, Color color)
        {
            float halfX = size.x * 0.5f, halfY = size.y * 0.5f;
            var corners = new[]
            {
                center + new Vector3(-halfX, -halfY, 0f), center + new Vector3(-halfX, halfY, 0f),
                center + new Vector3(halfX, halfY, 0f), center + new Vector3(halfX, -halfY, 0f)
            };
            var fill = new Color(color.r, color.g, color.b, 0.055f);
            Handles.DrawSolidRectangleWithOutline(corners, fill, color);
            using var strokes = new Handles.DrawingScope(new Color(color.r, color.g, color.b, 0.62f), Handles.matrix);
            float fraction = EditorApplication.isPlaying ? Mathf.Repeat(Time.time * 0.7f, 1f) : 0.4f;
            float length = PhysBoneSceneWindHandles.ArrowLength(sceneTuning.push);
            for (int lane = -1; lane <= 1; lane++)
            {
                var start = center + new Vector3(lane * halfX * 0.65f, 0f, 0f);
                var tip = start + Vector3.forward * length;
                var pulse = start + Vector3.forward * (length * fraction);
                Handles.DrawDottedLine(start, tip, 2.5f);
                Handles.DrawAAPolyLine(2f, pulse, pulse + Vector3.forward * 0.035f);
                Handles.ConeHandleCap(0, tip, Quaternion.identity, 0.027f, EventType.Repaint);
            }
        }

        void Run(Action action, string success)
        {
            try { action(); message = success; messageType = MessageType.Info; }
            catch (Exception error)
            {
                message = error.GetBaseException().Message;
                messageType = MessageType.Error;
                Debug.LogException(error);
            }
        }

        void StartPreview()
        {
            StopPreview();
            previewAssignment = Assignments();
            if (previewAssignment.Count == 0) throw new InvalidOperationException("请先指定要受风的头发或衣服。");
            preview = new GameObject("VrcLib Wind Preview") { hideFlags = HideFlags.DontSave };
            preview.transform.SetParent(avatar.transform, false);
            try
            {
                PhysBonePhotoRig.CreateStructure(preview);
                previewSamples = PhysBonePhotoRig.Sample(avatarObject, avatarPosition, PhysBonePhotoRig.Front,
                    targets, previewAssignment);
                previewPark = PhysBonePhotoRig.Park(avatarTuning, previewSamples);
                foreach (var pair in previewAssignment)
                {
                    var collider = PreviewCollider(pair.Value);
                    collider.transform.localPosition = Vector3.forward * previewPark;
                    UpdateLink(pair.Key, collider, true);
                }
                releaseStart = null;
                previewStart = EditorApplication.timeSinceStartup;
                EditorApplication.update += TickPreview;
            }
            catch { StopPreview(); throw; }
        }

        Component PreviewCollider(Area area)
        {
            return preview.transform.Find(PhysBonePhotoRig.Plane(area))?.GetComponent(PhysBoneWind.ColliderType);
        }

        static void UpdateLink(Component target, Component collider, bool attach)
        {
            if (target == null || collider == null || !PhysBoneWind.Link(target, collider, attach, false)) return;
            var update = target.GetType().GetMethod("OnCollidersUpdated", Type.EmptyTypes);
            if (update != null) update.Invoke(target, null);
            else if (target is Behaviour behaviour && behaviour.enabled)
            {
                behaviour.enabled = false;
                behaviour.enabled = true;
            }
        }

        void ReleasePreview()
        {
            releaseOffsets = PhysBonePhotoRig.Areas.Select(area => PreviewCollider(area).transform.localPosition.z).ToArray();
            releaseStart = EditorApplication.timeSinceStartup;
        }

        void TickPreview()
        {
            if (preview == null || !EditorApplication.isPlaying) { StopPreview(); return; }
            float seconds = (float)(EditorApplication.timeSinceStartup - previewStart);
            float blend = Mathf.SmoothStep(0f, 1f, Mathf.Clamp01((float)
                (EditorApplication.timeSinceStartup - (releaseStart ?? previewStart)) / 0.35f));
            preview.transform.SetLocalPositionAndRotation(avatarPosition, PhysBonePhotoRig.Front);
            float angle = PreviewBearing();
            preview.transform.Find(PhysBonePhotoRig.Bearing).localRotation = Quaternion.Euler(0f, angle, 0f);
            for (int i = 0; i < PhysBonePhotoRig.Areas.Length; i++)
            {
                var area = PhysBonePhotoRig.Areas[i];
                var plane = PreviewCollider(area).transform;
                plane.parent.localPosition = Vector3.forward *
                    PhysBonePhotoRig.BaseDepth(previewSamples[area], angle, PhysBonePhotoRig.Trim(avatarTuning, area), area);
                var airflow = PhysBoneWindSettings.PhotoAirflow(avatarTuning, previewPower, avatarTuning.gust, area);
                float active = previewPower > 0.005f ? airflow.Evaluate(seconds) : previewPark;
                float offset = releaseStart.HasValue ? Mathf.Lerp(releaseOffsets[i], previewPark, blend)
                    : Mathf.Lerp(previewPark, active, blend);
                plane.localPosition = Vector3.forward * offset;
            }
            if (releaseStart.HasValue && blend >= 1f) StopPreview();
        }

        float PreviewBearing() => (previewFromBack ? 180f : 0f) +
            Mathf.Clamp(previewAngle, -avatarTuning.directionRange, avatarTuning.directionRange);

        void StopPreview()
        {
            EditorApplication.update -= TickPreview;
            if (preview != null)
            {
                foreach (var pair in previewAssignment) UpdateLink(pair.Key, PreviewCollider(pair.Value), false);
                DestroyImmediate(preview);
            }
            preview = null;
        }
    }
}
