// 仅由临时工程探针 DLL 加载，不进入交付插件。
using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] public sealed class LegacyProbeId { public string globalObjectIdString; }
    [Serializable] public sealed class LegacyProbeStyle { public int colorIndex; public string iconNameOrGuid; public bool isIconRecursive, isColorRecursive; }
    [Serializable] public sealed class LegacyProbeMap { public List<LegacyProbeId> keys = new List<LegacyProbeId>(); public List<LegacyProbeStyle> values = new List<LegacyProbeStyle>(); }
    [Serializable] public sealed class LegacyProbeScene { public LegacyProbeMap goDatas_byGlobalId = new LegacyProbeMap(); }
    public sealed class LegacyProbeSceneComponent : MonoBehaviour { public LegacyProbeScene sceneData = new LegacyProbeScene(); }
    public sealed class WorkspaceHoverEventProbe : EditorWindow
    {
        internal EditorWindow owner;
        internal GameObject hovered;
        void OnGUI()
        {
            if (!owner || !hovered) return;
            WorkspaceTreeCommands.Observe(owner,hovered.GetInstanceID(),new Rect(5,5,200,18));
            WorkspaceTreeCommands.Handle(Event.current,true,owner);
        }
    }

    public static class WorkspaceParityProbe
    {
        const string Root = "Assets/ParityFixture";
        static int checks;
        static bool rules;
        static void Check(bool yes, string text) { if (!yes) throw new Exception(text); checks++; Debug.Log("WORKSPACE_PARITY " + text); }
        static void UndoStep() { Undo.FlushUndoRecordObjects(); Undo.IncrementCurrentGroup(); }
        static string GuidOf(string path) => AssetDatabase.AssetPathToGUID(path);
        static void Near(Color a, Color b, string text) => Check(Mathf.Abs(a.r-b.r) < .003f && Mathf.Abs(a.g-b.g) < .003f && Mathf.Abs(a.b-b.b) < .003f,text);
        static T Field<T>(object obj, string name) => (T)obj.GetType().GetField(name,BindingFlags.Instance|BindingFlags.NonPublic|BindingFlags.Public).GetValue(obj);
        [WorkspaceRule] static void FolderRule(WorkspaceFolder folder) { if (rules && folder.path == Root + "/Rules") { folder.icon = "Light Icon"; folder.color = 3; } }
        [WorkspaceRule] static void ObjectRule(WorkspaceGameObject obj) { if (rules && obj.name == "Rule Object") { obj.icon = "Camera Icon"; obj.color = 2; } }
        internal static int Run(EditorWindow projectWindow, EditorWindow hierarchyWindow)
        {
            if (!File.Exists("texture-cleanup-disposable.fixture") || File.ReadAllText("texture-cleanup-disposable.fixture") != "VRC texture cleanup test only") throw new Exception("不是专用临时工程");
            var data = WorkspaceAppearanceData.instance; data.Palette(false); data.Palette(true);
            var snapshot = JsonUtility.ToJson(data); int before = checks;
            try
            {
                data.foldersInMeta = data.hierarchyInScenes = false; data.folders = data.hierarchy = data.navigation = data.shortcuts = true;
                data.folderOptions = new WorkspaceFeatureOptions { animate = false }; data.hierarchyOptions = new WorkspaceFeatureOptions { animate = false };
                Directory.CreateDirectory(Root + "/A/B/C"); Directory.CreateDirectory(Root + "/Other"); Directory.CreateDirectory(Root + "/Team"); Directory.CreateDirectory(Root + "/Rules");
                Directory.CreateDirectory(Root + "/Textures"); Directory.CreateDirectory(Root + "/Mixed");
                var texture = new Texture2D(4,8); File.WriteAllBytes(Root + "/Textures/a.png",texture.EncodeToPNG()); File.WriteAllBytes(Root + "/Textures/b.png",texture.EncodeToPNG()); File.WriteAllBytes(Root + "/Mixed/a.png",texture.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(texture);
                File.WriteAllText(Root + "/Mixed/notes.txt","text is not a texture");
                AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                PaletteAndInheritance(); Preview(); Rules(); MetaStorage(); Legacy();
                var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene,NewSceneMode.Single);
                var parent = new GameObject("Parity Avatar"); var child = new GameObject("Child"); child.transform.SetParent(parent.transform);
                var grandchild = new GameObject("Grandchild"); grandchild.transform.SetParent(child.transform);
                var other = new GameObject("Other Parent"); new GameObject("Other Child").transform.SetParent(other.transform);
                EditorSceneManager.SaveScene(scene,Root + "/A.unity");
                HierarchyGuides(parent,child,grandchild);
                ObjectAndPrefab(parent,child); TeamScene(parent,child); SceneIdentity(parent); SceneSelection();
                NativeControls(projectWindow,hierarchyWindow); HoverAndPalette(hierarchyWindow); History(projectWindow); BookmarkOrder(); LegacyTeam(); CustomIcons();
                var icons = WorkspaceIcons.Available.ToArray(); Check(icons.Length > 500,"完整内置图标目录可枚举，不局限已使用图标"); Check(icons.Any(x => x == "Camera Icon") && icons.Any(x => x == "BoxCollider Icon"),"图标目录包含跨类别内置图标");
                WorkspacePaletteEditor.Validate(data.Palette(false));
                bool bad = false; try { WorkspacePaletteEditor.Validate(new WorkspacePaletteDefinition { saturation = float.PositiveInfinity }); } catch (IOException) { bad = true; }
                Check(bad,"调色板导入拒绝非有限颜色调整值");
                return checks - before;
            }
            finally
            {
                rules = false; WorkspacePaletteSession.Current?.Finish(false); JsonUtility.FromJsonOverwrite(snapshot,data); data.Persist();
                EditorSceneManager.SaveOpenScenes(); WorkspaceNativeWindow.Sync();
            }
        }
        static void HierarchyGuides(GameObject parent, GameObject child, GameObject grandchild)
        {
            var sibling = new GameObject("A sibling");
            sibling.transform.SetParent(parent.transform);
            try
            {
                WorkspaceHierarchyGuides.Clear();
                Check(!WorkspaceHierarchyGuides.Get(child.transform,false).last,"层级引导线按原生 Transform 顺序延续");
                Check(WorkspaceHierarchyGuides.Get(child.transform,true).last,"按名称排序使用独立的同级末项");
                Check((WorkspaceHierarchyGuides.Get(grandchild.transform,false).vertical & 2u) != 0,
                    "下级物体显示未结束的上级分支");
                sibling.hideFlags = HideFlags.HideInHierarchy;
                WorkspaceHierarchyGuides.Clear();
                Check(WorkspaceHierarchyGuides.Get(child.transform,false).last &&
                    (WorkspaceHierarchyGuides.Get(grandchild.transform,false).vertical & 2u) == 0,
                    "缓存失效后隐藏的同级物体不延长分支");
            }
            finally
            {
                UnityEngine.Object.DestroyImmediate(sibling);
                WorkspaceHierarchyGuides.Clear();
            }
        }
        static void PaletteAndInheritance()
        {
            var d = WorkspaceAppearanceData.instance; string a = GuidOf(Root + "/A"), b = GuidOf(Root + "/A/B");
            Check(d.Palette(false).colors.Count == 10 && d.Palette(true).colors.Count == 9,"两套默认调色板颜色数量与原版一致");
            Check(d.Palette(false).rows.Count == 5 && d.Palette(true).rows.Count == 6,"两套默认图标行与原版一致");
            WorkspaceAppearanceStore.SetFolders(new[] { a },new WorkspaceMark { colorIndex = 2, colorRecursive = true, icon = "Material Icon", iconRecursive = false });
            var value = WorkspaceAppearanceStore.Folder(Root + "/A/B"); Check(value.colorIndex == 2 && value.icon == "","颜色递归不连带图标递归");
            WorkspaceAppearanceStore.SetFolders(new[] { b },new WorkspaceMark { icon = "Camera Icon", iconRecursive = true });
            value = WorkspaceAppearanceStore.Folder(Root + "/A/B/C"); Check(value.icon == "Camera Icon" && value.colorIndex == 2,"最近图标与更上层颜色分别继承");
            Workspace.SetColor(Root + "/A/B",4,false); value = WorkspaceAppearanceStore.Folder(Root + "/A/B/C");
            Check(value.icon == "Camera Icon" && value.colorIndex == 2,"只改颜色不破坏图标递归，非递归颜色不传给孙级");
            var original = d.Palette(false).colors[1]; d.Palette(false).colors[1] = new Color(.2f,.6f,.8f); WorkspaceAppearance.Refresh();
            Near(WorkspaceAppearanceStore.Folder(Root + "/A/B/C").color,new Color(.2f,.6f,.8f),"修改调色板能更新已有编号的继承颜色"); d.Palette(false).colors[1] = original;
            Check(WorkspaceAppearance.InspectFolder(Root + "/Textures").icon == "Texture Icon","自动图标识别同类资源目录");
            Check(WorkspaceAppearance.InspectFolder(Root + "/Mixed").icon == "","混合资源目录不按多数强行生成自动图标");
            Check(!WorkspaceAppearance.InspectFolder(Root + "/Mixed").contents.Contains("TextAsset Icon"),"内容缩略图排除普通说明文本");
            Check(WorkspaceAppearance.InspectFolder(Root + "/Other").empty,"空目录状态可区分空心文件夹图标");
            var clone = JsonUtility.FromJson<WorkspacePaletteDefinition>(JsonUtility.ToJson(d.Palette(false))); clone.rows.Add(new WorkspaceIconRow("Camera Icon")); clone.rows[0].enabled = false;
            Check(clone.rows.Count == 6 && !clone.rows[0].enabled && clone.rows.Last().icons.Single() == "Camera Icon","图标行顺序、开关和自定内容可序列化");
        }
        static void Preview()
        {
            var d = WorkspaceAppearanceData.instance; string a = GuidOf(Root + "/A"), b = GuidOf(Root + "/Other");
            WorkspaceAppearanceStore.SetFolders(new[] { b },new WorkspaceMark { icon = "Light Icon", colorIndex = 5 }); UndoStep();
            var bytes = File.ReadAllBytes("ProjectSettings/VrcLibraryWorkspace.asset"); var ownA = WorkspaceAppearanceStore.OwnFolder(a).Copy();
            var session = new WorkspacePaletteSession(false,new[] { a,b }); session.Hover(6,null,true);
            Check(WorkspaceAppearanceStore.Folder(Root + "/A").colorIndex == 6 && WorkspaceAppearanceStore.Folder(Root + "/Other").colorIndex == 6,"悬停颜色可同时预览多个目标");
            Check(WorkspaceAppearanceStore.Folder(Root + "/A").icon == "Material Icon" && WorkspaceAppearanceStore.Folder(Root + "/Other").icon == "Light Icon","批量颜色预览保留各目标不同图标");
            Check(bytes.SequenceEqual(File.ReadAllBytes("ProjectSettings/VrcLibraryWorkspace.asset")),"悬停预览不写工程数据文件");
            session.Finish(false); Check(WorkspaceAppearanceStore.OwnFolder(a).colorIndex == ownA.colorIndex && WorkspaceAppearanceStore.OwnFolder(b).colorIndex == 5,"Esc / 失焦取消能完整还原批量初始状态");
            session = new WorkspacePaletteSession(false,new[] { a,b }); session.Hover(-1,"Mesh Icon",true); session.Finish(true); UndoStep();
            Check(WorkspaceAppearanceStore.OwnFolder(a).iconRecursive && WorkspaceAppearanceStore.OwnFolder(b).icon == "Mesh Icon","Alt 选择图标提交独立递归标志");
            Undo.PerformUndo(); Check(WorkspaceAppearanceStore.OwnFolder(a).icon == ownA.icon && WorkspaceAppearanceStore.OwnFolder(b).icon == "Light Icon","一次撤销还原整个批量图标提交");
            session = new WorkspacePaletteSession(false,new[] { a }); session.Hover(0,null,false); session.Finish(true); UndoStep();
            Check(!WorkspaceAppearanceStore.OwnFolder(a).HasColor && WorkspaceAppearanceStore.OwnFolder(a).icon == ownA.icon,"清除颜色不清除图标"); Undo.PerformUndo();
        }
        static void Rules()
        {
            rules = true; WorkspaceAppearance.Refresh();
            Check(WorkspaceAppearanceStore.Folder(Root + "/Rules").icon == "Light Icon","文件夹规则可提供默认图标");
            Workspace.SetIcon(Root + "/Rules","Camera Icon"); Check(WorkspaceAppearanceStore.Folder(Root + "/Rules").icon == "Camera Icon","手动图标优先于规则图标");
            var go = new GameObject("Rule Object"); Check(WorkspaceAppearanceStore.Object(go).colorIndex == 2,"物体规则可提供默认颜色");
            Workspace.SetColor(go,4); Check(WorkspaceAppearanceStore.Object(go).colorIndex == 4 && WorkspaceAppearanceStore.Object(go).icon == "Camera Icon","手动颜色和规则图标可独立组合");
            UnityEngine.Object.DestroyImmediate(go); rules = false;
        }
        static void MetaStorage()
        {
            var d = WorkspaceAppearanceData.instance; string guid = GuidOf(Root + "/Team"); var importer = AssetImporter.GetAtPath(Root + "/Team");
            const string other = "Other plugin data: untouched\n{custom:value}"; importer.userData = other; AssetDatabase.WriteImportSettingsIfDirty(Root + "/Team");
            d.foldersInMeta = true; UndoStep(); WorkspaceAppearanceStore.SetFolders(new[] { guid },new WorkspaceMark { colorIndex = 3, icon = "Mesh Icon", iconRecursive = true }); UndoStep();
            Check(importer.userData.StartsWith(other,StringComparison.Ordinal),"团队 meta 写入保留其它插件的 userData");
            Check(WorkspaceTeamStorage.ReadFolder(guid).colorIndex == 3 && WorkspaceAppearanceStore.OwnFolder(guid).icon == "Mesh Icon","团队标记直接从文件夹 meta 读取");
            Check(!d.folderMarks.Any(m => m.key == guid),"团队标记不写入共享的集中式标记表");
            Undo.PerformUndo(); Check(WorkspaceTeamStorage.ReadFolder(guid) == null && importer.userData == other,"团队 meta 配色撤销会还原实际 importer 数据");
            Undo.PerformRedo(); Check(WorkspaceTeamStorage.ReadFolder(guid)?.iconRecursive == true,"团队 meta 配色支持重做");
            WorkspaceTeamStorage.MergeFoldersBack(); d.foldersInMeta = false;
            Check(WorkspaceAppearanceStore.OwnFolder(guid).colorIndex == 3,"退出团队 meta 模式可合并回项目数据");
        }
        static void Legacy()
        {
            var d = WorkspaceAppearanceData.instance; var old = "GlobalObjectId_V1-2-11111111111111111111111111111111-123-0";
            string text = "  sceneDatas_byGuid:\n    keys:\n    - 11111111111111111111111111111111\n    values:\n    - goDatas_byGlobalId:\n        keys:\n        - globalObjectIdString: " + old + "\n        values:\n        - colorIndex: 4\n          iconNameOrGuid: \n          isIconRecursive: 0\n          isColorRecursive: 1\n  bookmarks: []\n";
            var marks = WorkspaceLegacyMigration.ReadMarks(text,true);
            Check(marks.Count == 1 && marks[0].icon == "" && marks[0].colorRecursive && marks[0].colorIndex == 4,"旧 YAML 空图标不会吞掉下一行字段");
            bool rejected = false; try { WorkspaceLegacyMigration.ReadMarks(text.Replace("        - colorIndex: 4\n",""),true); } catch (IOException) { rejected = true; }
            Check(rejected,"旧 YAML 键值数量错位会拒绝导入");
            Directory.CreateDirectory("legacy-test"); string path = "legacy-test/vFolders Data.asset", guid = GuidOf(Root + "/A");
            File.WriteAllText(path,"  folderDatas_byGuid:\n    keys:\n    - " + guid + "\n    values:\n    - iconNameOrGuid: Camera Icon\n      colorIndex: 7\n      isIconRecursive: 1\n      isColorRecursive: 0\n  bookmarks:\n  - guid: " + guid + "\n");
            var plan = WorkspaceLegacyMigration.Analyze(new[] { path },false); var before = File.ReadAllBytes(path);
            Check(plan.folders.Count == 1 && plan.bookmarks.Count == 1,"原插件缺席时仍能只读预览旧数据与书签");
            var existing = WorkspaceAppearanceStore.OwnFolder(guid).Copy(); string backup = WorkspaceLegacyMigration.Apply(plan,false,false,false);
            Check(File.Exists(backup) && WorkspaceAppearanceStore.OwnFolder(guid).icon == existing.icon,"导入先备份，默认保留我们的冲突标记");
            WorkspaceLegacyMigration.Apply(plan,true,false,false); Check(WorkspaceAppearanceStore.OwnFolder(guid).colorIndex == 7 && WorkspaceAppearanceStore.OwnFolder(guid).iconRecursive,"确认覆盖时完整导入独立递归字段");
            Check(before.SequenceEqual(File.ReadAllBytes(path)),"导入不修改原插件数据文件");
            File.AppendAllText(path,"# changed after preview\n"); rejected = false; try { WorkspaceLegacyMigration.Apply(plan,true,false,false); } catch (IOException) { rejected = true; }
            Check(rejected,"预览后源文件变化会拒绝应用");
            string golden = Path.Combine(Path.GetFullPath("../../workspace-enhancement/reference-data"),"vFolders Palette.asset");
            if (File.Exists(golden))
            {
                foreach (bool h in new[] { false,true })
                {
                    var file = Path.Combine(Path.GetDirectoryName(golden),h ? "vHierarchy Palette.asset" : "vFolders Palette.asset");
                    var p = WorkspaceLegacyMigration.ReadPalette(File.ReadAllText(file)); var defaults = WorkspacePaletteDefinition.Defaults(h);
                    Check(p.colors.Count == defaults.colors.Count && p.rows.Count == System.Text.RegularExpressions.Regex.Matches(File.ReadAllText(file), @"(?m)^  - builtinIcons:").Count,"本机原版调色板结构及自定行可完整读取：" + h);
                    if (EditorGUIUtility.isProSkin) for (int i = 0; i < p.colors.Count; i++) Near(p.colors[i],defaults.colors[i],"默认颜色对照原版数据：" + h + " / " + i);
                    Check(p.rows.Take(defaults.rows.Count).SelectMany(r => r.icons).SequenceEqual(defaults.rows.SelectMany(r => r.icons)),"默认内置图标及行内顺序对照原版：" + h);
                }
                var paths = Directory.GetFiles(Path.GetDirectoryName(golden),"*.asset"); var real = WorkspaceLegacyMigration.Analyze(paths,false);
                Check(real.folders.Count > 0 && real.objects.Count > 0 && real.bookmarks.Count > 0,"读取本机原版数据快照，不需要加载旧程序集");
            }
        }
        static void ObjectAndPrefab(GameObject parent, GameObject child)
        {
            WorkspaceAppearanceStore.SetObjects(new[] { parent },new WorkspaceMark { colorIndex = 3, colorRecursive = true, icon = "Camera Icon", iconRecursive = false });
            Check(WorkspaceAppearanceStore.Object(child).colorIndex == 3 && WorkspaceAppearanceStore.Object(child).icon == "","物体颜色递归不连带图标递归");
            Workspace.SetIcon(child,"Light Icon",true); Check(WorkspaceAppearanceStore.Object(child.transform.GetChild(0).gameObject).icon == "Light Icon","物体图标可独立向子项继承");
            var path = Root + "/Avatar.prefab"; var prefab = PrefabUtility.SaveAsPrefabAsset(parent,path); var before = File.ReadAllBytes(path);
            Workspace.SetColor(prefab,5,true); Workspace.SetIcon(prefab,"Mesh Icon",false);
            Check(before.SequenceEqual(File.ReadAllBytes(path)),"预制体外观不修改预制体源文件");
            var instance = (GameObject)PrefabUtility.InstantiatePrefab(prefab); instance.name = "Prefab Instance";
            Check(WorkspaceAppearanceStore.Object(instance).icon == "Mesh Icon","场景实例可读取预制体源图标");
            Workspace.SetColor(instance,6); Workspace.SetIcon(prefab,"AudioSource Icon");
            Check(WorkspaceAppearanceStore.Object(instance).colorIndex == 6 && WorkspaceAppearanceStore.Object(instance).icon == "AudioSource Icon","实例单独改颜色后仍跟随源预制体图标更新");
            EditorSceneManager.SaveOpenScenes();
            var stage = PrefabStageUtility.OpenPrefab(path); var key = WorkspaceAppearanceStore.ObjectKey(stage.prefabContentsRoot);
            Check(GlobalObjectId.TryParse(key,out var id) && id.identifierType == 1 && id.assetGUID.ToString() == GuidOf(path),"Prefab Mode 使用预制体资产稳定标识");
            Workspace.SetIcon(stage.prefabContentsRoot,"Camera Icon"); StageUtility.GoToMainStage();
            Check(WorkspaceAppearanceStore.Object(prefab).icon == "Camera Icon","Prefab Mode 配色与资产标记共用稳定数据");
        }
        static void TeamScene(GameObject parent, GameObject child)
        {
            var d = WorkspaceAppearanceData.instance; d.hierarchyInScenes = true; int count = parent.GetComponents<Component>().Length;
            var component = WorkspaceTeamStorage.Create(parent.scene);
            Check(component && component.gameObject.tag == "EditorOnly" && component.transform.parent == null,"团队数据只在显式创建的 EditorOnly 独立根上");
            Check(parent.GetComponents<Component>().Length == count,"创建团队数据不向 Avatar 挂组件");
            UndoStep(); Workspace.SetColor(child,7,true); UndoStep(); Check(component.Find(WorkspaceAppearanceStore.ObjectKey(child)).colorIndex == 7,"团队模式将物体外观写入场景数据组件");
            Undo.PerformUndo(); Check(WorkspaceAppearanceStore.Object(child).colorIndex != 7,"场景团队标记支持撤销");
            Undo.PerformRedo(); Check(WorkspaceAppearanceStore.Object(child).colorIndex == 7,"场景团队标记支持重做");
            WorkspaceTeamStorage.MergeScenesBack(); d.hierarchyInScenes = false;
            Check(WorkspaceAppearanceStore.OwnObject(child).colorIndex == 7,"退出场景团队模式可合并回项目数据"); EditorSceneManager.SaveOpenScenes();
        }
        static void SceneIdentity(GameObject parent)
        {
            var d = WorkspaceAppearanceData.instance; string before = WorkspaceAppearanceStore.ObjectKey(parent); Workspace.SetColor(parent,4);
            EditorSceneManager.SaveScene(parent.scene,Root + "/SavedAs.unity");
            Check(WorkspaceAppearanceStore.ObjectKey(parent) != before && WorkspaceAppearanceStore.Object(parent).colorIndex == 4,"场景另存为后物体外观跟随新 GUID");
            var after = WorkspaceAppearanceStore.ObjectKey(parent); EditorSceneManager.OpenScene(Root + "/SavedAs.unity");
            Check(WorkspaceAppearanceStore.ResolveObject(after) && WorkspaceAppearanceStore.Object(WorkspaceAppearanceStore.ResolveObject(after)).colorIndex == 4,"另存为后的标记能在重开场景后恢复");
            Check(AssetDatabase.CopyAsset(Root + "/SavedAs.unity",Root + "/Copied.unity"),"创建场景复制夹具"); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            WorkspaceSceneCopies.Import(new[] { Root + "/Copied.unity" }); EditorSceneManager.OpenScene(Root + "/Copied.unity");
            var copied = SceneManager.GetActiveScene().GetRootGameObjects().First(g => g.name == "Parity Avatar");
            Check(WorkspaceAppearanceStore.Object(copied).colorIndex == 4,"复制场景的 local ID 标记映射到副本 GUID");
            var second = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene,NewSceneMode.Additive); EditorSceneManager.SaveScene(second,Root + "/MoveTarget.unity");
            Undo.MoveGameObjectToScene(copied,second,"跨场景移动测试"); Check(WorkspaceAppearanceStore.Object(copied).colorIndex == 4,"跨场景移动时保留原物体标记"); EditorSceneManager.SaveOpenScenes();
            var movedKey = WorkspaceAppearanceStore.ObjectKey(copied); EditorSceneManager.OpenScene(Root + "/MoveTarget.unity");
            Check(WorkspaceAppearanceStore.ResolveObject(movedKey) && WorkspaceAppearanceStore.Object(WorkspaceAppearanceStore.ResolveObject(movedKey)).colorIndex == 4,"跨场景保存并重开后标记稳定");
        }
        static void SceneSelection()
        {
            float compact = WorkspaceSceneSelector.Match("Kitchen Scene","ks",out var indexes); Check(!float.IsInfinity(compact) && indexes.Length == 2,"场景搜索支持非连续词首缩写");
            Check(float.IsInfinity(WorkspaceSceneSelector.Match("Kitchen Scene","zzz",out _)),"场景搜索能明确排除不匹配项");
            var a = SceneManager.GetActiveScene(); var b = EditorSceneManager.OpenScene(Root + "/A.unity",OpenSceneMode.Additive);
            Check(WorkspaceSceneSelector.OpenScene(Root + "/SavedAs.unity",false,GuidOf(b.path)),"场景选择器可替换指定场景");
            Check(SceneManager.GetSceneByPath(a.path).isLoaded && !SceneManager.GetSceneByPath(Root + "/A.unity").isLoaded && SceneManager.sceneCount == 2,"替换一个场景不关闭其它已加载场景");
            Check(WorkspaceSceneSelector.OpenScene(Root + "/Copied.unity",true) && SceneManager.sceneCount == 3,"Alt 叠加加载保留全部已加载场景");
        }
        static void NativeControls(EditorWindow p, EditorWindow h)
        {
            var d = WorkspaceAppearanceData.instance; d.Options(false).navigation = d.Options(true).navigation = true; d.navigation = true; WorkspaceNativeWindow.Sync();
            Check(p.rootVisualElement.Children().Count(e => e.name == "vrclib-workspace-navigation") == 1,"Project 重复同步不会叠加工具栏");
            var host = WorkspaceTreeCommands.Member(p,"m_Parent"); var handler = WorkspaceTreeCommands.Member(host,"m_OnGUI") as Delegate;
            Check(handler?.Method.DeclaringType == typeof(WorkspaceNativeWindow),"工具栏接管实际原生 GUI 宿主而非追加另一条栏");
            Check(WorkspaceNavigation.SetSearch(p,false,"notes"),"Project 搜索接入原生过滤器");
            Check((string)WorkspaceTreeCommands.Member(p,"m_SearchFieldText") == "notes","Project 原生搜索文本与新栏保持一致"); WorkspaceNavigation.SetSearch(p,false,"");
            Check(WorkspaceNavigation.SetSearch(h,true,"Parity"),"Hierarchy 搜索接入原生过滤器"); WorkspaceNavigation.SetSearch(h,true,"");
            d.Options(false).navigation = false; WorkspaceNativeWindow.Sync(); handler = WorkspaceTreeCommands.Member(host,"m_OnGUI") as Delegate;
            Check(handler?.Method.DeclaringType != typeof(WorkspaceNativeWindow) && !p.rootVisualElement.Children().Any(e => e.name == "vrclib-workspace-navigation"),"关闭导航后还原原生宿主委托与工具栏");
            d.Options(false).navigation = true; WorkspaceNativeWindow.Sync();
        }
        static void History(EditorWindow window)
        {
            var history = WorkspaceWindowHistory.Get(window); history.entries.Clear(); history.index = -1;
            var a = new WorkspaceViewSnapshot { folder = GuidOf(Root + "/A"), expanded = WorkspaceTreeCommands.Expanded(window,false), scroll = Vector2.zero };
            var b = new WorkspaceViewSnapshot { folder = GuidOf(Root + "/Other"), expanded = a.expanded, scroll = Vector2.zero };
            history.entries.Add(a); history.entries.Add(b); history.index = 1; WorkspaceWindowHistory.Save(window); WorkspaceWindowHistory.ForgetMemoryForTests();
            Check(WorkspaceWindowHistory.Get(window).entries.Count == 2 && WorkspaceWindowHistory.Get(window).index == 1,"窗口历史经过脚本会话序列化仍保留前进后退位置");
            Check(WorkspaceWindowHistory.Move(window,-1),"后退能恢复实际文件夹视图");
            var folders = (string[])WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(window,"m_SearchFilter"),"folders"); Check(folders.First() == Root + "/A","后退恢复目标文件夹而非仅改变选择");
            Check(WorkspaceWindowHistory.Move(window,1),"前进能返回实际文件夹视图");
            var another = EditorWindow.CreateInstance(window.GetType()) as EditorWindow; another.Show();
            Check(WorkspaceWindowHistory.Get(another).entries.Count == 0,"不同 Project 窗口的历史独立"); another.Close();
        }
        static void HoverAndPalette(EditorWindow hierarchy)
        {
            GameObject selected = new GameObject("Selected Scope"), hovered = new GameObject("Hovered Scope");
            Selection.activeGameObject = selected; EditorGUIUtility.editingTextField = false;
            var probe = ScriptableObject.CreateInstance<WorkspaceHoverEventProbe>(); probe.owner = hierarchy; probe.hovered = hovered; probe.wantsMouseMove = true; probe.ShowUtility();
            try
            {
                probe.SendEvent(new Event { type = EventType.MouseMove, mousePosition = new Vector2(20,12) });
                probe.SendEvent(new Event { type = EventType.KeyDown, keyCode = KeyCode.A, mousePosition = new Vector2(20,12) });
                Check(!hovered.activeSelf && selected.activeSelf && Selection.activeGameObject == selected,"A 操作真实 GUI 悬停项，不劫持其它选中物体");
                probe.SendEvent(new Event { type = EventType.MouseMove, mousePosition = new Vector2(20,80) });
                Check(WorkspaceTreeCommands.Hovered(hierarchy) == 0,"鼠标移入空白区后不保留旧悬停目标");
                probe.SendEvent(new Event { type = EventType.KeyDown, keyCode = KeyCode.X, mousePosition = new Vector2(20,80) });
                Check(hovered && selected,"空白区 X 不删除旧悬停项或其它选中项");
            }
            finally { probe.Close(); }
            var data = WorkspaceAppearanceData.instance; var before = JsonUtility.ToJson(data); hierarchy.Focus();
            WorkspacePalette.ShowObjects(new Rect(10,10,1,1),new[] { selected });
            var popup = Resources.FindObjectsOfTypeAll<WorkspacePalette>().Single();
            popup.SendEvent(new Event { type = EventType.MouseMove, mousePosition = new Vector2(62,20), alt = true });
            Check(WorkspaceAppearanceStore.Object(selected).colorIndex == 2,"浮动调色板实际鼠标事件触发悬停预览");
            popup.SendEvent(new Event { type = EventType.KeyDown, keyCode = KeyCode.Escape, mousePosition = new Vector2(62,20) });
            Check(!popup && WorkspaceAppearanceStore.Object(selected) == null && JsonUtility.ToJson(data) == before,"实际 Esc 关闭调色板并还原元数据");
            WorkspacePalette.ShowObjects(new Rect(10,10,1,1),new[] { selected }); popup = Resources.FindObjectsOfTypeAll<WorkspacePalette>().Single();
            popup.SendEvent(new Event { type = EventType.MouseDown, button = 0, mousePosition = new Vector2(62,20), alt = true });
            Check(JsonUtility.ToJson(data) == before,"调色板按下鼠标时仍是预览，不提前提交");
            popup.SendEvent(new Event { type = EventType.MouseDrag, button = 0, mousePosition = new Vector2(82,20), alt = true });
            Check(WorkspaceAppearanceStore.Object(selected).colorIndex == 3,"按住鼠标滑过其它色块可继续预览");
            popup.SendEvent(new Event { type = EventType.MouseUp, button = 0, mousePosition = new Vector2(82,20), alt = true }); UndoStep();
            Check(!popup && WorkspaceAppearanceStore.OwnObject(selected).colorIndex == 3 && WorkspaceAppearanceStore.OwnObject(selected).colorRecursive,"松开鼠标才提交最终色块及 Alt 递归");
            Undo.PerformUndo(); Check(WorkspaceAppearanceStore.Object(selected) == null,"实际 GUI 提交可一次撤销");
            WorkspacePalette.ShowObjects(new Rect(10,10,1,1),new[] { selected }); WorkspacePalette.ShowObjects(new Rect(10,10,1,1),new[] { selected });
            Check(Resources.FindObjectsOfTypeAll<WorkspacePalette>().Length == 0,"再次对同一目标打开调色板会切换关闭");
            UnityEngine.Object.DestroyImmediate(selected); UnityEngine.Object.DestroyImmediate(hovered);
        }
        static void BookmarkOrder()
        {
            var d = WorkspaceAppearanceData.instance; var one = new WorkspaceBookmark { key = GuidOf(Root + "/A"), hierarchy = false, label = "A" }; var two = new WorkspaceBookmark { key = GuidOf(Root + "/Other"), hierarchy = false, label = "Other" };
            d.bookmarks.Add(one); d.bookmarks.Add(two); WorkspaceBookmarkStrip.Reorder(false,two,0);
            Check(d.bookmarks.Where(b => !b.hierarchy).First() == two,"工具栏拖拽排序能移动到第一项");
            Check(AssetDatabase.MoveAsset(Root + "/Other",Root + "/Renamed Other") == "","创建书签改名夹具");
            Check(WorkspaceBookmarkStrip.Label(two) == "Renamed Other","工具栏书签标签跟随资源当前名称");
        }
        static void LegacyTeam()
        {
            var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene,NewSceneMode.Single); var go = new GameObject("Legacy Team Object"); EditorSceneManager.SaveScene(scene,Root + "/LegacyTeam.unity");
            var holder = new GameObject("Legacy Data") { tag = "EditorOnly" }; var component = holder.AddComponent<LegacyProbeSceneComponent>();
            component.sceneData.goDatas_byGlobalId.keys.Add(new LegacyProbeId { globalObjectIdString = WorkspaceAppearanceStore.ObjectKey(go) });
            component.sceneData.goDatas_byGlobalId.values.Add(new LegacyProbeStyle { colorIndex = 5, iconNameOrGuid = "Light Icon", isIconRecursive = true }); EditorSceneManager.SaveScene(scene);
            var importer = AssetImporter.GetAtPath(Root + "/Team"); importer.userData = "{\"iconNameOrGuid\":\"Camera Icon\",\"colorIndex\":4,\"isIconRecursive\":false,\"isColorRecursive\":true}"; AssetDatabase.WriteImportSettingsIfDirty(Root + "/Team");
            var beforeScene = File.ReadAllBytes(scene.path); var beforeMeta = File.ReadAllBytes(Root + "/Team.meta");
            var plan = WorkspaceLegacyMigration.Analyze(Array.Empty<string>(),true);
            Check(plan.objects.Any(m => m.key == WorkspaceAppearanceStore.ObjectKey(go) && m.icon == "Light Icon"),"无需运行原组件即可读取旧场景团队数据");
            Check(plan.folders.Any(m => m.key == GuidOf(Root + "/Team") && m.colorRecursive),"读取旧文件夹 userData 中的独立递归标记");
            Check(beforeScene.SequenceEqual(File.ReadAllBytes(scene.path)) && beforeMeta.SequenceEqual(File.ReadAllBytes(Root + "/Team.meta")),"团队数据预览保持场景和 meta 原字节不变");
        }
        static void CustomIcons()
        {
            var loader = typeof(EditorGUIUtility).GetMethod("LoadIcon",BindingFlags.Static|BindingFlags.Public|BindingFlags.NonPublic,null,new[] { typeof(string) },null);
            var native = loader.Invoke(null,new object[] { "Light Icon" }) as Texture;
            var icon = WorkspaceIcons.Get("Light Icon");
            Check(icon && native && icon==native && icon.width==native.width,"图标采用 Unity 当前主题与 DPI 的原生清晰资源");
            _ = WorkspaceIcons.Available.Count();
            Check(WorkspaceIcons.Get("Light Icon")==native,"打开完整图标目录不会覆盖高清绘制缓存");
            var image = new Texture2D(128,96,TextureFormat.RGBA32,false);
            image.SetPixels(Enumerable.Range(0,128*96).Select(i=>(i%128/8+i/128/8)%2==0?Color.white:Color.clear).ToArray()); image.Apply();
            const string source = "custom-icon-source.png"; File.WriteAllBytes(source,image.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(image); var bytes = File.ReadAllBytes(source);
            string key = WorkspaceIconCustomization.ImportImage(Path.GetFullPath(source)), path = AssetDatabase.GUIDToAssetPath(key);
            Check(path.StartsWith("Assets/VrcLibrary/WorkspaceIcons/",StringComparison.Ordinal) && bytes.SequenceEqual(File.ReadAllBytes(source)),"导入自定义图片创建独立副本且不修改原文件");
            var texture = AssetDatabase.LoadAssetAtPath<Texture2D>(path); var importer = (TextureImporter)AssetImporter.GetAtPath(path);
            Check(texture.width==128 && texture.height==96 && !importer.mipmapEnabled && importer.textureCompression==TextureImporterCompression.Uncompressed && importer.npotScale==TextureImporterNPOTScale.None,"新图标保留原分辨率、透明度且无压缩或 mipmap 模糊");
            Check(WorkspaceIconCustomization.AssetKey(texture,out var assetKey) && assetKey==key,"工程贴图可直接作为自定义图标");
            string spritePath = Root+"/custom-sprite.png"; File.Copy(source,spritePath,false); AssetDatabase.ImportAsset(spritePath,ImportAssetOptions.ForceSynchronousImport);
            var spriteImporter = (TextureImporter)AssetImporter.GetAtPath(spritePath); spriteImporter.textureType = TextureImporterType.Sprite; spriteImporter.spriteImportMode = SpriteImportMode.Single; spriteImporter.SaveAndReimport();
            var sprite = AssetDatabase.LoadAllAssetsAtPath(spritePath).OfType<Sprite>().First();
            Check(WorkspaceIconCustomization.AssetKey(sprite,out var spriteKey) && spriteKey==AssetDatabase.AssetPathToGUID(spritePath),"工程 Sprite 同样能选择为自定义图标");
            var originalImport = File.ReadAllBytes(path); string duplicate = WorkspaceIconCustomization.ImportImage(Path.GetFullPath(source));
            Check(duplicate!=key && originalImport.SequenceEqual(File.ReadAllBytes(path)),"同名图片导入生成新资产而不覆盖已有图标");
            WorkspaceIconCustomization.Add(true,key); var palette = WorkspaceAppearanceData.instance.Palette(true);
            int row = palette.rows.FindIndex(r=>r.icons.Contains(key)), slot = palette.rows[row].icons.IndexOf(key);
            Check(row>=0 && palette.rows[row].enabled,"自定义图片进入可见调色板行");
            var go = new GameObject("Custom Icon Target"); EditorSceneManager.SaveOpenScenes(); Workspace.SetColor(go,2); UndoStep();
            WorkspaceIconCustomization.Apply(true,new[] { WorkspaceAppearanceStore.ObjectKey(go) },key,true); UndoStep();
            Check(WorkspaceAppearanceStore.OwnObject(go).icon==key && WorkspaceAppearanceStore.OwnObject(go).iconRecursive && WorkspaceAppearanceStore.OwnObject(go).colorIndex==2,"自定义图标应用到对象并保留原颜色与独立递归");
            Undo.PerformUndo(); Check(string.IsNullOrEmpty(WorkspaceAppearanceStore.OwnObject(go).icon) && WorkspaceAppearanceStore.OwnObject(go).colorIndex==2,"自定义图标可撤销且不清除颜色");
            WorkspaceIconCustomization.Replace(true,row,slot,"Camera Icon"); Check(palette.rows[row].icons[slot]=="Camera Icon","调色板已有图标选项可以替换");
            WorkspacePalette.ShowObjects(new Rect(10,10,1,1),new[] { go }); var popup = Resources.FindObjectsOfTypeAll<WorkspacePalette>().Single();
            var point = new Vector2(popup.position.width*.75f,popup.position.height-17);
            popup.SendEvent(new Event { type=EventType.MouseDown,button=0,mousePosition=point }); popup.SendEvent(new Event { type=EventType.MouseUp,button=0,mousePosition=point });
            var picker = Resources.FindObjectsOfTypeAll<WorkspaceIconPicker>().SingleOrDefault(); Check(!popup && picker,"浮窗自定义图片按钮真实打开选择器");
            typeof(WorkspaceIconPicker).GetMethod("Choose",BindingFlags.Instance|BindingFlags.NonPublic).Invoke(picker,new object[] { key });
            Check(!picker && WorkspaceAppearanceStore.OwnObject(go).icon==key,"浮窗选择自定义图片后直接应用，无须寻找隐藏入口");
            string moved = Path.GetDirectoryName(path).Replace('\\','/')+"/renamed-custom-icon.png"; Check(AssetDatabase.MoveAsset(path,moved)=="","创建自定义图片改名夹具");
            Check(AssetDatabase.GUIDToAssetPath(WorkspaceAppearanceStore.OwnObject(go).icon)==moved && WorkspaceIcons.Get(key),"自定义图标按 GUID 跟随图片移动和重新导入");
        }
    }
}
