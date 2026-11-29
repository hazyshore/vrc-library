// 场景根闭包、候选组边界、循环引用与整批回滚；仅临时工程 DLL。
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
    public sealed class CleanupLinkFixture : MonoBehaviour { public UnityEngine.Object link; }
    public sealed class CleanupDeleteFailureFixture : AssetModificationProcessor
    {
        internal static string failPath;
        internal static int attempts;
        internal static bool partialDelete;
        static AssetDeleteResult OnWillDeleteAsset(string path, RemoveAssetOptions options)
        {
            if (failPath != null)
            {
                attempts++;
                if (path == failPath)
                {
                    if (partialDelete) { File.Delete(Path.Combine(TextureCleanup.Project, path)); File.Delete(Path.Combine(TextureCleanup.Project, path) + ".meta"); }
                    return AssetDeleteResult.FailedDelete;
                }
            }
            return AssetDeleteResult.DidNotDelete;
        }
    }
    internal static class GroupCleanupProbe
    {
        const string Root = "Assets/GroupFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string Abs(string path) => Path.Combine(TextureCleanup.Project, path);
        static TextureCleanupSettings Settings() => new TextureCleanupSettings();
        static TextureCleanupReport Scan(TextureCleanupSettings settings = null)
        {
            var r = TextureCleanup.Scan(settings ?? Settings(), false, null, false, true, true, true);
            Check(r.complete && r.grouped && r.graph != null, "场景根引用图扫描成功：" + r.error); return r;
        }
        static TextureCleanupRow Row(TextureCleanupReport r, string name) => r.rows.Single(x => x.path == Root + name);
        static void Save() { AssetDatabase.SaveAssets(); EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes(); }
        static string[] Chain = { "group.prefab", "group.mat", "groupMesh.asset", "group.png" };
        static TextureCleanupRow[] ChainRows(TextureCleanupReport r) => Chain.Select(p => Row(r, p)).ToArray();
        static TextureCleanupResult Recycle(TextureCleanupReport r, IEnumerable<TextureCleanupRow> rows) => TextureCleanup.Recycle(r, rows.Select(x => x.guid), Settings(), false);
        static GameObject Prefab(string path, UnityEngine.Object link)
        {
            var go = new GameObject(path); go.AddComponent<CleanupLinkFixture>().link = link;
            var result = PrefabUtility.SaveAsPrefabAsset(go, Root + path); UnityEngine.Object.DestroyImmediate(go); return result;
        }
        internal static int Run()
        {
            Directory.CreateDirectory(Abs(Root));
            var t = new Texture2D(8, 8); File.WriteAllBytes(Abs(Root + "group.png"), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            var mat = new Material(Shader.Find("Unlit/Texture")) { mainTexture = AssetDatabase.LoadAssetAtPath<Texture2D>(Root + "group.png") };
            AssetDatabase.CreateAsset(mat, Root + "group.mat");
            var mesh = new Mesh { vertices = new[] { Vector3.zero, Vector3.up, Vector3.right }, triangles = new[] { 0, 1, 2 } };
            AssetDatabase.CreateAsset(mesh, Root + "groupMesh.asset");
            var go = new GameObject("Unused complete chain");
            go.AddComponent<MeshFilter>().sharedMesh = mesh; go.AddComponent<MeshRenderer>().sharedMaterial = mat;
            var prefab = PrefabUtility.SaveAsPrefabAsset(go, Root + "group.prefab"); UnityEngine.Object.DestroyImmediate(go); Save();
            var report = Scan(); var chain = ChainRows(report);
            Check(chain.All(r => r.candidate), "未使用预制体→材质/网格→贴图整链均成为候选，不再只列第一层");
            Check(chain.Select(r => r.groupId).Distinct().Count() == 1 && chain.All(r => r.groupSize == 4), "跨类型资源归入同一关联组");
            var result = Recycle(report, new[] { Row(report, "group.png") });
            Check(result.done == 0 && result.skipped == 1 && Chain.All(p => File.Exists(Abs(Root + p))), "只选贴图时未选材质/预制体形成保留边界，拒绝删除");
            report = Scan(); result = Recycle(report, new[] { Row(report, "group.mat"), Row(report, "group.png") });
            Check(result.done == 0 && result.skipped == 2, "漏选上游预制体时递归保留材质和贴图");
            report = Scan(); chain = ChainRows(report);
            var hashes = chain.ToDictionary(r => r.path, r => TextureCleanup.HashFile(Abs(r.path)));
            result = Recycle(report, chain);
            Check(result.done == 4 && Chain.All(p => !File.Exists(Abs(Root + p))), "选择完整引用链时一次回收整组");
            var batch = TextureCleanup.ReadBatch(result.directory);
            Check(batch.atomicGroup && batch.entries.Count == 4 && batch.entries.All(e => e.state == "removed"), "完整备份和可恢复事务记录覆盖整组");
            var restored = TextureCleanup.Restore(result.directory);
            Check(restored.done == 4 && chain.All(r => TextureCleanup.HashFile(Abs(r.path)) == hashes[r.path] && AssetDatabase.AssetPathToGUID(r.path) == r.guid), "整组恢复原内容、路径和 GUID");
            prefab = AssetDatabase.LoadAssetAtPath<GameObject>(Root + "group.prefab");
            Check(prefab.GetComponent<MeshFilter>().sharedMesh != null && prefab.GetComponent<MeshRenderer>().sharedMaterial.mainTexture != null, "恢复后预制体、网格、材质、贴图引用全部接回");

            // 非激活场景引用保护完整闭包。
            go = new GameObject("Hidden protected model"); go.AddComponent<MeshFilter>().sharedMesh = AssetDatabase.LoadAssetAtPath<Mesh>(Root + "groupMesh.asset");
            go.AddComponent<MeshRenderer>().sharedMaterial = AssetDatabase.LoadAssetAtPath<Material>(Root + "group.mat"); go.SetActive(false); Save();
            report = Scan();
            Check(!Row(report, "groupMesh.asset").candidate && !Row(report, "group.mat").candidate && !Row(report, "group.png").candidate, "隐藏模型引用的完整依赖闭包强制保留");
            UnityEngine.Object.DestroyImmediate(go); Save();

            var keep = new TextureCleanupSettings(); keep.folders.Add(new TextureFolderRule { path = Root.TrimEnd('/') });
            Check(ChainRows(Scan(keep)).All(r => !r.candidate), "保护目录内的整组资源保留");
            var preset = ScriptableObject.CreateInstance<CleanupConfigFixture>(); preset.reference = prefab;
            AssetDatabase.CreateAsset(preset, Root + "keepConfig.asset"); Save();
            Check(ChainRows(Scan()).All(r => !r.candidate), "不参与清理的自定义配置作为根保护整条引用链");
            AssetDatabase.DeleteAsset(Root + "keepConfig.asset");
            File.WriteAllText(Abs(Root + "dynamic.json"), "{\"prefab\":\"" + Root + "group.prefab\"}"); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            Check(ChainRows(Scan()).All(r => !r.candidate), "代码/配置字面路径作为根保护整条引用链");
            AssetDatabase.DeleteAsset(Root + "dynamic.json");

            // 未打开场景同样是根，不把它专用的资源列入候选。
            var active = SceneManager.GetActiveScene();
            var extra = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Additive); SceneManager.SetActiveScene(extra);
            go = (GameObject)PrefabUtility.InstantiatePrefab(prefab, extra);
            EditorSceneManager.SaveScene(extra, Root + "Unloaded.unity"); EditorSceneManager.CloseScene(extra, true); SceneManager.SetActiveScene(active);
            Check(ChainRows(Scan()).All(r => !r.candidate), "未打开场景仍保护预制体及所有下游资源");
            AssetDatabase.DeleteAsset(Root + "Unloaded.unity"); Save();

            report = Scan(); chain = ChainRows(report);
            File.AppendAllText(Abs(Root + "group.prefab"), "\n# changed after scan\n"); AssetDatabase.ImportAsset(Root + "group.prefab", ImportAssetOptions.ForceSynchronousImport);
            result = Recycle(report, chain);
            Check(result.done == 0 && Chain.All(p => File.Exists(Abs(Root + p))), "上游文件扫描后变化时，下游也因保留边界而留下");

            report = Scan(); chain = ChainRows(report);
            TextureCleanup.TestAfterGroupBackup = () => File.WriteAllText(Abs(Root + "lateDynamic.json"), "{\"prefab\":\"" + Root + "group.prefab\"}");
            try { result = Recycle(report, chain); }
            finally { TextureCleanup.TestAfterGroupBackup = null; }
            Check(result.done == 0 && Chain.All(p => File.Exists(Abs(Root + p))), "备份后外部新增引用文件会先导入，再阻止整组删除");
            AssetDatabase.DeleteAsset(Root + "lateDynamic.json");
            report = Scan();
            TextureCleanup.TestAfterGroupBackup = () => { throw new OperationCanceledException(); };
            try { result = Recycle(report, ChainRows(report)); }
            finally { TextureCleanup.TestAfterGroupBackup = null; }
            Check(result.done == 0 && Chain.All(p => File.Exists(Abs(Root + p))) && TextureCleanup.ReadBatch(result.directory).entries.All(e => e.state == "restored"), "完整备份后取消仍不删除任何源文件");
            report = Scan();
            TextureCleanup.TestAfterGroupBackup = () => { File.Delete(Abs(Root + "group.png")); File.Delete(Abs(Root + "group.png.meta")); };
            try { result = Recycle(report, ChainRows(report)); }
            finally { TextureCleanup.TestAfterGroupBackup = null; }
            Check(result.done == 0 && TextureCleanup.ReadBatch(result.directory).entries.Single(e => e.path == Root + "group.png").state == "prepared", "备份后源文件被外部移除时保留可恢复记录，不虚报本次已回收");
            Check(TextureCleanup.Restore(result.directory).done == 1 && File.Exists(Abs(Root + "group.png.meta")), "外部移除的文件仍可从完整备份按原 GUID 恢复");

            report = Scan(); chain = ChainRows(report);
            CleanupDeleteFailureFixture.failPath = report.rows.Where(r => chain.Any(x => x.guid == r.guid)).Skip(1).First().path;
            CleanupDeleteFailureFixture.attempts = 0;
            try { result = Recycle(report, chain); }
            finally { CleanupDeleteFailureFixture.failPath = null; }
            Check(CleanupDeleteFailureFixture.attempts >= 2 && result.done == 0 && Chain.All(p => File.Exists(Abs(Root + p))), "第二个文件删除失败时自动恢复已删除文件，不留半组");
            prefab = AssetDatabase.LoadAssetAtPath<GameObject>(Root + "group.prefab");
            Check(prefab.GetComponent<MeshRenderer>().sharedMaterial.mainTexture != null, "失败回滚后引用链仍然完整");

            report = Scan(); chain = ChainRows(report);
            CleanupDeleteFailureFixture.failPath = report.rows.First(r => chain.Any(x => x.guid == r.guid)).path;
            CleanupDeleteFailureFixture.partialDelete = true;
            try { result = Recycle(report, chain); }
            finally { CleanupDeleteFailureFixture.failPath = null; CleanupDeleteFailureFixture.partialDelete = false; }
            Check(result.done == 0 && Chain.All(p => File.Exists(Abs(Root + p)) && File.Exists(Abs(Root + p) + ".meta")), "首项删除返回失败但文件已部分移除时仍恢复图片和 meta");

            report = Scan(); result = Recycle(report, ChainRows(report));
            var originalBatch = result.directory;
            var replacement = new Material(Shader.Find("Unlit/Texture")); AssetDatabase.CreateAsset(replacement, Root + "group.mat"); Save();
            restored = TextureCleanup.Restore(originalBatch);
            Check(restored.done == 0 && restored.skipped == 4 && !File.Exists(Abs(Root + "group.prefab")), "组内一个位置有冲突时先拒绝整组恢复，不覆盖也不恢复半组");
            AssetDatabase.DeleteAsset(Root + "group.mat");
            Check(TextureCleanup.Restore(originalBatch).done == 4, "处理冲突后可完整恢复整组");

            // 候选内部的循环引用不应使整组永远不可清理。
            var a = Prefab("cycleA.prefab", null); var b = Prefab("cycleB.prefab", a);
            var edit = PrefabUtility.LoadPrefabContents(Root + "cycleA.prefab");
            edit.GetComponent<CleanupLinkFixture>().link = b; PrefabUtility.SaveAsPrefabAsset(edit, Root + "cycleA.prefab"); PrefabUtility.UnloadPrefabContents(edit); Save();
            report = Scan(); var cycles = new[] { Row(report, "cycleA.prefab"), Row(report, "cycleB.prefab") };
            Check(cycles.All(r => r.candidate && r.groupSize == 2), "循环引用孤岛可识别，遍历不死循环");
            result = Recycle(report, cycles); Check(result.done == 2, "无保留入边的循环引用组可回收");
            Check(TextureCleanup.Restore(result.directory).done == 2 && AssetDatabase.LoadAssetAtPath<GameObject>(Root + "cycleA.prefab").GetComponent<CleanupLinkFixture>().link != null, "循环引用组恢复后原引用接回");
            return checks;
        }
    }
}
