using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using MCPForUnity.Editor.Helpers;
using Newtonsoft.Json.Linq;
using UnityEditor;
using UnityEngine;

namespace MCPForUnity.Editor.Tools
{
    // VRC 素材库加的「模型报告 / 检查」工具（0.148.14），只读，不改任何东西：
    //   info  {target?}  一次给出模型的完整情况：描述符、FX 等动画层、菜单和参数、装了哪些改模插件、
    //                    下面的物体（衣服、头发各是什么）、网格 / 材质 / 骨骼 / PhysBone 的数量、用到的着色器
    //   check {target?}  改完检查：丢失的脚本、粉材质、空材质槽、丢了的骨骼、参数超 256 位、菜单用了没定义的参数、
    //                    FX 等动画层里指向不存在物体的动画路径、MA Merge Armature 没设目标、电脑版性能等级超线
    // 不依赖 VRChat SDK 和各插件：用反射读，没有就跳过那一项。
    [McpForUnityTool("vrc_avatar")]
    public static class VrcAvatar
    {
        const string DescriptorType = "VRC.SDK3.Avatars.Components.VRCAvatarDescriptor";

        public static object HandleCommand(JObject @params)
        {
            var p = new ToolParams(@params ?? new JObject());
            string action = (p.Get("action", "info") ?? "info").ToLowerInvariant();
            try
            {
                var avatar = FindAvatar(p.Get("target"), out string error);
                if (avatar == null) return new ErrorResponse(error);
                switch (action)
                {
                    case "info": return Info(avatar);
                    case "check": return Check(avatar);
                    default: return new ErrorResponse("action 只能是 info 或 check");
                }
            }
            catch (Exception ex)
            {
                McpLog.Error($"[VrcAvatar] {ex}");
                return new ErrorResponse("读模型出错：" + ex.Message);
            }
        }

        // ---------- 找模型（和 VrcFace 一样） ----------

        static GameObject FindAvatar(string target, out string error)
        {
            error = null;
            var roots = new List<GameObject>();
            var type = FindType(DescriptorType);
            if (type != null)
                roots.AddRange(UnityEngine.Object.FindObjectsOfType(type).OfType<Component>().Select(c => c.gameObject));
            if (roots.Count == 0)
                roots.AddRange(UnityEngine.Object.FindObjectsOfType<Animator>().Where(a => a.isHuman && a.transform.parent == null).Select(a => a.gameObject));
            if (!string.IsNullOrEmpty(target))
            {
                var hit = roots.FirstOrDefault(r => r.name == target || PathOf(r.transform) == target)
                          ?? roots.FirstOrDefault(r => r.name.IndexOf(target, StringComparison.OrdinalIgnoreCase) >= 0);
                if (hit == null) error = $"场景里没有叫「{target}」的模型，现有：{string.Join("、", roots.Select(r => r.name))}";
                return hit;
            }
            if (roots.Count == 1) return roots[0];
            error = roots.Count == 0
                ? "场景里没有模型（找不到 VRC Avatar Descriptor 或 Humanoid 的 Animator），请先把模型放进场景"
                : $"场景里有 {roots.Count} 个模型，用 target 指定一个：{string.Join("、", roots.Select(r => r.name))}";
            return null;
        }

        static Type FindType(string name)
        {
            foreach (var asm in AppDomain.CurrentDomain.GetAssemblies())
            {
                var t = asm.GetType(name, false);
                if (t != null) return t;
            }
            return null;
        }

        static object Member(object o, string name)
        {
            if (o == null) return null;
            var t = o.GetType();
            var f = t.GetField(name, BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Instance);
            if (f != null) return f.GetValue(o);
            var pr = t.GetProperty(name, BindingFlags.Public | BindingFlags.Instance);
            return pr != null && pr.GetIndexParameters().Length == 0 ? pr.GetValue(o) : null;
        }

        static string PathOf(Transform t) => t.parent == null ? t.name : PathOf(t.parent) + "/" + t.name;

        static string RelPath(Transform root, Transform t)
        {
            if (t == root) return "";
            var parts = new List<string>();
            for (var x = t; x != null && x != root; x = x.parent) parts.Add(x.name);
            parts.Reverse();
            return string.Join("/", parts);
        }

        static Component Descriptor(GameObject avatar)
        {
            var type = FindType(DescriptorType);
            return type == null ? null : avatar.GetComponent(type);
        }

        // ---------- 动画层、菜单、参数 ----------

