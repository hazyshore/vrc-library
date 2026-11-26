// 改模信息：把场景里每个 Avatar 的信息写到工程的 Library/VrcLibrary/modinfo.json，桌面版（轮盘「改模信息」）读了显示。
// 桌面版查看模型信息时才自动更新编辑态报告。对象变化先合并，每次编辑器更新最多采集一个角色。
// 按运行时另写一份 modinfo-play.json：进入运行模式 3 秒后（NDMF / Modular Avatar / AAO 已经在运行时合并、优化完）统计一次，
// 这份接近上传后的样子；退出运行模式后这份留着，下次运行再更新。
// 也可以手动：菜单「VRC 素材库 → 更新改模信息」。只读场景，不改任何东西；写文件先写临时文件再改名，桌面版不会读到一半。
// 场景里没有带 VRC Avatar Descriptor 的物体时，退而列出像模型的物体（有人形 Animator 或蒙皮网格的根物体）。
// 桌面版能请 Unity 打开工程里的某个场景：它写 Library/VrcLibrary/request.json，这里每秒看一次（只接受 Assets 里存在的 .unity）。
// 也接受打开「工程瘦身」窗口、桌面版发起的瘦身扫描和回收请求（CleanupBridge.cs；回收要用户在 Unity 的确认框里点确定）。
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
    [Serializable] internal sealed class DesktopRequest { public string action = "", scene = "", id = ""; public List<string> guids = new List<string>(); }

    [Serializable] internal sealed class AvatarInfo
    {
        public string name;
        public bool noDescriptor;              // 还没挂 VRC Avatar Descriptor 的模型（参数、视点读不到）
        public bool fromSdk;                   // 性能统计来自 VRChat SDK（AvatarPerformance）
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
        public List<CountInfo> counts = new List<CountInfo>();
        [NonSerialized] public string lipSync, eyeLook, footsteps; // 只用来生成 counts，不单独写出 // 「全部数据」：按组列出的各种数量（和 AAO 的优化结果对得上的那几项也在里面）
    }

    [Serializable] internal sealed class RowInfo { public string label, display, rank, next, tip; }
    [Serializable] internal sealed class TexInfo { public string name, path, format; public int width, height; public float mb; public List<string> usedBy = new List<string>(); }
    [Serializable] internal sealed class MeshInfo { public string path; public long tris; public bool skinned, active; public int slots, verts, blendShapes; }
    [Serializable] internal sealed class CountInfo { public string group, label, unit, text; public double value; } // text 不为空时是文字（如口型同步方式），不比大小
    [Serializable] internal sealed class MatInfo { public string name, path, shader; public int users; }
    [Serializable] internal sealed class ParamInfo { public string name, type; public bool synced, saved; public float def; }
    [Serializable] internal sealed class PhysBoneInfo { public string path, root; public int transforms, colliders; }
    [Serializable] internal sealed class LayerInfo { public string type, controller; public int layers, parameters; }

    [InitializeOnLoad]
    internal static class ModInfoExporter
    {
        static double due = -1, firstChange;
        static readonly string WatchPath = Path.Combine(Path.GetDirectoryName(ReportPath), "modinfo-watch");
        static bool watching;
        static IEnumerator capture;
        static bool capturingPlay;
        static int sceneRevision;

        static ModInfoExporter()
        {
            ObjectChangeEvents.changesPublished += (ref ObjectChangeEventStream stream) => Schedule();
            EditorApplication.hierarchyChanged += Schedule;
            EditorSceneManager.sceneOpened += (scene, mode) => SceneChanged();
            EditorSceneManager.sceneClosed += scene => SceneChanged();
            EditorSceneManager.activeSceneChangedInEditMode += (before, after) => SceneChanged();
            EditorApplication.update += Tick;
            EditorApplication.playModeStateChanged += state =>
            {
                CancelCapture();
                playDue = -1;
                if (state == PlayModeStateChange.EnteredPlayMode) playDue = EditorApplication.timeSinceStartup + 3;
                if (state == PlayModeStateChange.EnteredEditMode) Schedule();
            };
            Schedule();
        }

        static void SceneChanged()
        {
            sceneRevision++;
            if (capture != null && capturingPlay) playDue = EditorApplication.timeSinceStartup + 3;
            Schedule();
        }

        static void Schedule()
        {
            double now = EditorApplication.timeSinceStartup;
            if (due < 0) firstChange = now;
            due = Math.Min(firstChange + 10, now + 1.5);
        }

        static void CancelCapture()
        {
            (capture as IDisposable)?.Dispose();
            capture = null;
        }

        static double nextRequestCheck;
        static double playDue = -1;

        static void Tick()
        {
            if (EditorApplication.timeSinceStartup > nextRequestCheck)
            {
                nextRequestCheck = EditorApplication.timeSinceStartup + 1;
                CheckRequest();
                // 页面每两秒续期。关闭窗口、切到素材清单或桌面程序退出后自动停止。
                watching = HasViewer();
            }
            if (EditorApplication.isCompiling || EditorApplication.isUpdating) return;
            if (capture != null && !capturingPlay && (!watching || EditorApplication.isPlayingOrWillChangePlaymode))
            {
                CancelCapture();
                Schedule();
            }
            if (capture == null)
            {
                capturingPlay = EditorApplication.isPlaying;
                if (capturingPlay)
                {
                    if (playDue < 0 || EditorApplication.timeSinceStartup < playDue) return;
                    playDue = -1;
                }
                else
                {
                    if (!watching || EditorApplication.isPlayingOrWillChangePlaymode || due < 0 || EditorApplication.timeSinceStartup < due) return;
                    due = -1;
                }
                capture = Capture(capturingPlay, sceneRevision);
            }
            try
            {
                if (!capture.MoveNext()) CancelCapture();
            }
            catch (Exception e)
            {
                CancelCapture();
                Debug.LogWarning("[VRC 素材库] 写改模信息失败：" + e.Message);
            }
        }

        static bool HasViewer()
        {
            try
            {
                var age = DateTime.UtcNow - File.GetLastWriteTimeUtc(WatchPath);
                return age >= TimeSpan.Zero && age < TimeSpan.FromSeconds(6);
            }
            catch (IOException) { return false; }
            catch (UnauthorizedAccessException) { return false; }
        }

        [MenuItem("VRC 素材库/更新改模信息", priority = 2)]
        static void ExportNow()
        {
            CancelCapture();
            Export(EditorApplication.isPlaying);
            if (EditorApplication.isPlaying) playDue = -1; else due = -1;
            Debug.Log("[VRC 素材库] 改模信息已更新，桌面版轮盘「改模信息」里看。");
        }

        static string RequestPath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "request.json"));

        // 桌面版的请求：打开场景（当前场景有没保存的改动时，Unity 会先问要不要保存，选取消就不换）、打开工程瘦身窗口、工程瘦身的扫描和回收。
        static void CheckRequest()
        {
            var file = RequestPath;
            if (!File.Exists(file)) return;
            DesktopRequest req = null;
            try { req = JsonUtility.FromJson<DesktopRequest>(File.ReadAllText(file)); } catch { /* 写坏了就丢掉 */ }
            try { File.Delete(file); } catch { return; }
            if (req == null) return;
            if (req.action == "textureCleanup") { EditorApplication.delayCall += TextureCleanupWindow.Open; return; }
            if (req.action == "cleanupScan" || req.action == "cleanupRecycle") { CleanupBridge.Handle(req); return; } // 运行模式等由扫描自己报错给桌面版
            if (req.action == "aiScan") { AiDiagnostics.Scan(req.id); return; }
            if (req.action == "aiRefresh") { if (!EditorApplication.isPlayingOrWillChangePlaymode) AssetDatabase.Refresh(); return; }
            if (EditorApplication.isPlayingOrWillChangePlaymode) return;
            if (req.action != "openScene") return;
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
            var work = Capture(play, sceneRevision);
            try { while (work.MoveNext()) { } }
            finally { (work as IDisposable)?.Dispose(); }
        }

        static IEnumerator Capture(bool play, int revision)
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
            yield return null;
            foreach (var root in avatars)
            {
                if (revision != sceneRevision) yield break;
                if (!root) continue;
                UnityEngine.Profiling.Profiler.BeginSample("VrcLibrary.ModInfo.CollectAvatar", root);
                try
                {
                    var info = Collect(root);
                    info.noDescriptor = fallback;
                    report.avatars.Add(info);
                }
                finally { UnityEngine.Profiling.Profiler.EndSample(); }
                yield return null;
            }
            if (revision != sceneRevision) yield break;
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
            if (File.Exists(file)) File.Replace(tmp, file, null);
            else File.Move(tmp, file);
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
            a.fromSdk = PerformanceStats.FromSdk;
            foreach (var r in rows)
                a.stats.Add(new RowInfo { label = r.Label, display = r.Display, rank = RankName(r.Rank), next = r.NextLimit, tip = r.Rank >= Rank.Medium ? r.Tip : "" });
            var boundsRow = rows.FirstOrDefault(r => r.BoundsLimits != null);
            if (boundsRow != null) { a.sizeX = boundsRow.BoundsSize.x; a.sizeY = boundsRow.BoundsSize.y; a.sizeZ = boundsRow.BoundsSize.z; }

            // ---------- 网格、材质、贴图 ----------
            var matUsers = new Dictionary<Material, int>();
            long subMeshes = 0;
            foreach (var r in PerformanceStats.Live<Renderer>(root))
            {
                Mesh mesh = null;
                bool skinned = r is SkinnedMeshRenderer;
                if (r is SkinnedMeshRenderer smr) mesh = smr.sharedMesh;
                else if (r is MeshRenderer) { var mf = r.GetComponent<MeshFilter>(); mesh = mf != null ? mf.sharedMesh : null; }
                else continue;
                a.meshes.Add(new MeshInfo
                {
                    path = PathOf(r.transform, root.transform),
                    tris = mesh != null ? PerformanceStats.TriangleCount(mesh) : 0,
                    verts = mesh != null ? mesh.vertexCount : 0,
                    blendShapes = mesh != null && skinned ? mesh.blendShapeCount : 0,
                    skinned = skinned,
                    active = r.enabled && r.gameObject.activeInHierarchy,
                    slots = r.sharedMaterials.Length,
                });
                if (mesh != null) { subMeshes += mesh.subMeshCount; }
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
            int vrcfury = 0, aao = 0, senders = 0, receivers = 0;
            var controllers = new List<RuntimeAnimatorController>();
            var baseLayers = new List<RuntimeAnimatorController>(); // Base / Additive / Gesture / Action / FX（AAO 数层数只数这几层）
            foreach (var c in PerformanceStats.Live<Component>(root))
            {
                if (c == null) continue;
                var n = c.GetType().Name;
                var ns = c.GetType().Namespace ?? "";
                if (n == "VRCAvatarDescriptor" && c.gameObject == root) Descriptor(c, a, controllers, baseLayers);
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
                else if (ns.StartsWith("Anatawa12.AvatarOptimizer")) aao++;
                else if (n == "VRCFury" || ns.StartsWith("VF.")) vrcfury++;
                else if (n == "VRCContactSender") senders++;
                else if (n == "VRCContactReceiver") receivers++;
            }
            a.physbones.Sort((x, y) => y.transforms.CompareTo(x.transforms));

            // ---------- 全部数据（按组；和 AAO 优化结果同名的项算法尽量一致）----------
            void Num(string group, string label, double value, string unit = "") => a.counts.Add(new CountInfo { group = group, label = label, value = value, unit = unit });
            void Text(string group, string label, string text) => a.counts.Add(new CountInfo { group = group, label = label, text = text });
            double Stat(string label) => rows.FirstOrDefault(r => r.Label == label)?.Value ?? 0;
            // 和 AAO 优化结果同名的几项照 AAO 的算法（Avatar Optimizer 的 OptimizationMetrics.cs，MIT）：GameObject、BlendShape 不排除 EditorOnly
            Num("结构", "GameObject 数量", root.GetComponentsInChildren<Transform>(true).Length);
            Num("结构", "骨骼数量", Stat("骨骼"));
            Num("网格", "蒙皮网格", Stat("蒙皮网格"));
            Num("网格", "普通网格", Stat("普通网格"));
            Num("网格", "三角面", Stat("三角面"));
            Num("网格", "顶点", a.meshes.Sum(m => (double)m.verts));
            Num("网格", "子网格", subMeshes);
            Num("网格", "BlendShape 数量", root.GetComponentsInChildren<SkinnedMeshRenderer>(true).Where(x => x.sharedMesh != null).Sum(x => (double)x.sharedMesh.blendShapeCount));
            Num("网格", "有 BlendShape 的网格", a.meshes.Count(m => m.blendShapes > 0));
            Num("材质与贴图", "材质槽", Stat("材质槽"));
            Num("材质与贴图", "材质", a.materials.Count);
            Num("材质与贴图", "着色器种类", a.materials.Select(m => m.shader).Distinct().Count());
            Num("材质与贴图", "贴图", a.textures.Count);
            Num("材质与贴图", "纹理内存", Math.Round(AaoTextureMiB(root), 2), "MiB");
            var acs = controllers.OfType<UnityEditor.Animations.AnimatorController>().Distinct().ToList();
            var layerControllers = baseLayers;
            Num("动画", "Animator 组件", Stat("Animator"));
            Num("动画", "Animator 层数", AaoLayerCount(root, layerControllers));
            Num("动画", "动画参数", acs.Sum(c => c.parameters.Length));
            Num("动画", "动画片段", acs.SelectMany(c => c.animationClips).Where(x => x != null).Distinct().Count());
            Num("动画", "Expression 参数", a.parameters.Count);
            Num("动画", "同步参数", a.syncedBits, "bit");
            Num("动画", "菜单控件", a.menuControls);
            Num("动骨与交互", "PhysBone 组件数量", Stat("PhysBone 组件"));
            Num("动骨与交互", "PhysBone 影响的骨骼数量", Stat("PhysBone 影响的骨骼"));
            Num("动骨与交互", "PhysBone 碰撞体", Stat("PhysBone 碰撞体"));
            Num("动骨与交互", "PhysBone 碰撞检测", Stat("PhysBone 碰撞检测"));
            Num("动骨与交互", "Contact 发送", senders);
            Num("动骨与交互", "Contact 接收", receivers);
            Num("动骨与交互", "约束", Stat("约束"));
            Num("其他组件", "粒子系统", Stat("粒子系统"));
            Num("其他组件", "灯光", Stat("灯光"));
            Num("其他组件", "音源", Stat("音源"));
            Num("其他组件", "Cloth", Stat("Cloth"));
            Num("其他组件", "物理碰撞体", Stat("物理碰撞体"));
            Num("其他组件", "刚体", Stat("刚体"));
            Num("其他组件", "Trail Renderer", Stat("Trail Renderer"));
            Num("其他组件", "Line Renderer", Stat("Line Renderer"));
            Num("工具组件", "Modular Avatar", a.maComponents);
            Num("工具组件", "VRCFury", vrcfury);
            Num("工具组件", "Avatar Optimizer", aao);
            if (a.lipSync != null) Text("Avatar 设置", "口型同步", a.lipSync);
            if (a.eyeLook != null) Text("Avatar 设置", "眼部追踪", a.eyeLook);
            if (a.footsteps != null) Text("Avatar 设置", "自动脚步", a.footsteps);
            return a;
        }

        static void Descriptor(Component d, AvatarInfo a, List<RuntimeAnimatorController> controllers, List<RuntimeAnimatorController> baseLayers)
        {
            a.lipSync = PerformanceStats.Field(d, "lipSync")?.ToString();
            if (PerformanceStats.Field(d, "enableEyeLook") is bool eye) a.eyeLook = eye ? "开" : "关";
            if (PerformanceStats.Field(d, "autoFootsteps") is bool foot) a.footsteps = foot ? "开" : "关";
            // 特殊动画层（坐下、T-Pose、IK Pose）也算进动画层数
            if (PerformanceStats.Field(d, "specialAnimationLayers") is IEnumerable special)
                foreach (var l in special)
                    if (!(PerformanceStats.Field(l, "isDefault") is bool sd && sd) && PerformanceStats.Field(l, "animatorController") is RuntimeAnimatorController sc && sc != null) controllers.Add(sc);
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
                    if (!isDefault && ctrl != null)
                    {
                        controllers.Add(ctrl);
                        if (info.type == "Base" || info.type == "Additive" || info.type == "Gesture" || info.type == "Action" || info.type == "FX") baseLayers.Add(ctrl);
                    }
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

        // AAO 的「Animator 层数」：根物体 Animator 上的控制器 + Avatar Descriptor 的 Base / Additive / Gesture / Action / FX 层的控制器，层数相加
        static int AaoLayerCount(GameObject root, List<RuntimeAnimatorController> baseLayers)
        {
            var list = new List<RuntimeAnimatorController>();
            var animator = root.GetComponent<Animator>();
            if (animator != null && animator.runtimeAnimatorController != null) list.Add(animator.runtimeAnimatorController);
            list.AddRange(baseLayers);
            int n = 0;
            foreach (var c in list)
            {
                var ac = c as UnityEditor.Animations.AnimatorController;
                if (ac == null && c is AnimatorOverrideController oc) ac = oc.runtimeAnimatorController as UnityEditor.Animations.AnimatorController;
                if (ac != null) n += ac.layers.Length;
            }
            return n;
        }

        // AAO 的「纹理内存」：所有渲染器（含粒子、拖尾，不排除 EditorOnly）用的材质里的贴图——着色器的贴图属性和材质上的贴图属性都算，
        // 每张按格式的块大小逐级 mipmap 累加（MiB）
        static double AaoTextureMiB(GameObject root)
        {
            var mats = new HashSet<Material>();
            var shared = new List<Material>();
            foreach (var r in root.GetComponentsInChildren<Renderer>(true)) { r.GetSharedMaterials(shared); mats.UnionWith(shared); }
            var texs = new HashSet<Texture>();
            var names = new List<string>();
            foreach (var m in mats)
            {
                if (m == null) continue;
                var sh = m.shader;
                if (sh != null)
                    for (int i = 0; i < sh.GetPropertyCount(); i++)
                        if (sh.GetPropertyType(i) == UnityEngine.Rendering.ShaderPropertyType.Texture)
                        {
                            var t = m.GetTexture(sh.GetPropertyNameId(i));
                            if (t != null) texs.Add(t);
                        }
                m.GetTexturePropertyNames(names);
                foreach (var name in names) { var t = m.GetTexture(name); if (t != null) texs.Add(t); }
            }
            return texs.Sum(t => (double)PerformanceStats.TextureBytes(t)) / (1024 * 1024);
        }

        static string RankName(Rank r) => r == Rank.VeryPoor ? "Very Poor" : r.ToString();
    }
}
