// 只在带标记的临时工程运行（0.130.0）：桌面版发起的工程瘦身——扫描结果写给桌面版、回收要在 Unity 里确认才删。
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
    internal static class BridgeCleanupProbe
    {
        const string Root = "Assets/BridgeFixture/";
        static int checks;
        static void Check(bool value, string text) { if (!value) throw new Exception(text); checks++; Debug.Log("CLEANUP_CHECK " + text); }
        static string Abs(string path) => Path.Combine(TextureCleanup.Project, path);
        static BridgeState Read() => JsonUtility.FromJson<BridgeState>(File.ReadAllText(CleanupBridge.StatePath));

        internal static int Run()
        {
            var confirm = CleanupBridge.Confirm;
            try
            {
                Directory.CreateDirectory(Abs(Root));
                var t = new Texture2D(4, 4); File.WriteAllBytes(Abs(Root + "chain.png"), t.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(t);
                AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
                var mat = new Material(Shader.Find("Unlit/Texture")) { mainTexture = AssetDatabase.LoadAssetAtPath<Texture2D>(Root + "chain.png") };
                AssetDatabase.CreateAsset(mat, Root + "chain.mat");
                var go = GameObject.CreatePrimitive(PrimitiveType.Cube); go.GetComponent<MeshRenderer>().sharedMaterial = mat;
                PrefabUtility.SaveAsPrefabAsset(go, Root + "chain.prefab"); UnityEngine.Object.DestroyImmediate(go);
                AssetDatabase.SaveAssets(); EditorSceneManager.MarkSceneDirty(SceneManager.GetActiveScene()); EditorSceneManager.SaveOpenScenes();

                CleanupBridge.RunScan("scan-1");
                var s = Read();
                Check(s.state == "done" && s.id == "scan-1", "桌面版发起的扫描把结果写进 cleanup.json：" + s.error);
                int Index(string name) => s.rows.FindIndex(r => r.path == Root + name);
                int prefab = Index("chain.prefab"), material = Index("chain.mat"), png = Index("chain.png");
                Check(prefab >= 0 && s.rows[prefab].candidate && s.rows[material].candidate && s.rows[png].candidate, "整条没人用的链都是候选");
                Check(s.rows[prefab].deps.Contains(material) && s.rows[material].deps.Contains(png), "写出候选之间的引用，桌面版能算哪些会因为未选的引用者保留");
                Check(s.rows[prefab].group == s.rows[png].group && s.rows[prefab].group > 0, "同一关联组");
                Check(CleanupMarks.Has && CleanupMarks.MarkOf(s.rows[png].guid) == "未用" && CleanupMarks.MarkOf(AssetDatabase.AssetPathToGUID(Root.TrimEnd('/'))) == "未用", "扫描后 Project 窗口标出没用到的文件和整个没用到的文件夹");
                var guids = new List<string> { s.rows[prefab].guid, s.rows[material].guid, s.rows[png].guid };

                Check(!CleanupBridge.PrepareRecycle("old-scan", guids) && Read().state == "error", "扫描编号对不上（Unity 重新加载过、或旧的扫描）就拒绝回收");
                Check(CleanupBridge.PrepareRecycle("scan-1", guids) && Read().state == "confirming", "回收请求先进入等 Unity 里确认");
                string asked = null;
                CleanupBridge.Confirm = (title, text) => { asked = text; return false; };
                CleanupBridge.RunRecycle("scan-1", guids);
                Check(Read().state == "canceled" && File.Exists(Abs(Root + "chain.png")) && File.Exists(Abs(Root + "chain.prefab")), "在 Unity 里点取消就不删任何文件");
                Check(asked != null && asked.Contains("可回收 3 项"), "确认框里写清可回收多少项");
                CleanupBridge.Confirm = (title, text) => true;
                CleanupBridge.RunRecycle("scan-1", guids);
                s = Read();
                Check(s.state == "recycled" && s.done == 3 && !File.Exists(Abs(Root + "chain.png")) && !File.Exists(Abs(Root + "chain.prefab")), "在 Unity 里确定后整组回收：" + s.error + string.Join(";", s.errors));
                Check(!CleanupBridge.PrepareRecycle("scan-1", guids), "回收过后同一次扫描不能再用，要重新扫描");
                Check(TextureCleanup.Restore(s.resultDir).done == 3 && AssetDatabase.LoadAssetAtPath<GameObject>(Root + "chain.prefab") != null, "回收记录可以整组恢复");
                // 只选被引用的贴图：没选的预制体 / 材质还引用它，确认后也不删
                CleanupBridge.RunScan("scan-2");
                s = Read();
                var onlyPng = new List<string> { s.rows.First(r => r.path == Root + "chain.png").guid };
                CleanupBridge.PrepareRecycle("scan-2", onlyPng);
                CleanupBridge.RunRecycle("scan-2", onlyPng);
                Check(Read().done == 0 && File.Exists(Abs(Root + "chain.png")), "只选被没选的候选引用的贴图时，确认后也保留");
            }
            finally { CleanupBridge.Confirm = confirm; }
            // 缩略图：png 直接读源文件缩到最长边 256、保持比例；源文件改了就重新生成
            var wide = new Texture2D(1024, 512); File.WriteAllBytes(Abs(Root + "wide.png"), wide.EncodeToPNG()); UnityEngine.Object.DestroyImmediate(wide);
            AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport);
            var wideGuid = AssetDatabase.AssetPathToGUID(Root + "wide.png");
            CleanupPreviews.Make(wideGuid);
            var thumb = CleanupPreviews.Load(wideGuid);
            Check(thumb != null && thumb.width == 256 && thumb.height == 128 && CleanupPreviews.Fresh(wideGuid), "png 缩略图缩到 256、保持比例，并缓存");
            UnityEngine.Object.DestroyImmediate(thumb);
            File.SetLastWriteTimeUtc(Abs(Root + "wide.png"), DateTime.UtcNow.AddMinutes(5));
            Check(!CleanupPreviews.Fresh(wideGuid), "源文件改过后缓存作废");
            return checks;
        }
    }
}