        static List<(string type, RuntimeAnimatorController controller, bool isDefault)> Layers(Component descriptor)
        {
            var list = new List<(string, RuntimeAnimatorController, bool)>();
            foreach (var field in new[] { "baseAnimationLayers", "specialAnimationLayers" })
            {
                if (!(Member(descriptor, field) is IEnumerable layers)) continue;
                foreach (var layer in layers)
                    list.Add((Member(layer, "type")?.ToString() ?? "?", Member(layer, "animatorController") as RuntimeAnimatorController, Member(layer, "isDefault") is bool d && d));
            }
            return list;
        }

        class ParamInfo { public string name, type; public bool synced, saved; }

        static List<ParamInfo> Parameters(Component descriptor, out UnityEngine.Object asset)
        {
            asset = Member(descriptor, "expressionParameters") as UnityEngine.Object;
            var list = new List<ParamInfo>();
            if (asset != null && Member(asset, "parameters") is IEnumerable ps)
                foreach (var x in ps)
                {
                    if (x == null) continue;
                    var name = Member(x, "name") as string;
                    if (string.IsNullOrEmpty(name)) continue;
                    list.Add(new ParamInfo
                    {
                        name = name,
                        type = Member(x, "valueType")?.ToString() ?? "?",
                        synced = !(Member(x, "networkSynced") is bool s) || s, // 老 SDK 没这个字段：都同步
                        saved = Member(x, "saved") is bool v && v,
                    });
                }
            return list;
        }

        static int Cost(List<ParamInfo> ps) => ps.Where(x => x.synced).Sum(x => x.type == "Bool" ? 1 : 8);

        // 菜单：递归数控件，记下用到的参数名
        static void WalkMenu(object menu, HashSet<object> seen, List<string> used, ref int controls, int depth)
        {
            if (menu == null || depth > 12 || !seen.Add(menu)) return;
            if (!(Member(menu, "controls") is IEnumerable list)) return;
            foreach (var c in list)
            {
                if (c == null) continue;
                controls++;
                if (Member(Member(c, "parameter"), "name") is string pn && pn != "") used.Add(pn);
                if (Member(c, "subParameters") is IEnumerable subs)
                    foreach (var s in subs)
                        if (Member(s, "name") is string sn && sn != "") used.Add(sn);
                WalkMenu(Member(c, "subMenu"), seen, used, ref controls, depth + 1);
            }
        }

        // ---------- 插件 ----------

        static readonly (string label, string[] keys)[] PluginKeys =
        {
            ("VRChat SDK", new[] { "VRC.SDK3A", "VRCSDK3A" }),
            ("Modular Avatar", new[] { "nadena.dev.modular-avatar" }),
            ("NDMF", new[] { "nadena.dev.ndmf" }),
            ("VRCFury", new[] { "VRCFury" }),
            ("Avatar Optimizer (AAO)", new[] { "avatar-optimizer" }),
            ("lilToon", new[] { "lilToon" }),
            ("Poiyomi", new[] { "Poiyomi", "Thry" }),
            ("FaceEmo", new[] { "FaceEmo", "suzuryg" }),
            ("Texture Color Adjuster", new[] { "TexColAdjuster", "tex-col-adjuster" }),
            ("TexTransTool", new[] { "TexTransTool", "net.rs64" }),
            ("Gesture Manager", new[] { "GestureManager", "vrchat.blackstartx" }),
            ("VRCQuestTools", new[] { "VRCQuestTools", "KRT.VRCQuestTools" }),
        };

        static List<string> Plugins()
        {
            var names = AppDomain.CurrentDomain.GetAssemblies().Select(a => a.GetName().Name).ToList();
            return PluginKeys.Where(p => names.Any(n => p.keys.Any(k => n.IndexOf(k, StringComparison.OrdinalIgnoreCase) >= 0))).Select(p => p.label).ToList();
        }

        // 组件归到哪个插件（看命名空间）
        static string Owner(Type t)
        {
            string ns = t.Namespace ?? "";
            if (ns.StartsWith("nadena.dev.modular_avatar")) return "MA";
            if (ns.StartsWith("VF.") || ns == "VF") return "VRCFury";
            if (ns.StartsWith("Anatawa12.AvatarOptimizer")) return "AAO";
            if (ns.StartsWith("VRC.")) return "VRC";
            return null;
        }

        // ---------- 统计 ----------

        class Stats
        {
            public int skinned, meshes, materials, triangles, bones, physBones, physColliders, contacts, lights, audio, particles, cloth, missing, inactive;
            public Dictionary<string, int> shaders = new Dictionary<string, int>();
            public Dictionary<string, int> components = new Dictionary<string, int>();
        }

