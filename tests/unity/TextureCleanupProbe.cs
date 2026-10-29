// 由 scripts/test_texture_cleanup.py 编成 DLL，只在 build/ 下的新建临时 Unity 工程运行。
// 不安装进用户工程，也不加入发布的 Unity 插件。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    public static class TextureCleanupProbe
    {
        const string Root = "Assets/CleanupFixture/";
        static int checks;
        static void Check(bool yes, string message)
        {
            if (!yes) throw new Exception(message);
            checks++; Debug.Log("CLEANUP_CHECK " + message);
        }
        static string Abs(string path) => Path.Combine(TextureCleanup.Project, path);
        static void Image(string path, Color color)
        {
            Directory.CreateDirectory(Path.GetDirectoryName(Abs(path)));
            var t = new Texture2D(8, 16, TextureFormat.RGBA32, false);
            t.SetPixels(Enumerable.Repeat(color, 128).ToArray()); t.Apply();
            File.WriteAllBytes(Abs(path), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
        }
        static TextureCleanupRow Row(TextureCleanupReport r, string path) => r.rows.Single(x => x.path == Root + path);
        static TextureCleanupReport Scan(TextureCleanupSettings s)
        {
            var r = TextureCleanup.Scan(s, false);
            Check(r.complete, "完整扫描成功：" + r.error);
            return r;
        }
        static void Mat(string path, string texture)
        {
            var shader = Shader.Find("Unlit/Texture") ?? Shader.Find("Standard");
            if (shader == null) throw new Exception("临时工程缺少测试着色器");
            var m = new Material(shader) { mainTexture = AssetDatabase.LoadAssetAtPath<Texture2D>(Root + texture) };
            AssetDatabase.CreateAsset(m, Root + path);
        }

        public static void ShowUI()
        {
            var marker = Path.Combine(TextureCleanup.Project, "texture-cleanup-disposable.fixture");
            if (!File.Exists(marker) || File.ReadAllText(marker) != "VRC texture cleanup test only") throw new Exception("不是专用临时工程，拒绝打开验证窗口");
            TextureCleanup.TestTrashRoot = Path.GetFullPath(Path.Combine(TextureCleanup.Project, "..", "test-trash"));
            EditorApplication.CallbackFunction ready = null;
            ready = () =>
            {
                if (EditorApplication.isCompiling || EditorApplication.isUpdating) return;
                EditorApplication.update -= ready;
                TextureCleanupWindow.Open();
                var window = EditorWindow.GetWindow<TextureCleanupWindow>();
                typeof(TextureCleanupWindow).GetField("sceneMode", System.Reflection.BindingFlags.NonPublic | System.Reflection.BindingFlags.Instance).SetValue(window, true);
                window.position = new Rect(100, 100, 900, 680);
            };
            EditorApplication.update += ready;
        }

        public static void Run()
        {
            try
            {
                // 防止误把此测试当作用户工程里的菜单或批处理入口运行。
                var marker = Path.Combine(TextureCleanup.Project, "texture-cleanup-disposable.fixture");
                if (!File.Exists(marker) || File.ReadAllText(marker) != "VRC texture cleanup test only") throw new Exception("不是专用临时工程，拒绝测试");
                TextureCleanup.TestTrashRoot = Path.GetFullPath(Path.Combine(TextureCleanup.Project, "..", "test-trash"));
                Directory.CreateDirectory(Abs(Root));
                foreach (var p in new[] { "unused.png", "used.png", "Keep/keep.png", "KeepExtra/boundary.png", "Resources/dynamic.png", "Editor/icon.png", "literal.png", "stale.png", "later-used.png", "later-protected.png", "conflict.png", "corrupt.png", "animated.png", "Shared/texture.png" }) Image(Root + p, Color.red);
                AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
                Check(EditorSceneManager.SaveScene(scene, Root + "Example.unity"), "保存测试场景");
                Mat("UnusedMaterial.mat", "used.png"); // 材质即使没挂到场景，也不能删它的贴图。
                Mat("SharedMaterial.mat", "Shared/texture.png");
                var go = GameObject.CreatePrimitive(PrimitiveType.Cube);
                go.GetComponent<Renderer>().sharedMaterial = AssetDatabase.LoadAssetAtPath<Material>(Root + "SharedMaterial.mat");
                PrefabUtility.SaveAsPrefabAsset(go, Root + "Keep/Preserved.prefab");
                UnityEngine.Object.DestroyImmediate(go);
                var clip = new AnimationClip();
                AnimationUtility.SetObjectReferenceCurve(clip, EditorCurveBinding.PPtrCurve("", typeof(MeshRenderer), "material._MainTex"), new[] { new ObjectReferenceKeyframe { time = 0, value = AssetDatabase.LoadAssetAtPath<Texture2D>(Root + "animated.png") } });
                AssetDatabase.CreateAsset(clip, Root + "TextureSwap.anim");
                File.WriteAllText(Abs(Root + "loader.json"), "{\"image\":\"" + Root + "literal.png\"}");
                AssetDatabase.SaveAssets(); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                EditorSceneManager.SaveOpenScenes();
                var settings = new TextureCleanupSettings();
                settings.folders.Add(new TextureFolderRule { path = Root + "Keep" });
                TextureCleanup.SaveSettings(settings);
                Check(TextureCleanup.LoadSettings().folders.Single().path == Root + "Keep", "保护设置持久化");
                var report = Scan(settings);
                Check(Row(report, "unused.png").candidate, "无引用贴图成为候选");
                Check(!Row(report, "used.png").candidate, "未挂到场景的材质引用仍保留");
                Check(!Row(report, "animated.png").candidate, "动画贴图引用仍保留");
                Check(!Row(report, "Keep/keep.png").candidate, "保护目录里的未引用贴图保留");
                Check(Row(report, "KeepExtra/boundary.png").candidate, "保护目录按路径边界匹配");
                Check(!Row(report, "Resources/dynamic.png").candidate && !Row(report, "Editor/icon.png").candidate, "Resources 和编辑器资源自动保护");
                Check(!Row(report, "Shared/texture.png").candidate, "保护预制体引用的目录外贴图保留");
                Check(!Row(report, "literal.png").candidate, "配置里的字面加载路径保留");
                Check(string.IsNullOrEmpty(AssetDatabase.MoveAsset(Root + "Keep", Root + "RenamedKeep")), "测试保护目录重命名");
                var renamed = Scan(settings);
                Check(!Row(renamed, "RenamedKeep/keep.png").candidate, "保护目录按 GUID 跟随重命名");
                Check(string.IsNullOrEmpty(AssetDatabase.MoveAsset(Root + "RenamedKeep", Root + "Keep")), "还原测试目录名称");
                Check(TextureCleanup.Normalize("Assets/../outside.png") == null && TextureCleanup.Normalize("C:/secret.png") == null, "拒绝越界路径");
                var dirty = new GameObject("unsaved");
                EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene());
                Check(!TextureCleanup.Scan(settings, false).complete, "场景未保存时不能生成可清理结果");
                UnityEngine.Object.DestroyImmediate(dirty); EditorSceneManager.SaveOpenScenes();
                bool refused = false;
                try { TextureCleanup.Recycle(new TextureCleanupReport(), new[] { "x" }, settings, false); } catch (IOException) { refused = true; }
                Check(refused, "未完成的扫描不能回收");

                report = Scan(settings);
                var stale = Row(report, "stale.png");
                Image(stale.path, Color.blue);
                var result = TextureCleanup.Recycle(report, new[] { stale.guid }, settings, false);
                Check(result.done == 0 && File.Exists(Abs(stale.path)), "扫描后改变的图片不会被移除");
                report = Scan(settings);
                var laterUsed = Row(report, "later-used.png");
                Mat("AddedAfterScan.mat", "later-used.png"); AssetDatabase.SaveAssets();
                result = TextureCleanup.Recycle(report, new[] { laterUsed.guid }, settings, false);
                Check(result.done == 0 && File.Exists(Abs(laterUsed.path)), "扫描后新增引用会在回收前发现");
                report = Scan(settings);
                var laterProtected = Row(report, "later-protected.png");
                var protectedSettings = new TextureCleanupSettings();
                protectedSettings.folders.Add(new TextureFolderRule { path = Root.TrimEnd('/') });
                result = TextureCleanup.Recycle(report, new[] { laterProtected.guid }, protectedSettings, false);
                Check(result.done == 0 && File.Exists(Abs(laterProtected.path)), "回收前重新应用保护规则");

                report = Scan(settings);
                var unused = Row(report, "unused.png");
                var imageHash = TextureCleanup.HashFile(Abs(unused.path));
                var metaHash = TextureCleanup.HashFile(Abs(unused.path) + ".meta");
                result = TextureCleanup.Recycle(report, new[] { unused.guid }, settings, false);
                Check(result.done == 1 && !File.Exists(Abs(unused.path)) && !File.Exists(Abs(unused.path) + ".meta"), "图片和 meta 一起回收");
                var batch = TextureCleanup.ReadBatch(result.directory);
                Check(batch.entries.Single().guid == unused.guid && batch.entries.Single().state == "removed", "回收记录保存原路径和 GUID");
                var restored = TextureCleanup.Restore(result.directory);
                Check(restored.done == 1 && TextureCleanup.HashFile(Abs(unused.path)) == imageHash && TextureCleanup.HashFile(Abs(unused.path) + ".meta") == metaHash && AssetDatabase.AssetPathToGUID(unused.path) == unused.guid, "原图、原 meta、原 GUID 完整恢复");

                report = Scan(settings);
                var conflict = Row(report, "conflict.png");
                result = TextureCleanup.Recycle(report, new[] { conflict.guid }, settings, false);
                Image(conflict.path, Color.green); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                var replacement = TextureCleanup.HashFile(Abs(conflict.path));
                restored = TextureCleanup.Restore(result.directory);
                Check(restored.done == 0 && restored.skipped == 1 && TextureCleanup.HashFile(Abs(conflict.path)) == replacement, "恢复时不覆盖不同的同名文件");

                report = Scan(settings);
                var corrupt = Row(report, "corrupt.png");
                result = TextureCleanup.Recycle(report, new[] { corrupt.guid }, settings, false);
                File.AppendAllText(Path.Combine(result.directory, "files", corrupt.path), "corruption");
                restored = TextureCleanup.Restore(result.directory);
                Check(restored.done == 0 && !File.Exists(Abs(corrupt.path)), "损坏的回收文件不会恢复");
                Check(File.Exists(Abs(Root + "used.png")) && File.Exists(Abs(Root + "Resources/dynamic.png")) && File.Exists(Abs(Root + "Keep/keep.png")), "所有引用与保护资源始终保留");
                // 备份位置不可写时，原图片和 .meta 必须保留。
                var oldTrash = TextureCleanup.TestTrashRoot;
                var blocker = Path.Combine(TextureCleanup.Project, "trash-is-file");
                File.WriteAllText(blocker, "not a directory");
                report = Scan(settings);
                var blocked = Row(report, "unused.png");
                TextureCleanup.TestTrashRoot = blocker;
                result = TextureCleanup.Recycle(report, new[] { blocked.guid }, settings, false);
                Check(result.done == 0 && result.skipped == 1 && File.Exists(Abs(blocked.path)) && File.Exists(Abs(blocked.path) + ".meta"), "备份失败时不删除源文件或 meta");
                TextureCleanup.TestTrashRoot = oldTrash;
                // 模拟删除后、最终标记写入前退出：prepared 记录也必须能恢复。
                report = Scan(settings);
                blocked = Row(report, "unused.png");
                result = TextureCleanup.Recycle(report, new[] { blocked.guid }, settings, false);
                batch = TextureCleanup.ReadBatch(result.directory);
                batch.entries[0].state = "prepared";
                File.WriteAllText(Path.Combine(result.directory, "manifest.json"), JsonUtility.ToJson(batch));
                restored = TextureCleanup.Restore(result.directory);
                Check(restored.done == 1 && AssetDatabase.AssetPathToGUID(blocked.path) == blocked.guid, "未完成最终标记的回收记录仍能恢复");
                // 找不到启用的保护目录时停止检查，不能默默把保护当成关闭。
                AssetDatabase.CreateFolder(Root.TrimEnd('/'), "LostFolder");
                var lost = new TextureCleanupSettings();
                lost.folders.Add(new TextureFolderRule { path = Root + "LostFolder" });
                TextureCleanup.SaveSettings(lost);
                AssetDatabase.DeleteAsset(Root + "LostFolder");
                Check(!TextureCleanup.Scan(lost, false).complete, "保护目录消失时拒绝生成清理结果");
                TextureCleanup.SaveSettings(settings);
                checks += AvatarTextureProbe.Run();
                checks += SceneTextureProbe.Run();
                checks += ResourceCleanupProbe.Run();
                checks += GroupCleanupProbe.Run();
                checks += PrecisionCleanupProbe.Run();
                checks += BridgeCleanupProbe.Run();
                TextureCleanupWindowProbe.Run(checks);
            }
            catch (Exception e) { Debug.LogException(e); EditorApplication.Exit(1); }
        }
    }

    // 走真实 EditorApplication.delayCall，覆盖原先仅调用扫描核心时漏掉的窗口生命周期。
    internal static class TextureCleanupWindowProbe
    {
        static readonly System.Reflection.BindingFlags Flags = System.Reflection.BindingFlags.Instance | System.Reflection.BindingFlags.NonPublic;
        static object Field(TextureCleanupWindow w, string name) => typeof(TextureCleanupWindow).GetField(name, Flags).GetValue(w);
        static void Invoke(TextureCleanupWindow w, string name) => typeof(TextureCleanupWindow).GetMethod(name, Flags).Invoke(w, null);
        static void Check(bool ok, string text) { if (!ok) throw new Exception(text); Debug.Log("CLEANUP_CHECK " + text); }
        internal static void Run(int checks)
        {
            TextureCleanupWindow.Open();
            var w = EditorWindow.GetWindow<TextureCleanupWindow>();
            Check(((string)Field(w, "message")).Contains("尚未扫描"), "首次打开明确显示尚未扫描"); checks++;
            Invoke(w, "QueueScan"); Invoke(w, "QueueScan");
            Check((bool)Field(w, "scanQueued") && Field(w, "report") == null && ((string)Field(w, "message")).Contains("请求已收到"), "提交扫描立即反馈且重复请求合并"); checks++;
            var start = EditorApplication.timeSinceStartup;
            EditorApplication.CallbackFunction wait = null;
            wait = () =>
            {
                try
                {
                    if ((bool)Field(w, "scanQueued"))
                    {
                        if (EditorApplication.timeSinceStartup - start > 60) throw new Exception("延迟扫描未执行");
                        return;
                    }
                    EditorApplication.update -= wait;
                    var report = (TextureCleanupReport)Field(w, "report");
                    Check(report != null && report.complete && report.rows.Any(r => r.candidate), "真实延迟回调生成候选清单"); checks++;
                    Check(((string)Field(w, "message")).Contains("检查完成"), "完成状态可见"); checks++;
                    var selected = (System.Collections.Generic.HashSet<string>)Field(w, "selected");
                    selected.Clear(); selected.Add(report.rows.Single(r => r.path == "Assets/GroupFixture/group.png").guid);
                    var safe = (System.Collections.Generic.HashSet<string>)typeof(TextureCleanupWindow).GetMethod("SafePaths", Flags).Invoke(w, null);
                    Check(safe.Count == 0, "界面仅勾选下游贴图时预览可回收数量为零"); checks++;
                    Invoke(w, "CompleteSelectedGroups");
                    safe = (System.Collections.Generic.HashSet<string>)typeof(TextureCleanupWindow).GetMethod("SafePaths", Flags).Invoke(w, null);
                    Check(selected.Count == 4 && safe.Count == 4, "补全所选关联组后界面预览四项可回收"); checks++;
                    selected.Clear();
                    typeof(TextureCleanupWindow).GetMethod("PickFolder", Flags).Invoke(w, new object[] { new TextureCleanupWindow.FolderNode { path = "Assets/GroupFixture" }, true });
                    Check(selected.Count == report.rows.Count(r => r.candidate && !r.sceneUsed && !r.otherReferenced && r.path.StartsWith("Assets/GroupFixture/")) && selected.Count >= 4, "勾一个文件夹就选上里面所有可回收的"); checks++;
                    typeof(TextureCleanupWindow).GetMethod("PickFolder", Flags).Invoke(w, new object[] { new TextureCleanupWindow.FolderNode { path = "Assets/GroupFixture" }, false });
                    Check(selected.Count == 0, "再取消文件夹就全部取消"); checks++;
                    selected.Add(report.rows.Single(r => r.path == "Assets/GroupFixture/group.png").guid);
                    Invoke(w, "CompleteSelectedGroups");
                    typeof(TextureCleanupWindow).GetField("kindFilter", Flags).SetValue(w, 2);
                    var visible = (System.Collections.Generic.IEnumerable<TextureCleanupRow>)typeof(TextureCleanupWindow).GetMethod("VisibleRows", Flags).Invoke(w, null);
                    Check(visible.Any() && visible.All(r => r.kind == "材质"), "窗口可以单独筛选材质候选"); checks++;
                    Invoke(w, "OnEnable");
                    Check(Field(w, "report") == null && ((string)Field(w, "message")).Contains("已失效"), "重载明确使旧清单失效而不显示空白"); checks++;
                    EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene());
                    Invoke(w, "Scan");
                    Check(!((TextureCleanupReport)Field(w, "report")).complete && ((string)Field(w, "message")).Contains("先保存"), "场景未保存显示具体失败原因"); checks++;
                    EditorSceneManager.SaveOpenScenes();
                    // 所有目录都保护，零候选必须有完成说明，不能只有空表。
                    var settings = new TextureCleanupSettings();
                    settings.folders.Add(new TextureFolderRule { path = "Assets" });
                    typeof(TextureCleanupWindow).GetField("settings", Flags).SetValue(w, settings);
                    Invoke(w, "Scan");
                    report = (TextureCleanupReport)Field(w, "report");
                    Check(report.complete && report.rows.All(r => !r.candidate) && ((string)Field(w, "message")).Contains("候选为 0"), "零候选明确显示完成和核对指引"); checks++;
                    Invoke(w, "QueueScan"); Invoke(w, "OnDisable"); Invoke(w, "RunQueuedScan");
                    Check(!(bool)Field(w, "scanQueued") && Field(w, "report") == null, "关窗取消待执行扫描不复用旧结果"); checks++;
                    w.Close();
                    var output = "{\"passed\":" + checks + ",\"project\":\"temporary fixture only\"}";
                    File.WriteAllText(Path.Combine(TextureCleanup.Project, "cleanup-test-result.json"), output);
                    Debug.Log("TEXTURE_CLEANUP_TESTS_PASSED " + checks);
                    EditorApplication.Exit(0);
                }
                catch (Exception e) { EditorApplication.update -= wait; Debug.LogException(e); EditorApplication.Exit(1); }
            };
            EditorApplication.update += wait;
        }
    }
}
