// 只在带标记的临时工程运行（0.129.0）：代码 / 配置里的字符串要像路径才保护资源；单独存成 .asset 的 BlendTree 算动画内容。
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
    internal static class PrecisionCleanupProbe
    {
        const string Root = "Assets/PrecisionFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string Abs(string path) => Path.Combine(TextureCleanup.Project, path);
        static TextureCleanupReport Scan()
        {
            var r = TextureCleanup.Scan(new TextureCleanupSettings(), false, null, false, true, true, true);
            Check(r.complete && r.grouped, "场景根引用图扫描成功：" + r.error); return r;
        }
        static TextureCleanupRow Row(TextureCleanupReport r, string name) => r.rows.Single(x => x.path == Root + name);
        static void Image(string path)
        {
            Directory.CreateDirectory(Path.GetDirectoryName(Abs(path)));
            var t = new Texture2D(4, 4); File.WriteAllBytes(Abs(path), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
        }

        internal static int Run()
        {
            foreach (var p in new[] { "Hair.png", "Textures/Body.png", "LiteralExt.png", "Unnamed.png" }) Image(Root + p);
            // 只是和文件名同名的单词（Hair）不算引用；带目录的无扩展名路径、带扩展名的文件名算
            File.WriteAllText(Abs(Root + "words.json"), "{\"word\":\"Hair\",\"resource\":\"Textures/Body\",\"file\":\"LiteralExt.png\"}");
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);

            var looseClip = new AnimationClip(); AssetDatabase.CreateAsset(looseClip, Root + "loose.anim");
            var looseTree = new BlendTree { name = "loose tree" }; looseTree.AddChild(looseClip);
            AssetDatabase.CreateAsset(looseTree, Root + "looseTree.asset");
            var usedClip = new AnimationClip(); AssetDatabase.CreateAsset(usedClip, Root + "used.anim");
            var usedTree = new BlendTree { name = "used tree" }; usedTree.AddChild(usedClip);
            AssetDatabase.CreateAsset(usedTree, Root + "usedTree.asset");
            var controller = AnimatorController.CreateAnimatorControllerAtPath(Root + "used.controller");
            controller.layers[0].stateMachine.AddState("tree").motion = usedTree;
            var go = new GameObject("Animated model"); go.AddComponent<Animator>().runtimeAnimatorController = controller;
            AssetDatabase.SaveAssets(); EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes();

            var report = Scan();
            Check(Row(report, "Hair.png").candidate, "代码里只和文件名同名的单词不再保护资源");
            Check(!Row(report, "Textures/Body.png").candidate, "带目录、不带扩展名的字符串路径（Resources.Load 式）仍保护资源");
            Check(!Row(report, "LiteralExt.png").candidate, "带扩展名的文件名字符串仍保护资源");
            Check(Row(report, "Unnamed.png").candidate, "没人提到的贴图照常是候选");
            var tree = Row(report, "looseTree.asset");
            Check(tree.candidate && tree.kind == "动画", "单独存成 .asset 的 BlendTree 算动画内容，没人用时是候选");
            Check(Row(report, "loose.anim").candidate && Row(report, "loose.anim").groupId == tree.groupId, "没人用的 BlendTree 不再把它的动画留住，两者同一关联组");
            Check(!Row(report, "usedTree.asset").candidate && !Row(report, "used.anim").candidate, "场景里控制器用到的 BlendTree 和它的动画保留");

            UnityEngine.Object.DestroyImmediate(go);
            EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes();
            return checks;
        }
    }
}