        static int Triangles(Mesh mesh)
        {
            if (mesh == null) return 0;
            long n = 0;
            for (int i = 0; i < mesh.subMeshCount; i++)
                if (mesh.GetTopology(i) == MeshTopology.Triangles) n += mesh.GetIndexCount(i) / 3;
            return (int)n;
        }

        static Stats Count(GameObject avatar)
        {
            var s = new Stats();
            var bones = new HashSet<Transform>();
            foreach (var t in avatar.GetComponentsInChildren<Transform>(true))
            {
                if (!t.gameObject.activeSelf) s.inactive++;
                s.missing += GameObjectUtility.GetMonoBehavioursWithMissingScriptCount(t.gameObject);
            }
            foreach (var r in avatar.GetComponentsInChildren<Renderer>(true))
            {
                if (r is SkinnedMeshRenderer smr)
                {
                    s.skinned++;
                    s.triangles += Triangles(smr.sharedMesh);
                    foreach (var b in smr.bones) if (b != null) bones.Add(b);
                }
                else if (r is MeshRenderer)
                {
                    s.meshes++;
                    s.triangles += Triangles(r.GetComponent<MeshFilter>()?.sharedMesh);
                }
                else if (r is ParticleSystemRenderer) continue;
                else continue;
                foreach (var m in r.sharedMaterials)
                {
                    s.materials++;
                    string key = m == null ? "（空材质槽）" : m.shader == null ? "（没有着色器）" : m.shader.name;
                    s.shaders[key] = s.shaders.TryGetValue(key, out int c) ? c + 1 : 1;
                }
            }
            s.bones = bones.Count;
            foreach (var c in avatar.GetComponentsInChildren<Component>(true))
            {
                if (c == null) continue;
                var t = c.GetType();
                switch (t.Name)
                {
                    case "VRCPhysBone": s.physBones++; break;
                    case "VRCPhysBoneCollider": s.physColliders++; break;
                    case "VRCContactSender": case "VRCContactReceiver": s.contacts++; break;
                }
                if (c is Light) s.lights++;
                else if (c is AudioSource) s.audio++;
                else if (c is ParticleSystem) s.particles++;
                else if (c is Cloth) s.cloth++;
                var owner = Owner(t);
                if (owner == "MA" || owner == "VRCFury" || owner == "AAO")
                {
                    string key = owner + " " + t.Name;
                    s.components[key] = s.components.TryGetValue(key, out int n) ? n + 1 : 1;
                }
            }
            return s;
        }

        // 电脑版性能等级线（Excellent / Good / Medium / Poor），超过 Poor 是 Very Poor
        static readonly (string label, int[] limits)[] PcLimits =
        {
            ("三角面", new[] { 32000, 70000, 70000, 70000 }),
            ("蒙皮网格", new[] { 1, 2, 8, 16 }),
            ("普通网格", new[] { 4, 8, 16, 24 }),
            ("材质槽", new[] { 4, 8, 16, 32 }),
            ("骨骼", new[] { 75, 150, 256, 400 }),
            ("PhysBone", new[] { 4, 8, 16, 32 }),
            ("PhysBone 碰撞体", new[] { 4, 8, 16, 32 }),
            ("Contact", new[] { 8, 16, 24, 32 }),
        };
        static readonly string[] Ranks = { "Excellent", "Good", "Medium", "Poor", "Very Poor" };

        static List<object> Performance(Stats s, out string worst)
        {
            int[] values = { s.triangles, s.skinned, s.meshes, s.materials, s.bones, s.physBones, s.physColliders, s.contacts };
            var rows = new List<object>();
            int worstRank = 0;
            for (int i = 0; i < PcLimits.Length; i++)
            {
                int rank = 0;
                while (rank < 4 && values[i] > PcLimits[i].limits[rank]) rank++;
                worstRank = Math.Max(worstRank, rank);
                rows.Add(new { item = PcLimits[i].label, value = values[i], rank = Ranks[rank] });
            }
            worst = Ranks[worstRank];
            return rows;
        }

        // ---------- info ----------

        static object Info(GameObject avatar)
        {
            var descriptor = Descriptor(avatar);
            var animator = avatar.GetComponent<Animator>();
            var stats = Count(avatar);
            var perf = Performance(stats, out string worst);

