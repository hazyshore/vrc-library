// 只编入临时测试 DLL；从不随插件发布。
using System;
using System.IO;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    public static class WorkspaceAppearanceProbe
    {
        static int checks;
        const string Root = "Assets/WorkspaceFixture";
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("WORKSPACE_CHECK " + text); }
        static void Guard()
        {
            var path = Path.GetFullPath(Path.Combine(Application.dataPath, ".."));
            var marker = Path.Combine(path, "texture-cleanup-disposable.fixture");
            if (!File.Exists(marker) || File.ReadAllText(marker) != "VRC texture cleanup test only") throw new Exception("不是临时测试工程，拒绝运行");
        }
        static void StepUndo() { Undo.FlushUndoRecordObjects(); Undo.IncrementCurrentGroup(); }
        public static void Run()
        {
            try
            {
                Guard();
                WorkspaceAppearanceData.instance.Options(false).animate = false; WorkspaceAppearanceData.instance.Options(true).animate = false;
                Directory.CreateDirectory(Root + "/Clothes/Textures"); Directory.CreateDirectory(Root + "/ClothesExtra");
                File.WriteAllText(Root + "/Clothes/readme.txt", "fixture");
                var tex = new Texture2D(8, 8); File.WriteAllBytes(Root + "/Clothes/sample.png", tex.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(tex);
                AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                var parentPath = Root + "/Clothes"; var childPath = parentPath + "/Textures";
                var guid = AssetDatabase.AssetPathToGUID(parentPath); var child = AssetDatabase.AssetPathToGUID(childPath);
                var red = new WorkspaceMark { color = Color.red, icon = "Material Icon", recursive = true };
                WorkspaceAppearanceStore.SetFolders(new[] { guid }, red);
                Check(WorkspaceAppearanceStore.Folder(parentPath).color == Color.red, "文件夹配色");
                Check(WorkspaceAppearanceStore.Folder(childPath).icon == "Material Icon", "子文件夹继承图标");
                Check(WorkspaceAppearanceStore.Folder(Root + "/ClothesExtra") == null, "相似目录名不跨边界继承");
                WorkspaceAppearanceStore.SetFolders(new[] { child }, new WorkspaceMark { color = Color.blue });
                Check(WorkspaceAppearanceStore.Folder(childPath).color == Color.blue, "子文件夹覆盖父级");
                WorkspaceAppearanceStore.SetFolders(new[] { child }, null);
                Check(WorkspaceAppearanceStore.Folder(childPath).color == Color.red, "清除子项后恢复继承");
                red.recursive = false; WorkspaceAppearanceStore.SetFolders(new[] { guid }, red);
                Check(WorkspaceAppearanceStore.Folder(childPath) == null, "关闭子项继承");
                StepUndo();
                WorkspaceAppearanceStore.SetFolders(new[] { child, guid }, new WorkspaceMark { color = Color.green }); StepUndo();
                Check(WorkspaceAppearanceStore.OwnFolder(child).color == Color.green && WorkspaceAppearanceStore.OwnFolder(guid).color == Color.green, "批量设置文件夹");
                Undo.PerformUndo();
                Check(WorkspaceAppearanceStore.OwnFolder(child) == null && WorkspaceAppearanceStore.OwnFolder(guid).color == Color.red, "文件夹外观撤销");
                Undo.PerformRedo(); Check(WorkspaceAppearanceStore.OwnFolder(child).color == Color.green, "文件夹外观重做");
                var oldCount = WorkspaceAppearanceData.instance.folderMarks.Count;
                WorkspaceAppearanceStore.SetFolders(new[] { "not-a-guid" }, red);
                Check(WorkspaceAppearanceData.instance.folderMarks.Count == oldCount, "拒绝不存在的目录");
                WorkspaceAppearanceStore.ToggleBookmark(AssetDatabase.LoadAssetAtPath<DefaultAsset>(parentPath));
                var folderBookmark = WorkspaceAppearanceData.instance.bookmarks.Single(b => b.key == guid);
                Check(!folderBookmark.hierarchy, "资源书签按 GUID 保存");
                WorkspaceAppearanceStore.ToggleBookmark(AssetDatabase.LoadAssetAtPath<DefaultAsset>(parentPath), true);
                Check(WorkspaceAppearanceData.instance.bookmarks.Count(b => b.key == guid) == 1, "重复拖入只保留一个书签而不取消收藏");
                Check(AssetDatabase.MoveAsset(parentPath, Root + "/Outfit") == "", "重命名测试目录");
                parentPath = Root + "/Outfit"; childPath = parentPath + "/Textures";
                Check(WorkspaceAppearanceStore.Folder(parentPath).color == Color.green, "重命名后外观跟随 GUID");
                Check(AssetDatabase.GUIDToAssetPath(folderBookmark.key) == parentPath, "重命名后书签跟随 GUID");
                Check(WorkspaceNavigation.OpenBookmark(folderBookmark), "书签定位文件夹");
                WorkspaceAppearanceStore.ToggleBookmark(AssetDatabase.LoadAssetAtPath<DefaultAsset>(parentPath));
                Check(WorkspaceAppearanceData.instance.bookmarks.All(b => b.key != guid), "再次收藏移除书签");
                Check(WorkspaceAppearance.InspectFolder(parentPath).contents.Contains("Texture Icon"), "内容图标识别直属贴图");
                Check(!WorkspaceAppearance.InspectFolder(Root).contents.Contains("Texture Icon"), "内容图标不递归扫描整个工程");
                Check(WorkspaceAppearance.IconForPath("x.FBX") == "Mesh Icon" && WorkspaceAppearance.IconForPath("x.anim") == "AnimationClip Icon", "自动图标识别模型和动画");
                var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
                var parent = new GameObject("Avatar"); var obj = new GameObject("Clothes"); obj.transform.SetParent(parent.transform);
                var other = new GameObject("Other Avatar");
                EditorSceneManager.SaveScene(scene, Root + "/Avatar.unity");
                var key = WorkspaceAppearanceStore.ObjectKey(parent); int componentCount = parent.GetComponents<Component>().Length;
                Check(!key.StartsWith("session:") && WorkspaceAppearanceStore.ResolveObject(key) == parent, "已保存物体的稳定标识可解析");
                red.recursive = true; WorkspaceAppearanceStore.SetObjects(new[] { parent }, red);
                Check(WorkspaceAppearanceStore.Object(obj).color == Color.red, "物体继承父级配色");
                Check(WorkspaceAppearanceStore.Object(other) == null, "物体配色不影响其它根");
                Check(parent.GetComponents<Component>().Length == componentCount && !scene.isDirty, "外观不挂组件且不修改场景");
                WorkspaceAppearanceStore.SetObjects(new[] { obj }, new WorkspaceMark { icon = "Mesh Icon" });
                Check(WorkspaceAppearanceStore.Object(obj).icon == "Mesh Icon", "子物体覆盖父级图标");
                WorkspaceAppearanceStore.SetObjects(new[] { obj }, null);
                Check(WorkspaceAppearanceStore.Object(obj).color == Color.red, "物体清除后恢复继承");
                WorkspaceAppearanceStore.ToggleBookmark(parent);
                var objectBookmark = WorkspaceAppearanceData.instance.bookmarks.Single(b => b.key == key);
                Check(objectBookmark.scene == scene.path && objectBookmark.hierarchy, "物体书签保存所属场景");
                parent.name = "Renamed Avatar"; EditorSceneManager.SaveScene(scene);
                Check(WorkspaceAppearanceStore.ObjectKey(parent) == key, "物体改名保持标识");
                StepUndo(); WorkspaceAppearance.SetActive(new[] { parent }, false); StepUndo();
                Check(!parent.activeSelf, "启用开关可关闭物体");
                Undo.PerformUndo(); Check(parent.activeSelf, "启用开关支持撤销");
                EditorSceneManager.SaveScene(scene);
                StepUndo(); WorkspaceAppearanceStore.SetObjects(new[] { parent }, new WorkspaceMark { color = Color.blue }); StepUndo();
                Undo.PerformUndo(); Check(WorkspaceAppearanceStore.OwnObject(parent).color == Color.red, "物体外观支持撤销");
                Check(File.Exists("ProjectSettings/VrcLibraryWorkspace.asset"), "项目外观数据落盘");
                Check(!WorkspaceAppearanceStore.OriginalActive(true) && !WorkspaceAppearanceStore.OriginalActive(false), "独立运行不要求原插件");
                var settings = WorkspaceAppearanceData.instance;
                settings.hierarchy = false; WorkspaceAppearance.Refresh(); Check(!WorkspaceAppearance.HierarchyEnabled && WorkspaceAppearance.FoldersEnabled, "两种增强可独立开关");
                settings.hierarchy = true; settings.Persist();
                var scene2 = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
                var a = new GameObject("Unsaved A"); var b = new GameObject("Unsaved B");
                WorkspaceAppearanceStore.SetObjects(new[] { a }, red);
                Check(WorkspaceAppearanceStore.ObjectKey(a).StartsWith("session:"), "未保存物体使用会话标识");
                Check(WorkspaceAppearanceStore.Object(a)?.color == Color.red && WorkspaceAppearanceStore.Object(b) == null, "未保存物体不会共享错误的标识");
                StepUndo(); WorkspaceAppearanceStore.SetObjects(new[] { a }, new WorkspaceMark { color = Color.blue }); StepUndo();
                Undo.PerformUndo(); Check(WorkspaceAppearanceStore.Object(a).color == Color.red, "未保存物体外观也可撤销");
                WorkspaceAppearanceStore.ToggleBookmark(a);
                Check(settings.bookmarks.All(x => x.label != "Unsaved A"), "不创建无法持久定位的未保存物体书签");
                EditorSceneManager.SaveScene(scene2, Root + "/Other.unity");
                Check(!WorkspaceAppearanceStore.ObjectKey(a).StartsWith("session:") && WorkspaceAppearanceStore.Object(a)?.color == Color.red, "首次保存场景将外观迁移到稳定标识");
                Check(WorkspaceNavigation.OpenScene(Root + "/Avatar.unity", false), "安全切换已保存场景");
                parent = WorkspaceAppearanceStore.ResolveObject(key);
                Check(parent && WorkspaceAppearanceStore.Object(parent).color == Color.red, "重开场景外观保持");
                Check(WorkspaceNavigation.OpenScene(Root + "/Other.unity", true) && SceneManager.sceneCount == 2, "叠加加载场景");
                Check(WorkspaceNavigation.OpenScene(Root + "/Other.unity", true) && SceneManager.sceneCount == 2, "已打开场景不重复加载");
                Check(!WorkspaceNavigation.OpenScene("Assets/Missing.unity", false), "丢失场景不切换");
                Check(WorkspaceNavigation.OpenBookmark(objectBookmark) && Selection.activeGameObject == parent, "物体书签定位");
                Check(AssetDatabase.MoveAsset(Root + "/Avatar.unity", Root + "/Renamed.unity") == "", "移动书签所在场景");
                EditorSceneManager.OpenScene(Root + "/Other.unity");
                Check(WorkspaceNavigation.OpenBookmark(objectBookmark) && SceneManager.GetActiveScene().path == Root + "/Renamed.unity", "场景移动后书签仍可重新打开并定位");
                parent = WorkspaceAppearanceStore.ResolveObject(key);
                Check(!WorkspaceNavigation.OpenBookmark(new WorkspaceBookmark { key = "missing" }), "丢失资源书签安全失败");
                var prefab = PrefabUtility.SaveAsPrefabAsset(parent, Root + "/Avatar.prefab");
                Check(WorkspaceAppearanceStore.ObjectKey(prefab).Length > 0 && !WorkspaceAppearanceStore.ObjectKey(prefab).StartsWith("session:"), "预制体资源使用稳定的资产物体标识");
                var before = settings.objectMarks.Count; WorkspaceAppearanceStore.SetObjects(new[] { prefab }, red);
                Check(settings.objectMarks.Count == before + 1 && WorkspaceAppearanceStore.OwnObject(prefab).color == Color.red, "预制体外观只写独立元数据");
                Selection.activeGameObject = parent;
                var hierarchyType = typeof(EditorWindow).Assembly.GetType("UnityEditor.SceneHierarchyWindow");
                var hierarchyWindow = EditorWindow.GetWindow(hierarchyType); hierarchyWindow.Show();
                Check(WorkspaceTreeCommands.Expand(true, "isolate"), "Unity 2022.3 Hierarchy 隔离展开兼容");
                Check(WorkspaceTreeCommands.Expand(true, "toggle"), "Unity 2022.3 Hierarchy 展开收起兼容");
                Check(WorkspaceTreeCommands.Expand(true, "collapse"), "Unity 2022.3 Hierarchy 全部收起兼容");
                var projectType = typeof(EditorWindow).Assembly.GetType("UnityEditor.ProjectBrowser");
                var projectWindow = EditorWindow.GetWindow(projectType); projectWindow.Show();
                var started = EditorApplication.timeSinceStartup;
                EditorApplication.CallbackFunction ready = null;
                ready = () =>
                {
                    try
                    {
                        if (WorkspaceTreeCommands.Member(projectWindow, "m_FolderTree") == null && WorkspaceTreeCommands.Member(projectWindow, "m_AssetTree") == null)
                        {
                            if (EditorApplication.timeSinceStartup - started > 40) throw new Exception("Project 窗口未完成初始化");
                            projectWindow.Repaint(); return;
                        }
                        EditorApplication.update -= ready;
                        Finish(projectWindow, hierarchyWindow, parentPath);
                    }
                    catch (Exception e) { EditorApplication.update -= ready; Debug.LogException(e); EditorApplication.Exit(1); }
                };
                EditorApplication.update += ready;
            }
            catch (Exception e) { Debug.LogException(e); EditorApplication.Exit(1); }
        }
        static void Finish(EditorWindow projectWindow, EditorWindow hierarchyWindow, string parentPath)
        {
            var settings = WorkspaceAppearanceData.instance;
                Selection.activeObject = AssetDatabase.LoadAssetAtPath<DefaultAsset>(parentPath);
                Check(WorkspaceTreeCommands.Expand(false, "isolate"), "Unity 2022.3 Project 隔离展开兼容");
                Check(WorkspaceTreeCommands.Expand(false, "toggle"), "Unity 2022.3 Project 展开收起兼容");
                Check(WorkspaceTreeCommands.Expand(false, "collapse"), "Unity 2022.3 Project 全部收起兼容");
                var data = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(projectWindow, "m_FolderTree") ?? WorkspaceTreeCommands.Member(projectWindow, "m_AssetTree"), "data");
                Check(((System.Collections.Generic.IEnumerable<int>)WorkspaceTreeCommands.Call(data, "GetExpandedIDs")).All(id => new[] { "", "Assets", "Packages" }.Contains(AssetDatabase.GetAssetPath(id))), "Project 全部收起保留 Assets 和 Packages 根");
                foreach (var icon in WorkspaceAppearanceStore.Icons.Where(x => x.Length > 0)) Check(EditorGUIUtility.IconContent(icon).image, "内置图标可用：" + icon);
                WorkspaceNavigator.Open();
                InsightChecks();
                var workspaceWindow = EditorWindow.GetWindow<WorkspaceNavigator>(); workspaceWindow.EnsureBuilt();
                for (int page = 0; page < 4; page++) { workspaceWindow.ShowPage(page); Check(workspaceWindow.PageItems > 0, "工作区窗口第 " + page + " 页有内容"); }
                workspaceWindow.ShowPage(0); Selection.activeObject = null; workspaceWindow.ShowPage(0);
                Check(UnityEngine.UIElements.UQueryExtensions.Query<UnityEngine.UIElements.Label>(workspaceWindow.rootVisualElement).ToList().Any(l => l.text == "还没有选中内容"), "工作区窗口没选中时显示空状态");
                typeof(WorkspaceNavigation).GetField("nextUpdate", BindingFlags.Static | BindingFlags.NonPublic).SetValue(null, 0d);
                typeof(WorkspaceNavigation).GetMethod("Update", BindingFlags.Static | BindingFlags.NonPublic).Invoke(null, null);
                Check(hierarchyWindow.rootVisualElement.Children().Any(x => x.name == "vrclib-workspace-navigation"), "Hierarchy 原生导航栏已挂载");
                Check(projectWindow.rootVisualElement.Children().Any(x => x.name == "vrclib-workspace-navigation"), "Project 原生导航栏已挂载");
                var callbacks = EditorApplication.projectWindowItemOnGUI.GetInvocationList();
                Check(Array.FindIndex(callbacks, d => d.Method.DeclaringType == typeof(CleanupMarks)) > Array.FindIndex(callbacks, d => d.Method.DeclaringType == typeof(WorkspaceAppearance)), "工程瘦身标记在外观装饰之后绘制");
                settings.navigation = false;
                typeof(WorkspaceNavigation).GetField("nextUpdate", BindingFlags.Static | BindingFlags.NonPublic).SetValue(null, 0d);
                typeof(WorkspaceNavigation).GetMethod("Update", BindingFlags.Static | BindingFlags.NonPublic).Invoke(null, null);
                Check(!projectWindow.rootVisualElement.Children().Any(x => x.name == "vrclib-workspace-navigation"), "关闭导航栏移除挂载");
                settings.navigation = true; settings.Persist();
                hierarchyWindow.Focus();
                var target = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name.Contains("Avatar"));
                Selection.activeGameObject = target;
                EditorGUIUtility.editingTextField = true;
                WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X }, true);
                Check(target, "输入文字时 X 不删除物体");
                EditorGUIUtility.editingTextField = false;
                WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X, control = true }, true);
                Check(target, "Ctrl+X 不被快捷删除劫持");
                var typing = new UnityEngine.UIElements.TextField(); hierarchyWindow.rootVisualElement.Add(typing); UnityEngine.UIElements.UQueryExtensions.Q(typing,"unity-text-input").Focus();
                WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X }, true);
                Check(target, "在 UI Toolkit 输入框打字时 X 不删除物体");
                typing.RemoveFromHierarchy(); hierarchyWindow.Focus();
                var deleteKey = typeof(WorkspaceTreeCommands).GetField("lastDeleteKey", BindingFlags.Static | BindingFlags.NonPublic); deleteKey.SetValue(null, 0d);
                GameObject repeatA = new GameObject("RepeatA"), repeatB = new GameObject("RepeatB");
                Selection.activeGameObject = repeatA; WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X }, true);
                Selection.activeGameObject = repeatB; WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X }, true);
                Check(!repeatA && repeatB, "按住 X 连发时只删第一个");
                UnityEngine.Object.DestroyImmediate(repeatB); deleteKey.SetValue(null, 0d); Selection.activeGameObject = target;
                settings.shortcuts = false;
                WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.A }, true);
                Check(target.activeSelf, "禁用快捷键后 A 不改变物体"); settings.shortcuts = true;
                StepUndo(); WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.A }, true); StepUndo();
                Check(!target.activeSelf, "Hierarchy 的 A 快捷键确实启停物体");
                Undo.PerformUndo(); Check(target.activeSelf, "快捷键启停支持撤销");
                StepUndo(); WorkspaceTreeCommands.Handle(new Event { type = EventType.KeyDown, keyCode = KeyCode.X }, true); StepUndo();
                Check(!target, "Hierarchy 的 X 快捷键删除选中物体");
                Undo.PerformUndo(); Check(SceneManager.GetActiveScene().GetRootGameObjects().Any(g => g.name.Contains("Avatar")), "X 删除支持完整撤销");
                EditorSceneManager.SaveOpenScenes();
                checks += WorkspaceParityProbe.Run(projectWindow, hierarchyWindow);
                WorkspaceAppearanceData.instance.Options(false).animate = true; WorkspaceAppearanceData.instance.Options(true).animate = true; WorkspaceAppearanceData.instance.Persist();
                var regression = IncrementalInsightChecks();
                EditorApplication.CallbackFunction advance = null;
                advance = () =>
                {
                    try
                    {
                        if (regression.MoveNext()) return;
                        EditorApplication.update -= advance;
                        var assembly = System.Reflection.Emit.AssemblyBuilder.DefineDynamicAssembly(new AssemblyName("WorkspaceOriginalPluginProbe"), System.Reflection.Emit.AssemblyBuilderAccess.Run);
                        var module = assembly.DefineDynamicModule("probe");
                        module.DefineType("VFolders.VFolders", TypeAttributes.Public).CreateType(); module.DefineType("VHierarchy.VHierarchy", TypeAttributes.Public).CreateType();
                        WorkspaceAppearance.Refresh();
                        Check(WorkspaceAppearance.FoldersEnabled == EditorPrefs.GetBool("vFolders-pluginDisabled", false), "检测到原文件夹插件时按其启用状态避让");
                        Check(WorkspaceAppearance.HierarchyEnabled == EditorPrefs.GetBool("vHierarchy-pluginDisabled", false), "检测到原层级插件时按其启用状态避让");
                        var output = "{\"passed\":" + checks + ",\"project\":\"temporary fixture only\"}";
                        File.WriteAllText("workspace-test-result.json", output);
                        Debug.Log("WORKSPACE_TESTS_PASSED " + checks);
                        EditorApplication.Exit(0);
                    }
                    catch (Exception e) { EditorApplication.update -= advance; Debug.LogException(e); EditorApplication.Exit(1); }
                };
                EditorApplication.update += advance;
        }

        static System.Collections.IEnumerator IncrementalInsightChecks()
        {
            EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
            WorkspaceAppearanceData.instance.hierarchy = true;
            WorkspaceAppearanceData.instance.Options(true).problems = true;
            WorkspaceAppearance.Refresh();
            var left = new GameObject("Left");
            var right = new GameObject("Right");
            var a = GameObject.CreatePrimitive(PrimitiveType.Cube);
            var b = GameObject.CreatePrimitive(PrimitiveType.Cube);
            a.transform.SetParent(left.transform);
            b.transform.SetParent(right.transform);
            string path = Root + "/Shared.obj";
            string vertices = "o Shared\nv 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf 1 2 3\n";
            File.WriteAllText(path, vertices);
            AssetDatabase.ImportAsset(path, ImportAssetOptions.ForceSynchronousImport);
            var mesh = AssetDatabase.LoadAllAssetsAtPath(path).OfType<Mesh>().First();
            a.GetComponent<MeshFilter>().sharedMesh = b.GetComponent<MeshFilter>().sharedMesh = mesh;
            WorkspaceHierarchyInsight.Clear();
            Check(WorkspaceHierarchyInsight.Get(left) == null, "首次请求在行绘制外计算");
            var leftRow = Insight(left);
            var rightRow = Insight(right);
            Check(leftRow.subtreeTriangles == 1 && rightRow.subtreeTriangles == 1, "两个根共享同一 Mesh");
            for (int i = 0; i < 8; i++) yield return null;

            var renderer = a.GetComponent<MeshRenderer>();
            Undo.RecordObject(renderer, "测试空材质");
            renderer.sharedMaterials = new Material[] { null };
            Undo.FlushUndoRecordObjects();
            for (int i = 0; i < 8; i++) yield return null;
            Check(leftRow.childProblem.Contains("丢失的材质") && rightRow.childProblem == "", "属性事件只更新受影响父级的问题");
            File.AppendAllText(path, "f 1 3 4\n");
            AssetDatabase.ImportAsset(path, ImportAssetOptions.ForceUpdate | ImportAssetOptions.ForceSynchronousImport);
            for (int i = 0; i < 8; i++) yield return null;
            Check(leftRow.subtreeTriangles == 2 && rightRow.subtreeTriangles == 2, "重导共享 Mesh 后两个实例都刷新");
            Undo.SetTransformParent(a.transform, right.transform, "测试换父级");
            for (int i = 0; i < 8; i++) yield return null;
            Check(leftRow.subtreeTriangles == 0 && leftRow.childProblem == "" && rightRow.subtreeTriangles == 4 && rightRow.childProblem.Contains("丢失的材质"), "移动后旧父级扣除，新父级补入");
            var extra = GameObject.CreatePrimitive(PrimitiveType.Cube);
            extra.transform.SetParent(left.transform);
            Undo.RegisterCreatedObjectUndo(extra, "测试新建");
            for (int i = 0; i < 8; i++) yield return null;
            Check(leftRow.subtreeTriangles == 12, "新建子项进入已有根的汇总");
            Undo.IncrementCurrentGroup();
            Undo.DestroyObjectImmediate(a);
            Undo.IncrementCurrentGroup();
            for (int i = 0; i < 8; i++) yield return null;
            Check(rightRow.subtreeTriangles == 2 && rightRow.childProblem == "", "删除后清除祖先面数和问题");
            Undo.PerformUndo();
            for (int i = 0; i < 8; i++) yield return null;
            Check(rightRow.subtreeTriangles == 4 && rightRow.childProblem.Contains("丢失的材质"), $"撤销删除恢复汇总：children={right.transform.childCount}, triangles={rightRow.subtreeTriangles}, issues={rightRow.childProblem}");
            extra.transform.SetParent(right.transform);
            double timeout = EditorApplication.timeSinceStartup + 3;
            while (rightRow.subtreeTriangles != 16 && EditorApplication.timeSinceStartup < timeout) { WorkspaceHierarchyInsight.Get(right); yield return null; }
            Check(leftRow.subtreeTriangles == 0 && rightRow.subtreeTriangles == 16, $"普通脚本移动物体后两侧汇总刷新：{leftRow.subtreeTriangles}/{rightRow.subtreeTriangles}，子项 {left.transform.childCount}/{right.transform.childCount}，当前 {Insight(left).subtreeTriangles}/{Insight(right).subtreeTriangles}");
            UnityEngine.Object.DestroyImmediate(extra);
            timeout = EditorApplication.timeSinceStartup + 3;
            while (rightRow.subtreeTriangles != 4 && EditorApplication.timeSinceStartup < timeout) { WorkspaceHierarchyInsight.Get(right); yield return null; }
            Check(rightRow.subtreeTriangles == 4, "普通脚本删除物体后刷新汇总");
        }
        public static void ShowUI()
        {
            Guard();
            EditorSceneManager.OpenScene(AssetDatabase.LoadAssetAtPath<SceneAsset>(Root + "/Renamed.unity") ? Root + "/Renamed.unity" : Root + "/Avatar.unity");
            var parent = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name.Contains("Avatar"));
            if (!parent.GetComponent<Animator>()) parent.AddComponent<Animator>(); if (!parent.GetComponent<AudioSource>()) parent.AddComponent<AudioSource>();
            if (!parent.transform.Find("Armature")) new GameObject("Armature").transform.SetParent(parent.transform);
            Workspace.SetColor(parent,2,false); Workspace.SetIcon(parent,"AvatarMask On Icon",false);
            Workspace.SetColor(Root+"/Outfit",4,true); Workspace.SetIcon(Root+"/Outfit","PrefabModel Icon",false);
            var data = WorkspaceAppearanceData.instance; data.bookmarks.Clear();
            WorkspaceAppearanceStore.ToggleBookmark(parent,true); WorkspaceAppearanceStore.ToggleBookmark(AssetDatabase.LoadAssetAtPath<DefaultAsset>(Root+"/Outfit"),true);
            data.Options(false).twoLineNames = true; data.Options(false).animate = data.Options(true).animate = true; data.Persist();
            EditorSceneManager.SaveOpenScenes();
            CleanupMarks.Set(TextureCleanup.Scan(new TextureCleanupSettings(), false, null, false, true, true, true));
            Selection.activeGameObject = parent;
            EditorWindow.GetWindow(typeof(EditorWindow).Assembly.GetType("UnityEditor.SceneHierarchyWindow")).Show();
            EditorWindow.GetWindow(typeof(EditorWindow).Assembly.GetType("UnityEditor.ProjectBrowser")).Show();
            WorkspaceNavigator.Open();
        }
        [MenuItem("VRC 素材库/临时工程验证/组件浮窗")]
        public static void InspectFixtureComponent()
        {
            GuardFixture(); var go = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name.Contains("Avatar"));
            WorkspaceComponentPopup.Open(go.GetComponent<AudioSource>());
        }
        static WorkspaceHierarchyInsight.Row Insight(GameObject go)
        {
            for (int i = 0; i < 10000; i++)
            {
                var row = WorkspaceHierarchyInsight.Get(go);
                if (row != null) return row;
                WorkspaceHierarchyInsight.Tick();
            }
            throw new Exception("Hierarchy statistics did not finish");
        }
        static void InsightChecks()
        {
            var root = new GameObject("InsightRoot"); var cube = GameObject.CreatePrimitive(PrimitiveType.Cube); cube.transform.SetParent(root.transform);
            var broken = new GameObject("Broken"); broken.transform.SetParent(cube.transform); broken.AddComponent<MeshFilter>(); broken.AddComponent<MeshRenderer>().sharedMaterials = new Material[] { null };
            WorkspaceHierarchyInsight.Clear();
            var rootRow = Insight(root); var cubeRow = Insight(cube); var brokenRow = Insight(broken);
            Check(cubeRow.triangles == 12 && cubeRow.materials == 1 && cubeRow.Stats == "12 · 1 材质", "Mesh 行显示面数和材质数：" + cubeRow.Stats);
            Check(rootRow.Stats == "共 12", "根物体显示总面数：" + rootRow.Stats);
            Check(brokenRow.problem.Contains("没有 Mesh") && brokenRow.problem.Contains("丢失的材质"), "空 Mesh 和丢失材质标问题：" + brokenRow.problem);
            Check(cubeRow.problem.Length == 0 && cubeRow.childProblem.Contains("Broken") && rootRow.childProblem.Length > 0, "问题冒泡到所有父物体");
            Check(WorkspaceHierarchyInsight.ShortCount(70123) == "70.1k" && WorkspaceHierarchyInsight.ShortCount(999) == "999", "面数缩写");
            broken.GetComponent<MeshFilter>().sharedMesh = cube.GetComponent<MeshFilter>().sharedMesh; WorkspaceHierarchyInsight.Clear();
            Check(!Insight(broken).problem.Contains("Mesh"), "修好后问题消失");
            broken.GetComponent<MeshRenderer>().sharedMaterials = new Material[] { null }; WorkspaceHierarchyInsight.Clear();
            Debug.LogError("AI_DIAGNOSTICS_PROBE first line\nsecond (at Assets/Probe.cs:12)");
            var aiIssues = new System.Collections.Generic.List<AiIssue>(); AiDiagnostics.Console(aiIssues); AiDiagnostics.Scenes(aiIssues);
            var logged = aiIssues.FirstOrDefault(i => i.message == "AI_DIAGNOSTICS_PROBE first line");
            Check(logged != null && logged.kind == "console" && logged.stack.Contains("Assets/Probe.cs:12"), "AI 检查读到 Console 的错误和调用栈");
            Check(aiIssues.Any(i => i.kind == "scene" && i.@object.EndsWith("InsightRoot/Cube/Broken") && i.message.Contains("丢失的材质")), "AI 检查读到场景问题和物体路径");
            AiDiagnostics.Scan("probe-scan"); var aiFile = JsonUtility.FromJson<AiIssueFile>(File.ReadAllText("Library/VrcLibrary/ai-issues.json"));
            Check(aiFile.scan == "probe-scan" && aiFile.issues.Count > 0, "AI 检查写出结果文件");
            UnityEngine.Object.DestroyImmediate(root); WorkspaceHierarchyInsight.Clear();

            Directory.CreateDirectory("Assets/InsightSize/Sub"); File.WriteAllBytes("Assets/InsightSize/a.bin", new byte[1000]); File.WriteAllBytes("Assets/InsightSize/Sub/b.bin", new byte[500]); File.WriteAllBytes("Assets/InsightSize/Sub/b.bin.meta", new byte[9000]);
            Directory.CreateDirectory("Assets/InsightSize/Hidden~"); File.WriteAllBytes("Assets/InsightSize/Hidden~/c.bin", new byte[7000]);
            var sizes = WorkspaceFolderSizes.Scan(Directory.GetCurrentDirectory());
            Check(sizes["Assets/InsightSize/Sub"] == 500 && sizes["Assets/InsightSize"] == 1500, "文件夹大小含子文件夹，不算 meta 和隐藏文件夹");
            Check(WorkspaceFolderSizes.Format(1536) == "2 KB" && WorkspaceFolderSizes.Format(3L << 30) == "3 GB", "大小格式");
            Directory.Delete("Assets/InsightSize", true); File.Delete("Assets/InsightSize.meta");

            AssetDatabase.CreateFolder("Assets", "InsightPack"); AssetDatabase.CreateFolder("Assets/InsightPack", "Textures"); AssetDatabase.CreateFolder("Assets", "InsightLoose");
            File.WriteAllText("Assets/InsightLoose/l.txt", "x"); AssetDatabase.ImportAsset("Assets/InsightLoose/l.txt");
            string Id(string p) => AssetDatabase.AssetPathToGUID(p);
            Directory.CreateDirectory(Path.Combine("Library", "VrcLibrary"));
            File.WriteAllText(Path.Combine("Library", "VrcLibrary", "sources.json"), "{\"server\":\"http://nas:1/\",\"time\":1,\"items\":[{\"id\":\"item 1\",\"title\":\"Dress\",\"booth\":\"123\",\"guids\":[\"" + Id("Assets/InsightPack") + "\",\"" + Id("Assets/InsightPack/Textures") + "\"]},{\"id\":\"item2\",\"title\":\"Loose\",\"guids\":[\"" + Id("Assets/InsightLoose/l.txt") + "\"]}]}");
            WorkspaceSources.Reload();
            Check(WorkspaceSources.Of(Id("Assets/InsightPack"))?[0].title == "Dress", "素材来源标在最上层文件夹");
            Check(WorkspaceSources.Of(Id("Assets/InsightPack/Textures")) == null, "子文件夹不重复标来源");
            Check(WorkspaceSources.Of(Id("Assets/InsightLoose"))?[0].title == "Loose", "没有文件夹条目时用共同父文件夹");
            Check(WorkspaceSources.Url(WorkspaceSources.Of(Id("Assets/InsightPack"))[0]) == "http://nas:1/?item=item%201", "来源链接打开素材库详情");
            File.Delete(Path.Combine("Library", "VrcLibrary", "sources.json")); WorkspaceSources.Reload();
            Check(WorkspaceSources.Of(Id("Assets/InsightPack")) == null, "删掉来源文件后标记消失");
            AssetDatabase.DeleteAsset("Assets/InsightPack"); AssetDatabase.DeleteAsset("Assets/InsightLoose");
        }
        [MenuItem("VRC 素材库/临时工程验证/层级调色板")]
        public static void InspectFixturePalette()
        {
            GuardFixture(); var go = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name.Contains("Avatar"));
            WorkspacePalette.ShowObjects(new Rect(600,150,1,1),new[] { go });
        }
        [MenuItem("VRC 素材库/临时工程验证/场景选择器")]
        public static void InspectFixtureScenes() { GuardFixture(); WorkspaceSceneSelector.Open(new Rect(500,150,1,1),SceneManager.GetActiveScene()); }
        [MenuItem("VRC 素材库/临时工程验证/调色板编辑")]
        public static void InspectFixturePaletteEditor() { GuardFixture(); WorkspacePaletteEditor.Open(true); }
        static void GuardFixture()
        {
            if (!File.Exists("texture-cleanup-disposable.fixture") || File.ReadAllText("texture-cleanup-disposable.fixture") != "VRC texture cleanup test only") throw new Exception("不是专用临时工程");
        }
    }
}
