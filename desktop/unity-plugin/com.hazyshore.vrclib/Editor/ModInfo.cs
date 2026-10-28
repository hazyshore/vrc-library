// 改模信息：把场景里每个 Avatar 的信息写到工程的 Library/VrcLibrary/modinfo.json，桌面版（轮盘「改模信息」）读了显示。
// Unity 开着时，场景一有改动（加删物体、改组件、改参数资源）过 1.5 秒自动写一次，不用按运行。
// 按运行时另写一份 modinfo-play.json：进入运行模式 3 秒后（NDMF / Modular Avatar / AAO 已经在运行时合并、优化完）统计一次，
// 这份接近上传后的样子；退出运行模式后这份留着，下次运行再更新。
// 也可以手动：菜单「VRC 素材库 → 更新改模信息」。只读场景，不改任何东西；写文件先写临时文件再改名，桌面版不会读到一半。
// 场景里没有带 VRC Avatar Descriptor 的物体时，退而列出像模型的物体（有人形 Animator 或蒙皮网格的根物体）。
// 桌面版能请 Unity 打开工程里的某个场景：它写 Library/VrcLibrary/request.json，这里每秒看一次（只接受 Assets 里存在的 .unity）。
using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class ModReport
    {
        public int version = 1;
        public bool playMode;                  // 运行模式里导出的（NDMF 处理后）
        public string plugin;
        public string unity;
        public string scene;
        public long time;
        public List<AvatarInfo> avatars = new List<AvatarInfo>();
        public List<SceneInfo> scenes = new List<SceneInfo>(); // 工程 Assets 里的所有场景（桌面版可以让 Unity 打开其中一个）
    }

    [Serializable] internal sealed class SceneInfo { public string path; public bool loaded, active; }
    [Serializable] internal sealed class DesktopRequest { public string action = "", scene = ""; }

    [Serializable] internal sealed class AvatarInfo
    {
        public string name;
        public bool noDescriptor;              // 还没挂 VRC Avatar Descriptor 的模型（参数、视点读不到）
        public string rank;
        public float sizeX, sizeY, sizeZ;      // 包围盒（米）
        public float viewX, viewY, viewZ;      // 视点位置（相对 Avatar 根）
        public bool hasView;
        public List<RowInfo> stats = new List<RowInfo>();
        public List<TexInfo> textures = new List<TexInfo>();
        public List<MeshInfo> meshes = new List<MeshInfo>();
        public List<MatInfo> materials = new List<MatInfo>();
        public string paramsAsset, menuAsset;
        public List<ParamInfo> parameters = new List<ParamInfo>();
        public int syncedBits;
        public int menuControls;
        public List<PhysBoneInfo> physbones = new List<PhysBoneInfo>();
        public List<string> colliders = new List<string>();
        public List<LayerInfo> layers = new List<LayerInfo>();
        public int maComponents;               // Modular Avatar 的组件数（上传时才合并，这里的数值是合并前的）
    }

    [Serializable] internal sealed class RowInfo { public string label, display, rank, next, tip; }
    [Serializable] internal sealed class TexInfo { public string name, path, format; public int width, height; public float mb; public List<string> usedBy = new List<string>(); }
    [Serializable] internal sealed class MeshInfo { public string path; public long tris; public bool skinned, active; public int slots; }
    [Serializable] internal sealed class MatInfo { public string name, path, shader; public int users; }
    [Serializable] internal sealed class ParamInfo { public string name, type; public bool synced, saved; public float def; }
    [Serializable] internal sealed class PhysBoneInfo { public string path, root; public int transforms, colliders; }
    [Serializable] internal sealed class LayerInfo { public string type, controller; public int layers, parameters; }

    [InitializeOnLoad]
    internal static class ModInfoExporter
    {
        static double due = -1;

        static ModInfoExporter()
        {
            ObjectChangeEvents.changesPublished += (ref ObjectChangeEventStream stream) => Schedule();
            EditorApplication.hierarchyChanged += Schedule;
            EditorSceneManager.sceneOpened += (scene, mode) => Schedule();
            EditorApplication.update += Tick;
            EditorApplication.playModeStateChanged += state =>
            {
                if (state == PlayModeStateChange.EnteredPlayMode) playDue = EditorApplication.timeSinceStartup + 3;
                if (state == PlayModeStateChange.EnteredEditMode) Schedule();
            };
            Schedule();
        }

        static void Schedule() => due = EditorApplication.timeSinceStartup + 1.5;

        static double nextRequestCheck;
        static double playDue = -1;

        static void Tick()
        {
            if (EditorApplication.timeSinceStartup > nextRequestCheck)
            {
                nextRequestCheck = EditorApplication.timeSinceStartup + 1;
                CheckRequest();
            }
            if (playDue > 0 && EditorApplication.isPlaying && EditorApplication.timeSinceStartup > playDue)
            {
                playDue = -1;
                try { Export(true); } catch (Exception e) { Debug.LogWarning("[VRC 素材库] 写运行后的改模信息失败：" + e.Message); }
            }
            if (due < 0 || EditorApplication.timeSinceStartup < due) return;
            due = -1;
            if (EditorApplication.isPlayingOrWillChangePlaymode || EditorApplication.isCompiling || EditorApplication.isUpdating) return;
            try { Export(); } catch (Exception e) { Debug.LogWarning("[VRC 素材库] 写改模信息失败：" + e.Message); }
        }

        [MenuItem("VRC 素材库/更新改模信息", priority = 2)]
        static void ExportNow()
        {
            Export(EditorApplication.isPlaying);
            Debug.Log("[VRC 素材库] 改模信息已更新，桌面版轮盘「改模信息」里看。");
        }

        static string RequestPath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "request.json"));

        // 桌面版的请求：现在只有「打开场景」。当前场景有没保存的改动时，Unity 会先问要不要保存（选取消就不换）。
        static void CheckRequest()
        {
            var file = RequestPath;
            if (!File.Exists(file)) return;
            DesktopRequest req = null;
            try { req = JsonUtility.FromJson<DesktopRequest>(File.ReadAllText(file)); } catch { /* 写坏了就丢掉 */ }
            try { File.Delete(file); } catch { return; }
            if (req == null || req.action != "openScene" || EditorApplication.isPlayingOrWillChangePlaymode) return;
            var scene = req.scene ?? "";
            if (!scene.StartsWith("Assets/") || !scene.EndsWith(".unity") || scene.Contains("..") || AssetDatabase.LoadAssetAtPath<SceneAsset>(scene) == null) return;
            EditorApplication.delayCall += () =>
            {
                if (EditorSceneManager.SaveCurrentModifiedScenesIfUserWantsTo())
                {
                    EditorSceneManager.OpenScene(scene, OpenSceneMode.Single);
                    Schedule();
                }
            };
        }

        public static string ReportPath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "modinfo.json"));
        public static string PlayReportPath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "modinfo-play.json"));

        internal static void Export() => Export(false);

        internal static void Export(bool play)
        {
            var report = new ModReport
            {
                playMode = play,
                plugin = PluginVersion(),
                unity = Application.unityVersion,
                scene = SceneManager.GetActiveScene().name,
                time = DateTimeOffset.UtcNow.ToUnixTimeSeconds(),
            };
            var avatars = Avatars();
            bool fallback = avatars.Count == 0;
            if (fallback) avatars = ModelLikeRoots();
            foreach (var root in avatars)
            {
                var info = Collect(root);
                info.noDescriptor = fallback;
                report.avatars.Add(info);
            }
            var loaded = new HashSet<string>();
            for (int i = 0; i < SceneManager.sceneCount; i++) loaded.Add(SceneManager.GetSceneAt(i).path);
            var active = SceneManager.GetActiveScene().path;
            foreach (var guid in AssetDatabase.FindAssets("t:Scene", new[] { "Assets" }))
            {
                var p = AssetDatabase.GUIDToAssetPath(guid);
                report.scenes.Add(new SceneInfo { path = p, loaded = loaded.Contains(p), active = p == active });
            }
            report.scenes.Sort((x, y) => string.CompareOrdinal(x.path, y.path));
            var file = play ? PlayReportPath : ReportPath;
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            var tmp = file + ".tmp";
            File.WriteAllText(tmp, JsonUtility.ToJson(report));
            if (File.Exists(file)) File.Delete(file);
            File.Move(tmp, file);
        }

        static string PluginVersion()
        {
            var info = UnityEditor.PackageManager.PackageInfo.FindForAssembly(typeof(ModInfoExporter).Assembly);
            return info != null ? info.version : "";
        }

        internal static List<GameObject> Avatars()
        {
            var list = new List<GameObject>();
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i);
                if (!scene.isLoaded) continue;
                foreach (var go in scene.GetRootGameObjects())
                    foreach (var c in go.GetComponentsInChildren<Component>(true))
                        if (c != null && c.GetType().Name == "VRCAvatarDescriptor") list.Add(c.gameObject);
            }
            return list;
        }

        // 没有 Avatar Descriptor 时：像模型的根物体（带人形 Animator，或下面有蒙皮网格）
        static List<GameObject> ModelLikeRoots()
        {
            var list = new List<GameObject>();
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i);
                if (!scene.isLoaded) continue;
                foreach (var go in scene.GetRootGameObjects())
                {
                    var anim = go.GetComponent<Animator>();
                    if ((anim != null && anim.avatar != null && anim.avatar.isHuman) || go.GetComponentInChildren<SkinnedMeshRenderer>(true) != null) list.Add(go);
                }
            }
            return list;
        }

        static string PathOf(Transform t, Transform root)
        {
            if (t == root) return root.name;
            var parts = new List<string>();
            for (; t != null && t != root; t = t.parent) parts.Add(t.name);
            parts.Reverse();
            return string.Join("/", parts);
        }

        static AvatarInfo Collect(GameObject root)
        {
            var a = new AvatarInfo { name = root.name };
            var rows = PerformanceStats.Analyze(root);
            a.rank = RankName(PerformanceStats.Worst(rows));
            foreach (var r in rows)
                a.stats.Add(new RowInfo { label = r.Label, display = r.Display, rank = RankName(r.Rank), next = r.NextLimit, tip = r.Rank >= Rank.Medium ? r.Tip : "" });
            var boundsRow = rows.FirstOrDefault(r => r.BoundsLimits != null);
            if (boundsRow != null) { a.sizeX = boundsRow.BoundsSize.x; a.sizeY = boundsRow.BoundsSize.y; a.sizeZ = boundsRow.BoundsSize.z; }

            // ---------- 网格、材质、贴图 ----------
            var matUsers = new Dictionary<Material, int>();
            foreach (var r in PerformanceStats.Live<Renderer>(root))
            {
                Mesh mesh = null;
                bool skinned = r is SkinnedMeshRenderer;
                if (r is SkinnedMeshRenderer smr) mesh = smr.sharedMesh;
                else if (r is MeshRenderer) { var mf = r.GetComponent<MeshFilter>(); mesh = mf != null ? mf.sharedMesh : null; }
                else continue;
                a.meshes.Add(new MeshInfo { path = PathOf(r.transform, root.transform), tris = mesh != null ? PerformanceStats.TriangleCount(mesh) : 0, skinned = skinned, active = r.enabled && r.gameObject.activeInHierarchy, slots = r.sharedMaterials.Length });
                foreach (var m in r.sharedMaterials)
                    if (m != null) matUsers[m] = matUsers.TryGetValue(m, out var n) ? n + 1 : 1;
            }
            a.meshes.Sort((x, y) => y.tris.CompareTo(x.tris));
            var texInfo = new Dictionary<Texture, TexInfo>();
            foreach (var kv in matUsers.OrderByDescending(kv => kv.Value))
            {
                var m = kv.Key;
                a.materials.Add(new MatInfo { name = m.name, path = AssetDatabase.GetAssetPath(m), shader = m.shader != null ? m.shader.name : "", users = kv.Value });
                foreach (var prop in m.GetTexturePropertyNames())
                {
                    var tex = m.GetTexture(prop);
                    if (tex == null) continue;
                    if (!texInfo.TryGetValue(tex, out var ti))
                    {
                        ti = new TexInfo { name = tex.name, path = AssetDatabase.GetAssetPath(tex), width = tex.width, height = tex.height, format = tex.graphicsFormat.ToString(), mb = PerformanceStats.TextureBytes(tex) / (1024f * 1024f) };
                        texInfo[tex] = ti;
                    }
                    if (!ti.usedBy.Contains(m.name)) ti.usedBy.Add(m.name);
                }
            }
            a.textures = texInfo.Values.OrderByDescending(t => t.mb).ToList();

            // ---------- VRChat：视点、参数、菜单、动画层；PhysBone；Modular Avatar ----------
            foreach (var c in PerformanceStats.Live<Component>(root))
            {
                if (c == null) continue;
                var n = c.GetType().Name;
                var ns = c.GetType().Namespace ?? "";
                if (n == "VRCAvatarDescriptor" && c.gameObject == root) Descriptor(c, a);
                else if (n == "VRCPhysBone")
                {
                    var rt = PerformanceStats.Field(c, "rootTransform") as Transform;
                    a.physbones.Add(new PhysBoneInfo
                    {
                        path = PathOf(c.transform, root.transform),
                        root = rt != null ? PathOf(rt, root.transform) : "",
                        transforms = PerformanceStats.PhysBoneTransforms(c),
                        colliders = PerformanceStats.CountList(PerformanceStats.Field(c, "colliders")),
                    });
                }
                else if (n == "VRCPhysBoneCollider") a.colliders.Add(PathOf(c.transform, root.transform));
                else if (ns.StartsWith("nadena.dev.modular_avatar")) a.maComponents++;
            }
            a.physbones.Sort((x, y) => y.transforms.CompareTo(x.transforms));
            return a;
        }

        static void Descriptor(Component d, AvatarInfo a)
        {
            if (PerformanceStats.Field(d, "ViewPosition") is Vector3 v) { a.hasView = true; a.viewX = v.x; a.viewY = v.y; a.viewZ = v.z; }
            if (PerformanceStats.Field(d, "expressionParameters") is ScriptableObject ps && ps != null)
            {
                a.paramsAsset = AssetDatabase.GetAssetPath(ps);
                if (PerformanceStats.Field(ps, "parameters") is IEnumerable list)
                    foreach (var p in list)
                    {
                        if (p == null) continue;
                        var name = PerformanceStats.Field(p, "name") as string;
                        if (string.IsNullOrEmpty(name)) continue;
                        var type = PerformanceStats.Field(p, "valueType")?.ToString() ?? "";
                        bool synced = !(PerformanceStats.Field(p, "networkSynced") is bool s) || s; // 旧版 SDK 没有这个字段：都同步
                        a.parameters.Add(new ParamInfo
                        {
                            name = name,
                            type = type,
                            synced = synced,
                            saved = PerformanceStats.Field(p, "saved") is bool sv && sv,
                            def = PerformanceStats.Field(p, "defaultValue") is float f ? f : 0,
                        });
                        if (synced) a.syncedBits += type == "Bool" ? 1 : 8;
                    }
            }
            if (PerformanceStats.Field(d, "expressionsMenu") is ScriptableObject menu && menu != null)
            {
                a.menuAsset = AssetDatabase.GetAssetPath(menu);
                a.menuControls = CountControls(menu, new HashSet<ScriptableObject>());
            }
            if (PerformanceStats.Field(d, "baseAnimationLayers") is IEnumerable layers)
                foreach (var l in layers)
                {
                    var ctrl = PerformanceStats.Field(l, "animatorController") as RuntimeAnimatorController;
                    bool isDefault = PerformanceStats.Field(l, "isDefault") is bool b && b;
                    var info = new LayerInfo { type = PerformanceStats.Field(l, "type")?.ToString() ?? "", controller = isDefault || ctrl == null ? "" : ctrl.name };
                    if (!isDefault && ctrl is UnityEditor.Animations.AnimatorController ac) { info.layers = ac.layers.Length; info.parameters = ac.parameters.Length; }
                    a.layers.Add(info);
                }
        }

        // 菜单控件数（含子菜单；同一个子菜单只数一次）
        static int CountControls(ScriptableObject menu, HashSet<ScriptableObject> seen)
        {
            if (menu == null || !seen.Add(menu)) return 0;
            int n = 0;
            if (PerformanceStats.Field(menu, "controls") is IEnumerable controls)
                foreach (var c in controls)
                {
                    if (c == null) continue;
                    n++;
                    if (PerformanceStats.Field(c, "subMenu") is ScriptableObject sub) n += CountControls(sub, seen);
                }
            return n;
        }

        static string RankName(Rank r) => r == Rank.VeryPoor ? "Very Poor" : r.ToString();
    }
}