            object layers = null, menu = null, parameters = null;
            if (descriptor != null)
            {
                layers = Layers(descriptor).Select(l => new { l.type, controller = l.controller != null ? l.controller.name : null, isDefault = l.isDefault, layers = (l.controller as UnityEditor.Animations.AnimatorController)?.layers.Length ?? 0 }).ToList();
                var ps = Parameters(descriptor, out var asset);
                parameters = new { asset = asset != null ? asset.name : null, count = ps.Count, cost = Cost(ps), limit = 256, list = ps.Take(80).Select(x => $"{x.name}:{x.type}{(x.synced ? "" : "（不同步）")}{(x.saved ? "（保存）" : "")}").ToList() };
                var menuAsset = Member(descriptor, "expressionsMenu") as UnityEngine.Object;
                int controls = 0;
                var used = new List<string>();
                WalkMenu(menuAsset, new HashSet<object>(), used, ref controls, 0);
                menu = new { asset = menuAsset != null ? menuAsset.name : null, controls };
            }

            // 模型下面的第一层物体：衣服、头发、身体各是什么
            var children = new List<object>();
            foreach (Transform c in avatar.transform)
            {
                var rs = c.GetComponentsInChildren<Renderer>(true).Where(r => !(r is ParticleSystemRenderer)).ToList();
                var comps = c.GetComponents<Component>().Where(x => x != null && Owner(x.GetType()) != null && Owner(x.GetType()) != "VRC").Select(x => Owner(x.GetType()) + " " + x.GetType().Name).ToList();
                foreach (Transform cc in c)
                    comps.AddRange(cc.GetComponents<Component>().Where(x => x != null && Owner(x.GetType()) == "MA").Select(x => "MA " + x.GetType().Name + "（在 " + cc.name + "）"));
                children.Add(new
                {
                    name = c.name,
                    active = c.gameObject.activeSelf,
                    renderers = rs.Count,
                    meshes = rs.Take(8).Select(r => r.name + (r.gameObject.activeSelf ? "" : "（停用）")).ToList(),
                    prefab = PrefabUtility.IsPartOfPrefabInstance(c.gameObject) ? System.IO.Path.GetFileNameWithoutExtension(PrefabUtility.GetPrefabAssetPathOfNearestInstanceRoot(c.gameObject)) : null,
                    components = comps.Distinct().Take(10).ToList(),
                });
            }

            return new SuccessResponse($"「{avatar.name}」：{children.Count} 个子物体，电脑版大约 {worst}", new
            {
                avatar = avatar.name,
                path = PathOf(avatar.transform),
                descriptor = descriptor != null,
                humanoid = animator != null && animator.isHuman,
                viewPosition = descriptor != null ? Member(descriptor, "ViewPosition")?.ToString() : null,
                plugins = Plugins(),
                layers,
                menu,
                parameters,
                children,
                counts = new { stats.skinned, stats.meshes, stats.materials, stats.triangles, stats.bones, stats.physBones, stats.physColliders, stats.contacts, stats.lights, stats.audio, stats.particles, stats.cloth, missingScripts = stats.missing, inactiveObjects = stats.inactive },
                performancePC = new { rank = worst, items = perf, note = "编辑模式下的大概数，MA / AAO 上传时会合并、删掉一部分；以 SDK 构建面板为准" },
                shaders = stats.shaders.OrderByDescending(x => x.Value).Select(x => $"{x.Key} ×{x.Value}").ToList(),
                pluginComponents = stats.components.OrderByDescending(x => x.Value).Select(x => $"{x.Key} ×{x.Value}").ToList(),
            });
        }

        // ---------- check ----------

        static object Check(GameObject avatar)
        {
            var issues = new List<object>();
            void Add(string level, string kind, string path, string text)
            {
                if (issues.Count < 80) issues.Add(new { level, kind, path, text });
            }
            var root = avatar.transform;
            var descriptor = Descriptor(avatar);
            if (descriptor == null) Add("error", "descriptor", "", "模型根物体上没有 VRC Avatar Descriptor（或没装 VRChat SDK），不能上传");

            foreach (var t in avatar.GetComponentsInChildren<Transform>(true))
            {
                int missing = GameObjectUtility.GetMonoBehavioursWithMissingScriptCount(t.gameObject);
                if (missing > 0) Add("error", "missing_script", RelPath(root, t), $"有 {missing} 个丢失的脚本（插件没装或被删了）");
            }

