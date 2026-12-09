// 此文件单独复制到临时工程的 Assets/Editor，验证真实源码包和跨程序集的公开 API。
using System;
using System.Collections;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Security.Cryptography;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;
using LibraryWorkspace = Hazyshore.VrcLibrary.Editor.Workspace;

[InitializeOnLoad]
public static class WorkspacePackageFixture
{
    [Serializable] sealed class State
    {
        public int phase, passed, projectId;
        public string rootKey, metadataHash, sceneHash, error;
        public double deadline;
        public bool sawAnimation;
        public bool animatorOverlayWasEnabled;
    }
    static State state;
    static int warmupFrames;
    const string PhaseFile = "workspace-package-phase.json", ScenePath = "Assets/PackageFixture/Stage.unity";
    const BindingFlags Flags = BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Static | BindingFlags.Instance;
    static WorkspacePackageFixture()
    {
        if (!File.Exists("workspace-package-disposable.fixture")) return;
        state = File.Exists(PhaseFile) ? JsonUtility.FromJson<State>(File.ReadAllText(PhaseFile)) : new State();
        EditorApplication.update += Tick;
    }
    static Type TypeOf(string name) => typeof(LibraryWorkspace).Assembly.GetType("Hazyshore.VrcLibrary.Editor."+name,true);
    static object Call(string type, string method, params object[] args)
    {
        var m = TypeOf(type).GetMethods(Flags).First(x => x.Name == method && x.GetParameters().Length == args.Length); return m.Invoke(null,args);
    }
    static object Member(object target, string field)
    {
        for (var t = target.GetType(); t != null; t = t.BaseType)
        {
            var f = t.GetField(field,Flags); if (f != null) return f.GetValue(target);
            var p = t.GetProperty(field,Flags); if (p != null) return p.GetValue(target);
        }
        return null;
    }
    static void Set(object target, string field, object value) => target.GetType().GetField(field,Flags).SetValue(target,value);
    static object Data => TypeOf("WorkspaceAppearanceData").BaseType.GetProperty("instance",BindingFlags.Public|BindingFlags.Static).GetValue(null);
    static object Style(GameObject go) => Call("WorkspaceAppearanceStore","Object",go);
    static string Hash(string path) { using (var sha = SHA256.Create()) return Convert.ToBase64String(sha.ComputeHash(File.ReadAllBytes(path))); }
    static void Save() => File.WriteAllText(PhaseFile,JsonUtility.ToJson(state));
    static bool AnimatorReady()
    {
        Call("WorkspaceAnimatorOverlay","Sync");
        var window = Resources.FindObjectsOfTypeAll<EditorWindow>().FirstOrDefault(w => w.GetType().FullName == "UnityEditor.Graphs.AnimatorControllerTool");
        return window && (bool)Call("WorkspaceAnimatorOverlay","IsBound",window) && UnityEngine.UIElements.UQueryExtensions.Q(window.rootVisualElement,"vrclib-animator-info") == null;
    }
    static void SetAnimatorOverlay(bool value) => TypeOf("WorkspaceAnimatorOverlay").GetProperty("Enabled",Flags).SetValue(null,value);
    static void Check(bool yes, string message) { if (!yes) throw new Exception(message); state.passed++; Debug.Log("PACKAGE_CHECK "+message); }
    static EditorWindow Window(bool hierarchy) => EditorWindow.GetWindow(typeof(EditorWindow).Assembly.GetType(hierarchy ? "UnityEditor.SceneHierarchyWindow" : "UnityEditor.ProjectBrowser"));
    [Hazyshore.VrcLibrary.Editor.WorkspaceRule]
    static void Rule(Hazyshore.VrcLibrary.Editor.WorkspaceFolder folder) { if (folder.path == "Assets/PackageFixture/Textures") { folder.icon = "Texture Icon"; folder.color = 3; } }
    public static void Run()
    {
        try
        {
            if (!File.Exists("workspace-package-disposable.fixture") || File.ReadAllText("workspace-package-disposable.fixture") != "VRC workspace source package test only") throw new Exception("不是专用临时工程");
            Check(typeof(LibraryWorkspace).Assembly.GetName().Name == "Hazyshore.VrcLibrary.Editor","公开 API 来自真实包程序集");
            Check(TypeOf("TextureCleanup").GetField("TestAfterGroupBackup",Flags) == null,"正式包没有测试故障注入字段");
            Directory.CreateDirectory("Assets/PackageFixture/Textures"); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene,NewSceneMode.Single);
            var root = new GameObject("Package Avatar"); var child = GameObject.CreatePrimitive(PrimitiveType.Cube); child.name = "Body"; child.transform.SetParent(root.transform);
            PrefabUtility.SaveAsPrefabAssetAndConnect(child,"Assets/PackageFixture/Body.prefab",InteractionMode.AutomatedAction);
            new GameObject("Extra").transform.SetParent(root.transform);
            EditorSceneManager.SaveScene(scene,ScenePath);
            LibraryWorkspace.SetIcon(root,"Camera Icon"); LibraryWorkspace.SetColor(root,2,true);
            Check((int)Member(Style(root),"colorIndex") == 2 && (string)Member(Style(root),"icon") == "Camera Icon","外部 Editor 脚本能使用公开 API 设置场景外观");
            var rule = Call("WorkspaceAppearanceStore","Folder","Assets/PackageFixture/Textures");
            Check((string)Member(rule,"icon") == "Texture Icon" && (int)Member(rule,"colorIndex") == 3,"外部程序集声明的规则被正式包发现");
            var h = Window(true); h.Show(); h.Focus(); Window(false).Show(); h.Focus();
            var options = Data.GetType().GetMethod("Options",Flags).Invoke(Data,new object[] { true }); Set(options,"animate",true);
            Call("WorkspaceTreeCommands","SetExpanded",h,true,new[] { scene.handle });
            state.rootKey = (string)Call("WorkspaceAppearanceStore","ObjectKey",root); state.phase = 6; state.deadline = EditorApplication.timeSinceStartup+30; Save();
        }
        catch (Exception e) { Fail(e); }
    }
    static void Tick()
    {
        if (state == null || state.phase == 0 || state.phase >= 9 || EditorApplication.isCompiling || EditorApplication.isUpdating) return;
        try
        {
            if (EditorApplication.timeSinceStartup > state.deadline) throw new Exception("生命周期阶段超时："+state.phase);
            if (state.phase == 6)
            {
                if (++warmupFrames < 20) return;
                var h = Window(true); h.Focus();
                var root = (GameObject)Call("WorkspaceAppearanceStore","ResolveObject",state.rootKey);
                Check((bool)Call("WorkspaceTreeCommands","Expand",true,"isolate",h,root.GetInstanceID()),"真实窗口中提交隔离展开动画");
                state.phase = 1; state.deadline = EditorApplication.timeSinceStartup+20; Save(); return;
            }
            if (state.phase == 1)
            {
                var h = Window(true); var tree = Call("WorkspaceTreeCommands","Tree",h,true);
                var animator = Member(tree,"m_ExpansionAnimator"); if (animator != null && Member(animator,"isAnimating") is bool active && active) state.sawAnimation = true;
                if ((bool)Call("WorkspaceTreeAnimation","Running",h)) return;
                var root = (GameObject)Call("WorkspaceAppearanceStore","ResolveObject",state.rootKey);
                var expanded = (int[])Call("WorkspaceTreeCommands","Expanded",h,true);
                Check(expanded.Contains(root.GetInstanceID()),"动画完成后实际树展开状态正确");
                Check(state.sawAnimation,"实际使用 Unity 原生树动画而非只更改最终状态");
                var hit = (Rect)Call("WorkspaceHierarchyActivation","RectFor",h,root); if (hit.width <= 0) { h.Repaint(); return; }
                var body = root.transform.Find("Body").gameObject;
                var bodyHit = (Rect)Call("WorkspaceHierarchyActivation","RectFor",h,body);
                if (bodyHit.width <= 0) { h.Repaint(); return; }
                var point = new Vector2(93, bodyHit.center.y);
                Selection.activeGameObject = root;
                h.SendEvent(new Event { type = EventType.MouseDown, button = 0, clickCount = 1, mousePosition = point });
                try
                {
                    Check(Selection.Contains(root.GetInstanceID()) && !Selection.Contains(body.GetInstanceID()),"鼠标按住期间全局选择仍是上一个对象");
                    Check((bool)Call("WorkspaceNativeWindow","HierarchyRowSelected",h,body.GetInstanceID()) &&
                        !(bool)Call("WorkspaceNativeWindow","HierarchyRowSelected",h,root.GetInstanceID()),"按住另一行时新旧行使用原生高亮");
                }
                finally { h.SendEvent(new Event { type = EventType.MouseUp, button = 0, clickCount = 1, mousePosition = point }); }
                Check(Selection.activeGameObject == body,"松开鼠标后正常提交选中对象");
                Activation(h,root,hit,"新版导航栏");
                if (!DragActivation(h,root,hit,"新版导航栏")) { h.Repaint(); return; }
                var options = Data.GetType().GetMethod("Options",Flags).Invoke(Data,new object[] { true }); Set(options,"navigation",false); Call("WorkspaceNativeWindow","Sync");
                state.phase = 5; state.deadline = EditorApplication.timeSinceStartup+20; Save(); h.Repaint(); return;
            }
            if (state.phase == 5)
            {
                var h = Window(true); var root = (GameObject)Call("WorkspaceAppearanceStore","ResolveObject",state.rootKey);
                var hit = (Rect)Call("WorkspaceHierarchyActivation","RectFor",h,root); if (hit.width <= 0) { h.Repaint(); return; }
                Activation(h,root,hit,"原生导航栏");
                if (!DragActivation(h,root,hit,"原生导航栏")) { h.Repaint(); return; }
                var options = Data.GetType().GetMethod("Options",Flags).Invoke(Data,new object[] { true }); Set(options,"navigation",true); Call("WorkspaceNativeWindow","Sync");
                EditorSceneManager.SaveOpenScenes();
                var p = Window(false); state.projectId = p.GetInstanceID(); var history = Call("WorkspaceWindowHistory","Get",p);
                var list = (IList)Member(history,"entries"); var snapshot = Activator.CreateInstance(TypeOf("WorkspaceViewSnapshot"));
                Set(snapshot,"folder",AssetDatabase.AssetPathToGUID("Assets/PackageFixture")); list.Add(snapshot); Set(history,"index",list.Count-1); Call("WorkspaceWindowHistory","Save",p);
                Data.GetType().GetMethod("Persist",Flags).Invoke(Data,null);
                state.animatorOverlayWasEnabled = (bool)TypeOf("WorkspaceAnimatorOverlay").GetProperty("Enabled",Flags).GetValue(null);
                var controller = UnityEditor.Animations.AnimatorController.CreateAnimatorControllerAtPath("Assets/PackageFixture/Animator.controller");
                controller.layers[0].stateMachine.AddState("Information State"); AssetDatabase.SaveAssets();
                AssetDatabase.OpenAsset(controller); SetAnimatorOverlay(true);
                state.phase = 2; state.deadline = EditorApplication.timeSinceStartup+90; Save();
                File.AppendAllText("Assets/Editor/WorkspacePackageFixture.cs","\n// owned fixture script reload verification\n"); AssetDatabase.ImportAsset("Assets/Editor/WorkspacePackageFixture.cs"); return;
            }
            if (state.phase == 2)
            {
                // reload 前的旧域不继续执行；新域静态状态已从阶段文件恢复。
                if (!resumed) return;
                if (!AnimatorReady()) return;
                Check(true,"正式包 Animator 节点内显示在脚本重载后恢复");
                var root = (GameObject)Call("WorkspaceAppearanceStore","ResolveObject",state.rootKey);
                Check(root && (string)Member(Style(root),"icon") == "Camera Icon","真实脚本重载后外观仍可解析");
                var p = Resources.FindObjectsOfTypeAll<EditorWindow>().FirstOrDefault(w => w.GetInstanceID() == state.projectId);
                Check(p && ((IList)Member(Call("WorkspaceWindowHistory","Get",p),"entries")).Count>0,"真实脚本重载后窗口历史仍保留");
                Data.GetType().GetMethod("Persist",Flags).Invoke(Data,null); state.metadataHash = Hash("ProjectSettings/VrcLibraryWorkspace.asset"); state.sceneHash = Hash(ScenePath);
                state.phase = 3; state.deadline = EditorApplication.timeSinceStartup+90; Save(); EditorApplication.isPlaying = true; return;
            }
            if (state.phase == 3)
            {
                if (!EditorApplication.isPlaying || EditorApplication.isPaused) return;
                if (!AnimatorReady()) return;
                Check(true,"正式包 Animator 节点内显示在 Play 重载后恢复");
                var root = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name == "Package Avatar");
                Check((int)Member(Style(root),"colorIndex") == 2,"真实 Play 模式重载后源物体外观保持");
                var clone = UnityEngine.Object.Instantiate(root); clone.name = "Package Avatar(Clone)";
                Check((string)Member(Style(clone),"icon") == "Camera Icon","运行时克隆可对应唯一的源物体外观");
                Check(Hash("ProjectSettings/VrcLibraryWorkspace.asset") == state.metadataHash,"Play 模式只读显示不改变持久外观数据");
                state.phase = 4; state.deadline = EditorApplication.timeSinceStartup+90; Save(); EditorApplication.isPlaying = false; return;
            }
            if (state.phase == 4)
            {
                if (EditorApplication.isPlayingOrWillChangePlaymode) return;
                if (!AnimatorReady()) return;
                Check(true,"正式包 Animator 节点内显示在退出 Play 后恢复");
                var root = (GameObject)Call("WorkspaceAppearanceStore","ResolveObject",state.rootKey);
                Check(root && (int)Member(Style(root),"colorIndex") == 2,"退出 Play 后编辑模式外观仍保持");
                Check(Hash(ScenePath) == state.sceneHash,"Play 模式克隆没有写入原场景文件");
                Call("WorkspaceNativeWindow","Sync"); state.phase = 9; Save();
                SetAnimatorOverlay(state.animatorOverlayWasEnabled);
                File.WriteAllText("workspace-package-result.json",JsonUtility.ToJson(state)); Debug.Log("WORKSPACE_PACKAGE_TESTS_PASSED "+state.passed); EditorApplication.Exit(0);
            }
        }
        catch (Exception e) { Fail(e); }
    }
    static void Activation(EditorWindow window, GameObject root, Rect hit, string label)
    {
        var visibility = SceneVisibilityManager.instance;
        bool hidden = visibility.IsHidden(root), picking = visibility.IsPickingDisabled(root);
        var renderer = root.GetComponentInChildren<Renderer>(true); bool rendererEnabled = renderer.enabled;
        Selection.activeGameObject = root;
        var hierarchy = Member(window,"m_SceneHierarchy");
        var treeArea = (Rect)Member(hierarchy,"position");
        Check(Mathf.Abs(treeArea.width-window.position.width)<.01f,label+"：层级树占满窗口宽度");
        Check(hit.xMin >= window.position.width - 40 && hit.xMax <= window.position.width,label+"：启用开关在行内右侧");
        var eye = new Vector2(8,hit.center.y);
        visibility.Hide(root, false); // 隐藏项的眼睛一直显示，无需等待悬停更新。
        window.SendEvent(new Event { type = EventType.MouseMove, mousePosition = eye });
        Click(window,eye);
        Check(root.activeSelf && !visibility.IsHidden(root),label+"：点击左侧眼睛只恢复场景可见性");
        if (hidden) visibility.Hide(root, false);
        Click(window,hit.center);
        Check(!root.activeSelf && !renderer.gameObject.activeInHierarchy,label+"：点击右侧开关真正停用对象及渲染层级");
        Check(SceneVisibilityManager.instance.IsHidden(root)==hidden && SceneVisibilityManager.instance.IsPickingDisabled(root)==picking,label+"：点击不修改眼睛或选择锁定状态");
        Check(renderer.enabled==rendererEnabled,label+"：不单独修改 Renderer 开关");
        Click(window,hit.center); Check(root.activeSelf && renderer.gameObject.activeInHierarchy,label+"：再次点击重新启用对象");
        Undo.FlushUndoRecordObjects(); Undo.PerformUndo(); Check(!root.activeSelf,label+"：点击结果支持撤销");
        Undo.PerformRedo(); Check(root.activeSelf,label+"：点击结果支持重做");
    }
    static bool DragActivation(EditorWindow window, GameObject root, Rect hit, string label)
    {
        var body = root.transform.Find("Body").gameObject;
        var extra = root.transform.Find("Extra").gameObject;
        var bodyHit = (Rect)Call("WorkspaceHierarchyActivation","RectFor",window,body);
        var extraHit = (Rect)Call("WorkspaceHierarchyActivation","RectFor",window,extra);
        if (bodyHit.width <= 0 || extraHit.width <= 0) return false;
        Check(PrefabUtility.IsAnyPrefabInstanceRoot(body) && Mathf.Abs(hit.x-bodyHit.x)<.01f && Mathf.Abs(hit.x-extraHit.x)<.01f,
            label+"：Prefab 与普通物体的黄色眼睛在同一列");
        Check(Call("WorkspaceIcons","Get","scenevis_visible_hover") is Texture && Call("WorkspaceIcons","Get","scenevis_hidden_hover") is Texture,
            label+"：启用和停用都使用眼睛图标");
        var visibility = SceneVisibilityManager.instance;
        bool hidden = visibility.IsHidden(body), picking = visibility.IsPickingDisabled(body);
        Drag(window,hit.center,extraHit.center);
        Check(!root.activeSelf && !body.activeSelf && !extra.activeSelf,label+"：向下拖动停用三行，包括事件跳过的中间行");
        Check(visibility.IsHidden(body)==hidden && visibility.IsPickingDisabled(body)==picking,label+"：拖动不触碰 Unity 可见性和选取开关");
        Undo.FlushUndoRecordObjects(); Undo.PerformUndo();
        Check(root.activeSelf && body.activeSelf && extra.activeSelf,label+"：一次撤销恢复整次拖动");
        Undo.PerformRedo();
        Drag(window,extraHit.center,hit.center);
        Check(root.activeSelf && body.activeSelf && extra.activeSelf,label+"：向上拖动批量启用");
        return true;
    }
    static void Drag(EditorWindow window, Vector2 from, Vector2 to)
    {
        window.SendEvent(new Event { type = EventType.MouseDown,button = 0,mousePosition = from });
        window.SendEvent(new Event { type = EventType.MouseDrag,button = 0,mousePosition = to });
        window.SendEvent(new Event { type = EventType.MouseUp,button = 0,mousePosition = to });
        Undo.FlushUndoRecordObjects(); Undo.IncrementCurrentGroup();
    }
    static void Click(EditorWindow window, Vector2 point)
    {
        Undo.FlushUndoRecordObjects(); Undo.IncrementCurrentGroup();
        window.SendEvent(new Event { type = EventType.MouseDown,button = 0,mousePosition = point });
        window.SendEvent(new Event { type = EventType.MouseUp,button = 0,mousePosition = point });
        Undo.FlushUndoRecordObjects(); Undo.IncrementCurrentGroup();
    }
    static bool resumed;
    [InitializeOnLoadMethod] static void AfterReload() { resumed = state != null && state.phase >= 2; }
    static void Fail(Exception exception)
    {
        if (state != null && state.phase >= 2 && state.phase != 6) SetAnimatorOverlay(state.animatorOverlayWasEnabled);
        state = state ?? new State(); state.error = exception.GetBaseException().Message; state.phase = 99; Save(); File.WriteAllText("workspace-package-result.json",JsonUtility.ToJson(state)); Debug.LogException(exception); EditorApplication.Exit(1);
    }
}
