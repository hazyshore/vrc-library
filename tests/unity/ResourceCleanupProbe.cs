// 只在带标记的临时工程运行，验证内容资源按整个文件回收及跨类型引用保护。
using System;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    public sealed class CleanupConfigFixture : ScriptableObject { public UnityEngine.Object reference; }
    internal static class ResourceCleanupProbe
    {
        const string Root = "Assets/ResourceFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string Abs(string path) => Path.Combine(TextureCleanup.Project, path);
        static TextureCleanupReport Scan()
        {
            var r = TextureCleanup.Scan(new TextureCleanupSettings(), false, null, false, true, true);
            Check(r.complete && r.allResources, "全资源扫描完成：" + r.error); return r;
        }
        static TextureCleanupRow Row(TextureCleanupReport r, string name) => r.rows.Single(x => x.path == Root + name);
        static Mesh MeshAsset(string name)
        {
            var mesh = new Mesh { vertices = new[] { Vector3.zero, Vector3.right, Vector3.up }, triangles = new[] { 0, 1, 2 } };
            AssetDatabase.CreateAsset(mesh, Root + name); return mesh;
        }
        internal static int Run()
        {
            Directory.CreateDirectory(Abs(Root));
            var image = new Texture2D(8, 8);
            File.WriteAllBytes(Abs(Root + "onlyMaterial.png"), image.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(image);
            File.WriteAllText(Abs(Root + "model.obj"), "o Model\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n");
            File.WriteAllText(Abs(Root + "keep.shader"), "Shader \"CleanupKeep\" { SubShader { Pass {} } }");
            using (var wav = new BinaryWriter(File.Create(Abs(Root + "audio.wav"))))
            {
                wav.Write(System.Text.Encoding.ASCII.GetBytes("RIFF")); wav.Write(100);
                wav.Write(System.Text.Encoding.ASCII.GetBytes("WAVEfmt ")); wav.Write(16);
                wav.Write((short)1); wav.Write((short)1); wav.Write(16000); wav.Write(32000); wav.Write((short)2); wav.Write((short)16);
                wav.Write(System.Text.Encoding.ASCII.GetBytes("data")); wav.Write(64); wav.Write(new byte[64]);
            }
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            var mat = new Material(Shader.Find("Unlit/Texture")) { mainTexture = AssetDatabase.LoadAssetAtPath<Texture2D>(Root + "onlyMaterial.png") };
            AssetDatabase.CreateAsset(mat, Root + "unused.mat");
            var freeMesh = MeshAsset("unusedMesh.asset");
            var sceneMesh = MeshAsset("sceneMesh.asset");
            var prefabMesh = MeshAsset("prefabMesh.asset");
            var go = new GameObject("Preserved scene model"); go.AddComponent<MeshFilter>().sharedMesh = sceneMesh; go.AddComponent<MeshRenderer>(); go.SetActive(false);
            var prefab = new GameObject("Unused prefab"); prefab.AddComponent<MeshFilter>().sharedMesh = prefabMesh;
            PrefabUtility.SaveAsPrefabAsset(prefab, Root + "unused.prefab"); UnityEngine.Object.DestroyImmediate(prefab);
            var clip = new AnimationClip(); AssetDatabase.CreateAsset(clip, Root + "clip.anim");
            var controller = AnimatorController.CreateAnimatorControllerAtPath(Root + "controller.controller");
            controller.AddMotion(clip);
            var configMesh = MeshAsset("configMesh.asset");
            var config = ScriptableObject.CreateInstance<CleanupConfigFixture>(); config.reference = configMesh;
            AssetDatabase.CreateAsset(config, Root + "unknownConfig.asset");
            AssetDatabase.SaveAssets(); EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes();
            var report = Scan();
            Check(Row(report, "unused.mat").candidate && Row(report, "unused.mat").kind == "材质", "无外部引用材质可回收，自身不算引用");
            Check(!Row(report, "onlyMaterial.png").candidate, "未使用材质仍引用的图片继续保留");
            Check(Row(report, "unusedMesh.asset").candidate && Row(report, "unusedMesh.asset").kind == "模型 / 网格", "独立 Mesh 资源可识别并成为候选");
            Check(!Row(report, "sceneMesh.asset").candidate && Row(report, "sceneMesh.asset").sceneUsed, "非激活场景模型的网格强制保留");
            Check(Row(report, "unused.prefab").candidate && !Row(report, "prefabMesh.asset").candidate, "预制体可回收，其仍引用的网格保留");
            Check(Row(report, "controller.controller").candidate && !Row(report, "clip.anim").candidate, "动画控制器可回收，其动画依赖仍保留");
            Check(!Row(report, "configMesh.asset").candidate && !report.rows.Any(r => r.path == Root + "unknownConfig.asset" || r.path == Root + "keep.shader"), "着色器和自定义配置不回收，但其内容依赖受保护");
            Check(Row(report, "model.obj").candidate && Row(report, "model.obj").kind == "模型 / 网格", "模型文件按完整源文件识别，不拆子网格");
            Check(Row(report, "audio.wav").candidate && Row(report, "audio.wav").kind == "音频", "未引用音频可识别并成为候选");
            var settings = new TextureCleanupSettings();
            var meshRow = Row(report, "unusedMesh.asset");
            var meshHash = TextureCleanup.HashFile(Abs(meshRow.path));
            var result = TextureCleanup.Recycle(report, new[] { meshRow.guid }, settings, false);
            Check(result.done == 1 && !File.Exists(Abs(meshRow.path)), "独立网格按文件回收");
            Check(TextureCleanup.Restore(result.directory).done == 1 && TextureCleanup.HashFile(Abs(meshRow.path)) == meshHash && AssetDatabase.AssetPathToGUID(meshRow.path) == meshRow.guid, "网格内容和 GUID 可完整恢复");
            report = Scan(); var audioRow = Row(report, "audio.wav");
            result = TextureCleanup.Recycle(report, new[] { audioRow.guid }, settings, false);
            Check(result.done == 1 && !File.Exists(Abs(audioRow.path)), "音频按源文件回收");
            Check(TextureCleanup.Restore(result.directory).done == 1 && AssetDatabase.LoadAssetAtPath<AudioClip>(audioRow.path) != null, "音频及原导入设置可恢复");
            report = Scan(); var materialRow = Row(report, "unused.mat");
            result = TextureCleanup.Recycle(report, new[] { materialRow.guid }, settings, false);
            Check(result.done == 1 && Row(Scan(), "onlyMaterial.png").candidate, "先回收无引用材质，再扫描可发现解除引用的图片");
            Check(TextureCleanup.Restore(result.directory).done == 1 && AssetDatabase.LoadAssetAtPath<Material>(materialRow.path).mainTexture != null, "恢复材质后原贴图引用接回");
            report = Scan(); var prefabRow = Row(report, "unused.prefab");
            result = TextureCleanup.Recycle(report, new[] { prefabRow.guid }, settings, false);
            Check(result.done == 1 && Row(Scan(), "prefabMesh.asset").candidate, "回收预制体后解除网格引用");
            Check(TextureCleanup.Restore(result.directory).done == 1 && AssetDatabase.LoadAssetAtPath<GameObject>(prefabRow.path).GetComponent<MeshFilter>().sharedMesh != null, "恢复预制体后原网格引用接回");
            report = Scan(); var controllerRow = Row(report, "controller.controller");
            result = TextureCleanup.Recycle(report, new[] { controllerRow.guid }, settings, false);
            Check(result.done == 1 && Row(Scan(), "clip.anim").candidate, "回收动画控制器后解除动画引用");
            Check(TextureCleanup.Restore(result.directory).done == 1 && AssetDatabase.LoadAssetAtPath<AnimatorController>(controllerRow.path).animationClips.Contains(clip), "恢复控制器后动画引用接回");
            report = Scan(); var modelRow = Row(report, "model.obj");
            var modelHash = TextureCleanup.HashFile(Abs(modelRow.path));
            result = TextureCleanup.Recycle(report, new[] { modelRow.guid }, settings, false);
            Check(result.done == 1 && !File.Exists(Abs(modelRow.path)), "模型按完整源文件回收");
            Check(TextureCleanup.Restore(result.directory).done == 1 && TextureCleanup.HashFile(Abs(modelRow.path)) == modelHash && AssetDatabase.AssetPathToGUID(modelRow.path) == modelRow.guid, "模型源文件和导入 GUID 完整恢复");
            report = Scan(); modelRow = Row(report, "model.obj");
            var importedMesh = AssetDatabase.LoadAllAssetsAtPath(modelRow.path).OfType<Mesh>().First();
            var modelUser = new GameObject("Model submesh user"); modelUser.AddComponent<MeshFilter>().sharedMesh = importedMesh;
            EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes();
            result = TextureCleanup.Recycle(report, new[] { modelRow.guid }, settings, false);
            Check(result.done == 0 && File.Exists(Abs(modelRow.path)), "回收前新增子网格引用时整个模型文件保留");
            return checks;
        }
    }
}
