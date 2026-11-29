using System;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    public static class AvatarTextureProbe
    {
        const string Root = "Assets/AvatarFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string FilePath(string path) => Path.Combine(TextureCleanup.Project, path);
        static Texture2D MakeTexture(string name)
        {
            var path = Root + name + ".png";
            Directory.CreateDirectory(Path.GetDirectoryName(FilePath(path)));
            var t = new Texture2D(8, 8); t.SetPixels(Enumerable.Repeat(Color.magenta, 64).ToArray()); t.Apply();
            File.WriteAllBytes(FilePath(path), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
            AssetDatabase.ImportAsset(path, ImportAssetOptions.ForceSynchronousImport);
            return AssetDatabase.LoadAssetAtPath<Texture2D>(path);
        }
        static Material Material(string name, Texture texture)
        {
            var m = new Material(Shader.Find("Unlit/Texture") ?? Shader.Find("Standard"));
            m.mainTexture = texture; AssetDatabase.CreateAsset(m, Root + name + ".mat"); return m;
        }
        static TextureCleanupRow Row(TextureCleanupReport report, string name) => report.rows.Single(r => r.path == Root + name + ".png");
        static void Saved() { AssetDatabase.SaveAssets(); EditorSceneManager.SaveOpenScenes(); }

        public static int Run()
        {
            checks = 0;
            Directory.CreateDirectory(FilePath(Root)); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            Texture2D used = MakeTexture("used"), inactive = MakeTexture("inactive"), animated = MakeTexture("animated"), cookie = MakeTexture("componentCookie"), other = MakeTexture("otherAvatar"), orphan = MakeTexture("orphan"), editor = MakeTexture("editorOnly"), old = MakeTexture("variantBase"), replacement = MakeTexture("variantOverride"), protectedOutside = MakeTexture("protectedOutside"), stale = MakeTexture("becomesUsed");
            var group = new GameObject("SharedSceneRoot");
            var avatar = new GameObject("Selected Avatar"); avatar.transform.SetParent(group.transform);
            avatar.AddComponent<MeshRenderer>().sharedMaterial = Material("Avatar Material", used);
            var child = new GameObject("Inactive outfit"); child.transform.SetParent(avatar.transform); child.AddComponent<MeshRenderer>().sharedMaterial = Material("Inactive Material", inactive); child.SetActive(false);
            var edit = new GameObject("Editor helper"); edit.transform.SetParent(avatar.transform); edit.tag = "EditorOnly"; edit.AddComponent<MeshRenderer>().sharedMaterial = Material("Editor Material", editor);
            var sibling = new GameObject("Other Avatar"); sibling.transform.SetParent(group.transform); sibling.AddComponent<MeshRenderer>().sharedMaterial = Material("Other Material", other);
            var light = avatar.AddComponent<Light>(); light.type = LightType.Spot; light.cookie = cookie;
            var clip = new AnimationClip();
            AnimationUtility.SetObjectReferenceCurve(clip, EditorCurveBinding.PPtrCurve("", typeof(MeshRenderer), "material._MainTex"), new[] { new ObjectReferenceKeyframe { time = 0, value = animated } });
            AssetDatabase.CreateAsset(clip, Root + "Swap.anim");
            var controller = AnimatorController.CreateAnimatorControllerAtPath(Root + "FX.controller");
            controller.layers[0].stateMachine.AddState("swap").motion = clip;
            avatar.AddComponent<Animator>().runtimeAnimatorController = controller;
            var parent = Material("Parent Variant", old);
            var variant = new Material(parent); variant.parent = parent; variant.SetTexture("_MainTex", replacement);
            AssetDatabase.CreateAsset(variant, Root + "Child Variant.mat");
            var variantObject = new GameObject("Variant outfit"); variantObject.transform.SetParent(avatar.transform); variantObject.AddComponent<MeshRenderer>().sharedMaterial = variant;
            AssetDatabase.CreateFolder(Root.TrimEnd('/'), "Protected");
            var protectionMat = Material("Protected/Material", protectedOutside);
            var settings = new TextureCleanupSettings(); settings.folders.Add(new TextureFolderRule { path = Root + "Protected" });
            Saved();
            var usage = AvatarTextureUsage.Collect(avatar);
            Check(usage.paths.Contains(Root + "used.png"), "Avatar 收集当前材质贴图");
            Check(usage.paths.Contains(Root + "inactive.png"), "Avatar 收集非激活衣服贴图");
            Check(usage.paths.Contains(Root + "animated.png"), "Avatar 收集控制器动画换图");
            Check(usage.paths.Contains(Root + "componentCookie.png"), "Avatar 收集非材质组件贴图");
            Check(!usage.paths.Contains(Root + "otherAvatar.png"), "不会沿父物体收集兄弟 Avatar");
            Check(!usage.paths.Contains(Root + "editorOnly.png"), "EditorOnly 组件不算 Avatar 实际使用");
            Check(usage.paths.Contains(Root + "variantOverride.png") && !usage.paths.Contains(Root + "variantBase.png"), "材质变体只保留生效的覆盖贴图");
            var report = TextureCleanup.Scan(settings, false, avatar, true);
            Check(report.complete && report.avatarMode && report.avatar == avatar, "Avatar 反选扫描完成");
            Check(Row(report, "used").avatarUsed && !Row(report, "used").candidate, "Avatar 使用项不能回收");
            Check(Row(report, "orphan").candidate && !Row(report, "orphan").otherReferenced, "反选包含未使用且无其它引用的源图");
            Check(!Row(report, "otherAvatar").candidate && Row(report, "otherAvatar").otherReferenced, "其它模型专用图标注引用且不进入回收候选");
            Check(!Row(report, "protectedOutside").candidate, "保护文件夹的外部依赖不被反选绕过");
            var result = TextureCleanup.Recycle(report, new[] { Row(report, "otherAvatar").guid }, settings, false);
            Check(result.done == 0 && File.Exists(FilePath(Root + "otherAvatar.png")), "未允许时不能移除其它模型引用");
            report = TextureCleanup.Scan(settings, false, avatar, true);
            var before = Row(report, "becomesUsed");
            avatar.GetComponent<MeshRenderer>().sharedMaterial.mainTexture = stale; Saved();
            result = TextureCleanup.Recycle(report, new[] { before.guid }, settings, false);
            Check(result.done == 0 && File.Exists(FilePath(before.path)), "回收前重新收集 Avatar 新增的引用");
            report = TextureCleanup.Scan(settings, false, avatar, true);
            var orphanRow = Row(report, "orphan");
            var wrongTarget = new TextureCleanupReport { complete = true, avatarMode = true, avatar = null, rows = report.rows };
            bool refused = false;
            try { TextureCleanup.Recycle(wrongTarget, new[] { orphanRow.guid }, settings, false); } catch (IOException) { refused = true; }
            Check(refused && File.Exists(FilePath(orphanRow.path)), "Avatar 丢失时禁止回收，不能退回工程模式");
            var noTarget = TextureCleanup.Scan(settings, false, null, true);
            Check(!noTarget.complete, "未指定 Avatar 时不生成反选清单");
            var conservative = TextureCleanup.Scan(settings, false);
            Check(conservative.complete && !Row(conservative, "otherAvatar").candidate, "原工程级模式仍保留其它模型引用");
            return checks;
        }
    }
}