            foreach (var r in avatar.GetComponentsInChildren<Renderer>(true))
            {
                if (r is ParticleSystemRenderer) continue;
                string path = RelPath(root, r.transform);
                if (r is SkinnedMeshRenderer smr)
                {
                    if (smr.sharedMesh == null) Add("error", "no_mesh", path, "蒙皮网格没有网格（Mesh 丢了）");
                    int lost = smr.bones.Count(b => b == null);
                    if (lost > 0) Add("error", "missing_bones", path, $"{lost} 根骨骼丢了（引用的骨骼被删或不在了），会变形");
                    if (smr.rootBone != null && !smr.rootBone.IsChildOf(root)) Add("warn", "outside_bone", path, $"Root Bone「{smr.rootBone.name}」不在模型下面");
                }
                var mats = r.sharedMaterials;
                for (int i = 0; i < mats.Length; i++)
                {
                    var m = mats[i];
                    if (m == null) Add("warn", "empty_material", path, $"第 {i + 1} 个材质槽是空的（显示成粉色或不显示）");
                    else if (m.shader == null || m.shader.name == "Hidden/InternalErrorShader" || !m.shader.isSupported)
                        Add("error", "pink_material", path, $"材质「{m.name}」的着色器丢了或编译失败，会显示粉色（着色器：{(m.shader != null ? m.shader.name : "无")}）");
                }
            }

            if (descriptor != null)
            {
                var ps = Parameters(descriptor, out var asset);
                int cost = Cost(ps);
                if (cost > 256) Add("error", "param_cost", "", $"同步参数用了 {cost} 位，超过 256 位上限，不能上传");
                var names = new HashSet<string>(ps.Select(x => x.name));
                var used = new List<string>();
                int controls = 0;
                WalkMenu(Member(descriptor, "expressionsMenu"), new HashSet<object>(), used, ref controls, 0);
                foreach (var n in used.Distinct())
                    if (!names.Contains(n) && !n.StartsWith("VRC") && !n.StartsWith("GestureLeft") && !n.StartsWith("GestureRight"))
                        Add("warn", "menu_param", "", $"菜单用了参数「{n}」，但参数列表里没有（MA / VRCFury 上传时才加的可以忽略）");

                // 动画层里指向不存在物体的路径（只查描述符直接引用的动画控制器；MA Merge Animator 的不查）
                int broken = 0;
                foreach (var layer in Layers(descriptor))
                {
                    if (layer.controller == null) continue;
                    var seenPaths = new HashSet<string>();
                    foreach (var clip in layer.controller.animationClips.Distinct())
                    {
                        if (clip == null) continue;
                        var bindings = AnimationUtility.GetCurveBindings(clip).Concat(AnimationUtility.GetObjectReferenceCurveBindings(clip));
                        foreach (var b in bindings)
                        {
                            if (string.IsNullOrEmpty(b.path) || !seenPaths.Add(b.path)) continue;
                            if (root.Find(b.path) == null)
                            {
                                broken++;
                                if (broken <= 20) Add("warn", "anim_path", b.path, $"{layer.type} 层的动画「{clip.name}」指向不存在的物体（改名、挪位置或删了），这个开关不会生效");
                            }
                        }
                    }
                }
                if (broken > 20) Add("warn", "anim_path", "", $"还有 {broken - 20} 条动画路径指向不存在的物体");
            }

            // MA Merge Armature 没设合并目标
            foreach (var c in avatar.GetComponentsInChildren<Component>(true))
            {
                if (c == null || c.GetType().FullName != "nadena.dev.modular_avatar.core.ModularAvatarMergeArmature") continue;
                var target = Member(c, "mergeTarget");
                var refPath = Member(target, "referencePath") as string;
                if (target != null && string.IsNullOrEmpty(refPath)) Add("warn", "ma_target", RelPath(root, c.transform), "MA Merge Armature 没设合并目标（Merge Target 是空的），衣服不会跟着身体动");
            }

            var stats = Count(avatar);
            var perf = Performance(stats, out string worst);
            if (worst == "Very Poor") Add("warn", "performance", "", "电脑版大约是 Very Poor（编辑模式下的数，MA / AAO 上传时会减一些），详细看 info 的 performancePC");

            int errors = issues.Count(x => (string)x.GetType().GetProperty("level").GetValue(x) == "error");
            string summary = issues.Count == 0 ? $"「{avatar.name}」没发现问题" : $"「{avatar.name}」发现 {issues.Count} 个问题，其中 {errors} 个要先解决";
            return new SuccessResponse(summary, new { avatar = avatar.name, issues, performanceRank = worst });
        }
    }
}
