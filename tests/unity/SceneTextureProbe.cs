using System;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    public static class SceneTextureProbe
    {
        const string Root = "Assets/SceneFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string FilePath(string path) => Path.Combine(TextureCleanup.Project, path);
        static Texture2D Image(string name)
        {
            var path = Root + name + ".png";
            Directory.CreateDirectory(Path.GetDirectoryName(FilePath(path)));
            var t = new Texture2D(16, 8); t.SetPixels(Enumerable.Repeat(Color.blue, 128).ToArray()); t.Apply();
            File.WriteAllBytes(FilePath(path), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
            AssetDatabase.ImportAsset(path, ImportAssetOptions.ForceSynchronousImport);
            return AssetDatabase.LoadAssetAtPath<Texture2D>(path);
        }
        static Material Mat(string name, Texture t)
        {
            var m = new Material(Shader.Find("Unlit/Texture") ?? Shader.Find("Standard")) { mainTexture = t };
            AssetDatabase.CreateAsset(m, Root + name + ".mat"); return m;
        }
        static TextureCleanupRow Row(TextureCleanupReport report, string name) => report.rows.Single(x => x.path == Root + name + ".png");
        static void Save()
        {
            AssetDatabase.SaveAssets();
            for (int i = 0; i < SceneManager.sceneCount; i++) if (SceneManager.GetSceneAt(i).isLoaded) EditorSceneManager.MarkSceneDirty(SceneManager.GetSceneAt(i));
            EditorSceneManager.SaveOpenScenes();
        }
        static TextureCleanupReport Scan(TextureCleanupSettings settings)
        {
            var r = TextureCleanup.Scan(settings, false, null, false, true);
            Check(r.complete && r.sceneMode, "场景整体扫描完成：" + r.error); return r;
        }

        public static int Run()
        {
            checks = 0;
            var main = SceneManager.GetActiveScene();
            Texture2D a = Image("modelA"), b = Image("hiddenModel"), sky = Image("skybox"), camera = Image("cameraSkybox"), light = Image("lightmap"), direction = Image("lightmapDirection"), mask = Image("shadowMask"), orphan = Image("orphan"), late = Image("becomesSkybox"), extraSky = Image("otherSceneSkybox");
            var modelA = new GameObject("Scene Model A"); modelA.AddComponent<MeshRenderer>().sharedMaterial = Mat("Model A", a);
            var modelB = new GameObject("Hidden Scene Model B"); modelB.AddComponent<MeshRenderer>().sharedMaterial = Mat("Model B", b); modelB.SetActive(false);
            RenderSettings.skybox = Mat("Scene Sky", sky);
            var cam = new GameObject("Scene Camera"); cam.AddComponent<Camera>(); cam.AddComponent<Skybox>().material = Mat("Camera Sky", camera);
            LightmapSettings.lightmaps = new[] { new LightmapData { lightmapColor = light, lightmapDir = direction, shadowMask = mask } };
            // 导入真实 PNG cubemap，保证它属于可清理的 TextureImporter 源图范围。
            Image("reflection");
            var importer = (TextureImporter)AssetImporter.GetAtPath(Root + "reflection.png");
            importer.textureShape = TextureImporterShape.TextureCube;
            importer.SaveAndReimport();
            var cube = AssetDatabase.LoadAssetAtPath<Cubemap>(Root + "reflection.png");
            Check(cube != null, "反射测试使用实际 Cubemap 源图");
            RenderSettings.customReflectionTexture = cube;
            Save();
            var settings = new TextureCleanupSettings();
            var report = Scan(settings);
            Check(Row(report, "modelA").sceneUsed && !Row(report, "modelA").candidate, "场景模型 A 的贴图强制保留");
            Check(Row(report, "hiddenModel").sceneUsed && !Row(report, "hiddenModel").candidate, "隐藏 / 非激活模型 B 的贴图强制保留");
            Check(Row(report, "skybox").sceneUsed && !Row(report, "skybox").candidate, "RenderSettings 天空盒贴图强制保留");
            Check(Row(report, "cameraSkybox").sceneUsed && !Row(report, "cameraSkybox").candidate, "相机独立天空盒贴图强制保留");
            Check(Row(report, "reflection").sceneUsed && !Row(report, "reflection").candidate, "自定义反射贴图强制保留");
            Check(new[] { "lightmap", "lightmapDirection", "shadowMask" }.All(n => Row(report, n).sceneUsed && !Row(report, n).candidate), "光照颜色 / 方向 / ShadowMask 强制保留");
            Check(Row(report, "orphan").candidate, "真正没有引用的贴图才可反选");
            // 绕过界面伪造过期候选，后端仍须重新检查并阻止回收。
            var protectedRow = Row(report, "skybox"); protectedRow.candidate = true;
            var result = TextureCleanup.Recycle(report, new[] { protectedRow.guid }, settings, false);
            Check(result.done == 0 && File.Exists(FilePath(protectedRow.path)), "伪造旧候选也不能移除天空盒引用");
            report = Scan(settings);
            var lateRow = Row(report, "becomesSkybox");
            // 新增天空盒引用不在旧扫描里，回收前应重新发现。
            RenderSettings.skybox = Mat("Late Sky", late); Save();
            result = TextureCleanup.Recycle(report, new[] { lateRow.guid }, settings, false);
            Check(result.done == 0 && File.Exists(FilePath(lateRow.path)), "回收前新增的天空盒引用被发现并保留");
            report = Scan(settings);
            var orphanRow = Row(report, "orphan");
            var additional = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Additive);
            SceneManager.SetActiveScene(additional);
            RenderSettings.skybox = Mat("Additional Scene Sky", extraSky);
            Check(EditorSceneManager.SaveScene(additional, Root + "Additional.unity"), "保存附加场景");
            bool refused = false;
            try { TextureCleanup.Recycle(report, new[] { orphanRow.guid }, settings, false); } catch (IOException) { refused = true; }
            Check(refused && File.Exists(FilePath(orphanRow.path)), "场景范围改变后旧反选清单失效");
            SceneManager.SetActiveScene(main); Save();
            report = Scan(settings);
            Check(Row(report, "otherSceneSkybox").sceneUsed && !Row(report, "otherSceneSkybox").candidate, "非当前但已加载场景的天空盒仍保留");
            result = TextureCleanup.Recycle(report, new[] { Row(report, "orphan").guid }, settings, false);
            Check(result.done == 1 && !File.Exists(FilePath(Root + "orphan.png")), "场景反选可以回收真正未使用源图");
            Check(TextureCleanup.Restore(result.directory).done == 1, "场景反选的回收仍可恢复");
            return checks;
        }
    }
}
