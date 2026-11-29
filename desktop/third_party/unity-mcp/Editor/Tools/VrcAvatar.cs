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
    //   fix_pose {target?, dry_run?}  修 T-Pose（0.148.15，会改骨骼，记 Undo）：模型停在某个动作的姿势里时，
    //                    把身体骨骼的旋转和 Hips 的位置恢复成 Avatar 资源里记下的导入姿势。衣服头发自己的骨骼不碰（同名的常常不是骨骼）。
    //                    和 VRC 素材库插件「修复 T-Pose」窗口是同一个做法（com.hazyshore.vrclib 的 PoseFix.cs）。
    //   menu      {target?}  只读（0.148.25）：表情菜单树（每个控件的类型、参数、值）、参数列表和各占几位、MA 菜单项 / MA Parameters /
    //                        VRCFury 组件，估算上传后（MA 自动加的参数也算上）一共占多少位
    //   animator  {target?}  只读：描述符各层和 MA Merge Animator 的动画控制器，每层的状态数、Write Defaults 开 / 关各几个、
    //                        空状态（没有动画）几个，控制器里 WD 是不是混用
    //   physbones {target?}  只读：每个 PhysBone 的根、带动多少骨骼、主要参数（Pull / Spring / Stiffness / Gravity / Immobile /
    //                        半径 / 碰撞 / 角度限制 / 能不能抓）、用了哪些碰撞体；每个碰撞体的形状、大小、被几个 PhysBone 用
    //   add_toggle {target?, name, objects, default_on?, saved?, synced?}  会改（记 Undo）：用 MA 加一个开关——
    //                        模型下面「开关（VRC素材库）」子菜单里加一个 MA Menu Item（Toggle）+ MA Object Toggle，开 = 显示这些物体
    //   set_wd    {target?, controller, on}  会改（记 Undo）：把一个动画控制器里所有状态的 Write Defaults 统一成开或关
    //   add_prefab {target?, prefab}  会改（记 Undo，0.148.26）：把 Assets 里的 prefab 放到模型根物体下面（穿衣服的第一步）
    //   setup_outfit {target?, outfit}  会改（记 Undo）：对模型下面的衣服执行 MA 的 Setup Outfit（和右键 → Modular Avatar → Setup Outfit 一样）
    //   capture   {target?, angle?, size?}  只读：拍全身照（front / back / side / three_quarter），返回 JPEG 的 data URL，桌面版作为下一条消息发给 AI
    // info / check / menu / animator / physbones 只读；fix_pose、add_toggle、set_wd 会改。不依赖 VRChat SDK 和各插件：用反射读，没有就跳过那一项。
    [McpForUnityTool("vrc_avatar")]
    public static class VrcAvatar
    {
        internal const string DescriptorType = "VRC.SDK3.Avatars.Components.VRCAvatarDescriptor";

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
                    case "fix_pose": return FixPose(avatar, @params?["dry_run"]?.Type == JTokenType.Boolean && @params["dry_run"].Value<bool>());
                    case "menu": return Menu(avatar);
                    case "animator": return AnimatorReport(avatar);
                    case "physbones": return PhysBones(avatar);
                    case "add_toggle": return AddToggle(avatar, @params ?? new JObject());
                    case "set_wd": return SetWriteDefaults(avatar, p.Get("controller"), @params?["on"]);
                    case "add_prefab": return AddPrefab(avatar, p.Get("prefab"));
                    case "setup_outfit": return SetupOutfit(avatar, p.Get("outfit"));
                    case "capture": return CaptureBody(avatar, p.Get("angle", "front"), p.GetInt("size", 768) ?? 768);
                    default: return new ErrorResponse("action 只能是 info、check、menu、animator、physbones、fix_pose、add_toggle、set_wd、add_prefab、setup_outfit 或 capture");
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

        internal static Type FindType(string name)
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

        internal static string PathOf(Transform t) => t.parent == null ? t.name : PathOf(t.parent) + "/" + t.name;

        internal static string RelPath(Transform root, Transform t)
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

        internal static object Check(GameObject avatar)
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

        // ---------- menu ----------

        static readonly Dictionary<int, string> ControlTypes = new Dictionary<int, string>
        {
            { 101, "Button" }, { 102, "Toggle" }, { 103, "SubMenu" }, { 201, "TwoAxisPuppet" }, { 202, "FourAxisPuppet" }, { 203, "RadialPuppet" },
        };

        static string ControlType(object control)
        {
            var v = Member(control, "type");
            if (v == null) return "?";
            int n = Convert.ToInt32(v);
            return ControlTypes.TryGetValue(n, out var s) ? s : v.ToString();
        }

        static List<object> MenuTree(object menu, HashSet<object> seen, int depth, ref int budget)
        {
            var list = new List<object>();
            if (menu == null || depth > 6 || !seen.Add(menu) || !(Member(menu, "controls") is IEnumerable controls)) return list;
            foreach (var c in controls)
            {
                if (c == null || budget-- <= 0) continue;
                var sub = Member(c, "subMenu");
                var subs = (Member(c, "subParameters") as IEnumerable)?.Cast<object>().Select(s => Member(s, "name") as string).Where(s => !string.IsNullOrEmpty(s)).ToList();
                list.Add(new
                {
                    name = Member(c, "name") as string,
                    type = ControlType(c),
                    parameter = Member(Member(c, "parameter"), "name") as string,
                    value = Member(c, "value"),
                    subParameters = subs != null && subs.Count > 0 ? subs : null,
                    children = sub != null ? MenuTree(sub, seen, depth + 1, ref budget) : null,
                });
            }
            return list;
        }

        static int Bits(string type) => type == "Bool" ? 1 : 8;

        static object Menu(GameObject avatar)
        {
            var descriptor = Descriptor(avatar);
            var root = avatar.transform;
            var ps = descriptor != null ? Parameters(descriptor, out _) : new List<ParamInfo>();
            var known = new HashSet<string>(ps.Select(x => x.name));
            int budget = 300;
            var tree = descriptor != null ? MenuTree(Member(descriptor, "expressionsMenu"), new HashSet<object>(), 0, ref budget) : new List<object>();

            // MA 的菜单项：参数不在描述符里的，上传时 MA 会自动加（Toggle / Button 是 Bool，Radial 是 Float）
            var maItems = new List<object>();
            var extra = new Dictionary<string, (string type, bool synced)>();
            foreach (var c in avatar.GetComponentsInChildren<Component>(true))
            {
                if (c == null) continue;
                string full = c.GetType().FullName;
                if (full == "nadena.dev.modular_avatar.core.ModularAvatarMenuItem")
                {
                    var control = Member(c, "Control");
                    string type = ControlType(control), param = Member(Member(control, "parameter"), "name") as string;
                    bool synced = Member(c, "isSynced") is bool sy && sy, saved = Member(c, "isSaved") is bool sv && sv, def = Member(c, "isDefault") is bool d && d;
                    string label = Member(c, "label") as string;
                    if (maItems.Count < 100)
                        maItems.Add(new { path = RelPath(root, c.transform), label = string.IsNullOrEmpty(label) ? c.gameObject.name : label, type, parameter = param, synced, saved, isDefault = def, active = c.gameObject.activeInHierarchy });
                    if (!string.IsNullOrEmpty(param) && !known.Contains(param) && (type == "Toggle" || type == "Button" || type == "RadialPuppet"))
                        extra[param] = (type == "RadialPuppet" ? "Float" : "Bool", synced);
                }
                else if (full == "nadena.dev.modular_avatar.core.ModularAvatarParameters" && Member(c, "parameters") is IEnumerable cfgs)
                {
                    foreach (var cfg in cfgs)
                    {
                        string name = Member(cfg, "nameOrPrefix") as string, sync = Member(cfg, "syncType")?.ToString() ?? "";
                        bool local = Member(cfg, "localOnly") is bool lo && lo, isPrefix = Member(cfg, "isPrefix") is bool ip && ip, inner = Member(cfg, "internalParameter") is bool ii && ii;
                        if (string.IsNullOrEmpty(name) || isPrefix || known.Contains(name) || sync == "NotSynced" || sync == "") continue;
                        extra[(inner ? c.GetInstanceID() + ":" : "") + name] = (sync, !local);
                    }
                }
            }
            var vrcfury = avatar.GetComponentsInChildren<Component>(true).Where(c => c != null && Owner(c.GetType()) == "VRCFury").Select(c => RelPath(root, c.transform)).Distinct().Take(40).ToList();
            int cost = Cost(ps), extraCost = extra.Values.Where(x => x.synced).Sum(x => Bits(x.type));
            return new SuccessResponse($"「{avatar.name}」：描述符参数 {cost} 位，MA 上传时大约再加 {extraCost} 位，合计约 {cost + extraCost} / 256", new
            {
                avatar = avatar.name,
                menu = tree,
                parameters = ps.Take(150).Select(x => new { x.name, x.type, x.synced, x.saved, bits = x.synced ? Bits(x.type) : 0 }).ToList(),
                parameterBits = cost,
                maMenuItems = maItems,
                maAddedParameters = extra.Select(x => new { name = x.Key.Contains(":") ? x.Key.Substring(x.Key.IndexOf(':') + 1) : x.Key, type = x.Value.type, synced = x.Value.synced, bits = x.Value.synced ? Bits(x.Value.type) : 0 }).Take(100).ToList(),
                estimatedBits = cost + extraCost,
                limit = 256,
                vrcfuryObjects = vrcfury,
                note = "MA / VRCFury 上传时才生成的参数是估算（VRCFury 的开关不在这里算）；以 SDK 构建面板为准",
            });
        }

        // ---------- animator ----------

        static IEnumerable<UnityEditor.Animations.AnimatorState> States(UnityEditor.Animations.AnimatorStateMachine sm, int depth = 0)
        {
            if (sm == null || depth > 8) yield break;
            foreach (var s in sm.states) if (s.state != null) yield return s.state;
            foreach (var child in sm.stateMachines)
                foreach (var s in States(child.stateMachine, depth + 1)) yield return s;
        }

        // 要看的动画控制器：描述符各层 + MA Merge Animator
        static List<(string source, UnityEditor.Animations.AnimatorController controller)> Controllers(GameObject avatar)
        {
            var list = new List<(string, UnityEditor.Animations.AnimatorController)>();
            var descriptor = Descriptor(avatar);
            if (descriptor != null)
                foreach (var l in Layers(descriptor))
                    if (l.controller is UnityEditor.Animations.AnimatorController ac) list.Add(("描述符 " + l.type, ac));
            foreach (var c in avatar.GetComponentsInChildren<Component>(true))
                if (c != null && c.GetType().FullName == "nadena.dev.modular_avatar.core.ModularAvatarMergeAnimator" && Member(c, "animator") is UnityEditor.Animations.AnimatorController mac)
                    list.Add(($"MA Merge Animator（{RelPath(avatar.transform, c.transform)}，{Member(c, "layerType")}{(Member(c, "matchAvatarWriteDefaults") is bool m && m ? "，勾了 Match Avatar Write Defaults" : "")}）", mac));
            return list.GroupBy(x => x.Item2).Select(g => g.First()).ToList();
        }

        static object AnimatorReport(GameObject avatar)
        {
            var result = new List<object>();
            int mixed = 0;
            foreach (var (source, ac) in Controllers(avatar))
            {
                int on = 0, off = 0;
                var layers = new List<object>();
                foreach (var layer in ac.layers)
                {
                    var states = States(layer.stateMachine).ToList();
                    int lon = states.Count(s => s.writeDefaultValues), loff = states.Count - lon;
                    on += lon; off += loff;
                    layers.Add(new
                    {
                        layer.name,
                        weight = layer.defaultWeight,
                        blending = layer.blendingMode.ToString(),
                        states = states.Count,
                        wdOn = lon,
                        wdOff = loff,
                        empty = states.Count(s => s.motion == null),
                        blendTrees = states.Count(s => s.motion is UnityEditor.Animations.BlendTree),
                        mask = layer.avatarMask != null ? layer.avatarMask.name : null,
                    });
                }
                bool isMixed = on > 0 && off > 0;
                if (isMixed) mixed++;
                result.Add(new
                {
                    source,
                    controller = ac.name,
                    path = AssetDatabase.GetAssetPath(ac),
                    parameters = ac.parameters.Length,
                    writeDefaults = on == 0 && off == 0 ? "没有状态" : isMixed ? $"混用（开 {on}、关 {off}）" : on > 0 ? "全开" : "全关",
                    layers = layers.Take(60).ToList(),
                });
            }
            return new SuccessResponse(result.Count == 0 ? $"「{avatar.name}」没有动画控制器" : $"「{avatar.name}」：{result.Count} 个动画控制器" + (mixed > 0 ? $"，{mixed} 个 Write Defaults 混用" : "，Write Defaults 没有混用"), new
            {
                avatar = avatar.name,
                controllers = result,
                note = "WD 只看同一个控制器里是否一致；MA Merge Animator 合并时可能按自己的设置改 WD（Match Avatar Write Defaults）",
            });
        }

        // ---------- physbones ----------

        static string Num(object v) => v is float f ? (Mathf.Round(f * 100) / 100).ToString() : v?.ToString();

        static object PhysBones(GameObject avatar)
        {
            var root = avatar.transform;
            var all = avatar.GetComponentsInChildren<Component>(true).Where(c => c != null).ToList();
            var bones = all.Where(c => c.GetType().Name == "VRCPhysBone").ToList();
            var colliders = all.Where(c => c.GetType().Name == "VRCPhysBoneCollider").ToList();
            var usedBy = colliders.ToDictionary(c => c, c => 0);
            var list = new List<object>();
            int transforms = 0;
            foreach (var pb in bones)
            {
                var rootSet = Member(pb, "rootTransform") as Transform;
                var start = rootSet != null ? rootSet : pb.transform; // 没设 Root Transform 时用组件所在的物体（Unity 的空引用不能用 ??）
                var ignore = (Member(pb, "ignoreTransforms") as IEnumerable)?.OfType<Transform>().Where(x => x != null).ToList() ?? new List<Transform>();
                int count = start.GetComponentsInChildren<Transform>(true).Count(x => !ignore.Any(i => x == i || x.IsChildOf(i)));
                transforms += count;
                var cols = (Member(pb, "colliders") as IEnumerable)?.OfType<Component>().Where(x => x != null).ToList() ?? new List<Component>();
                foreach (var c in cols) if (usedBy.ContainsKey(c)) usedBy[c]++;
                if (list.Count >= 80) continue;
                list.Add(new
                {
                    path = RelPath(root, pb.transform),
                    root = RelPath(root, start),
                    transforms = count,
                    enabled = pb is Behaviour b ? b.enabled : true,
                    pull = Num(Member(pb, "pull")),
                    spring = Num(Member(pb, "spring")),
                    stiffness = Num(Member(pb, "stiffness")),
                    gravity = Num(Member(pb, "gravity")),
                    immobile = Num(Member(pb, "immobile")),
                    radius = Num(Member(pb, "radius")),
                    allowCollision = Member(pb, "allowCollision")?.ToString(),
                    limitType = Member(pb, "limitType")?.ToString(),
                    maxAngle = Num(Member(pb, "maxAngleX")),
                    allowGrabbing = Member(pb, "allowGrabbing")?.ToString(),
                    allowPosing = Member(pb, "allowPosing")?.ToString(),
                    colliders = cols.Select(c => RelPath(root, c.transform)).ToList(),
                });
            }
            var colList = colliders.Take(60).Select(c => new
            {
                path = RelPath(root, c.transform),
                shape = Member(c, "shapeType")?.ToString(),
                radius = Num(Member(c, "radius")),
                height = Num(Member(c, "height")),
                insideBounds = Member(c, "insideBounds"),
                usedBy = usedBy[c],
            }).ToList();
            return new SuccessResponse($"「{avatar.name}」：{bones.Count} 个 PhysBone（带动 {transforms} 根骨骼），{colliders.Count} 个碰撞体", new
            {
                avatar = avatar.name,
                physBones = list,
                colliders = colList,
                totals = new { physBones = bones.Count, transforms, colliders = colliders.Count },
                limitsPC = "PhysBone 组件 Good ≤8 / Medium ≤16 / Poor ≤32；受影响骨骼 Good ≤64 / Medium ≤128 / Poor ≤256；碰撞体 Good ≤8 / Medium ≤16 / Poor ≤32",
            });
        }

        // ---------- add_toggle ----------

        internal static Type MaType(string name) => FindType("nadena.dev.modular_avatar.core." + name);

        internal static object AddToggle(GameObject avatar, JObject args)
        {
            string name = (args["name"]?.ToString() ?? "").Trim();
            if (name == "" || name.Length > 40) return new ErrorResponse("name 要写开关在菜单里显示的名字（1～40 个字）");
            var paths = (args["objects"] as JArray)?.Select(x => x.ToString()).Where(x => x != "").Distinct().ToList() ?? new List<string>();
            if (paths.Count == 0 || paths.Count > 20) return new ErrorResponse("objects 要写 1～20 个要开关的物体（相对模型根物体的路径，如 Outfit/Skirt）");
            Type installer = MaType("ModularAvatarMenuInstaller"), item = MaType("ModularAvatarMenuItem"), toggle = MaType("ModularAvatarObjectToggle");
            if (installer == null || item == null || toggle == null) return new ErrorResponse("这个工程没装 Modular Avatar 1.10 以上（找不到 MA Menu Item / Object Toggle），先在「Unity 工程 → 管理」装 MA");
            var root = avatar.transform;
            var targets = new List<GameObject>();
            foreach (var path in paths)
            {
                var tr = root.Find(path);
                if (tr == null) return new ErrorResponse($"模型下面没有「{path}」（路径从模型根物体下一层写起，用 / 分隔）");
                if (tr == root) return new ErrorResponse("不能开关模型根物体本身");
                var hips = avatar.GetComponent<Animator>() is Animator an && an.isHuman ? an.GetBoneTransform(HumanBodyBones.Hips) : null;
                if (hips != null && (hips == tr || hips.IsChildOf(tr))) return new ErrorResponse($"「{path}」是身体骨架（里面有 Hips），关掉整个模型都会出问题；请指定衣服、配件这类物体");
                var face = Member(Descriptor(avatar), "VisemeSkinnedMesh") as Component;
                if (face != null && face.transform.IsChildOf(tr)) return new ErrorResponse($"「{path}」里有脸 / 身体网格，不能做成开关");
                targets.Add(tr.gameObject);
            }
            bool defaultOn = args["default_on"]?.Type == JTokenType.Boolean ? args["default_on"].Value<bool>() : targets[0].activeSelf;
            bool saved = args["saved"]?.Type != JTokenType.Boolean || args["saved"].Value<bool>();
            bool synced = args["synced"]?.Type != JTokenType.Boolean || args["synced"].Value<bool>();
            string param = "VRCLib/" + name;

            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName("AI 加开关：" + name);
            // 子菜单：模型下面的「开关（VRC素材库）」，MA Menu Installer + MA Menu Item（SubMenu，菜单项来自子物体）
            const string holderName = "开关（VRC素材库）";
            var holder = root.Find(holderName)?.gameObject;
            if (holder == null)
            {
                holder = new GameObject(holderName);
                Undo.RegisterCreatedObjectUndo(holder, "AI 加开关");
                holder.transform.SetParent(root, false);
                Undo.AddComponent(holder, installer);
                var sub = Undo.AddComponent(holder, item);
                InitMenuItem(sub, 103, "", 0, "开关", true, true, false);
            }
            var go = new GameObject(name);
            Undo.RegisterCreatedObjectUndo(go, "AI 加开关");
            go.transform.SetParent(holder.transform, false);
            var mi = Undo.AddComponent(go, item);
            InitMenuItem(mi, 102, param, 1, name, saved, synced, defaultOn);
            var ot = Undo.AddComponent(go, toggle);
            var so = new SerializedObject(ot);
            var objs = so.FindProperty("m_objects");
            objs.arraySize = targets.Count;
            for (int i = 0; i < targets.Count; i++)
            {
                var el = objs.GetArrayElementAtIndex(i);
                el.FindPropertyRelative("Object.referencePath").stringValue = RelPath(root, targets[i].transform);
                var target = el.FindPropertyRelative("Object.targetObject");
                if (target != null) target.objectReferenceValue = targets[i];
                el.FindPropertyRelative("Active").boolValue = true;
            }
            so.ApplyModifiedProperties();
            // 开 = 显示：物体在场景里先关掉，由开关决定显示不显示（默认开时 MA 的预览里照样看得到）
            foreach (var g in targets)
                if (g.activeSelf) { Undo.RecordObject(g, "AI 加开关"); g.SetActive(false); }
            Undo.CollapseUndoOperations(group);
            EditorUtility.SetDirty(avatar);
            return new SuccessResponse($"加好了开关「{name}」：在菜单「开关」里，开 = 显示 {targets.Count} 个物体，默认{(defaultOn ? "开" : "关")}{(saved ? "，换模型后记住" : "")}；Ctrl+Z 可以撤销", new
            {
                menuItem = RelPath(root, go.transform),
                parameter = param,
                defaultOn,
                saved,
                synced,
                bits = synced ? 1 : 0,
                objects = targets.Select(x => RelPath(root, x.transform)).ToList(),
                note = "物体在场景里被关掉了，开关打开时才显示；MA 的预览会按默认值显示",
            });
        }

        // InitMenuItem：用 SerializedObject 设 MA Menu Item（不调 MA 的内部方法）
        static void InitMenuItem(Component c, int type, string param, float value, string label, bool saved, bool synced, bool isDefault)
        {
            var so = new SerializedObject(c);
            so.FindProperty("Control.type").intValue = type;
            so.FindProperty("Control.value").floatValue = value;
            so.FindProperty("Control.parameter.name").stringValue = param;
            so.FindProperty("label").stringValue = label;
            so.FindProperty("isSaved").boolValue = saved;
            so.FindProperty("isSynced").boolValue = synced;
            so.FindProperty("isDefault").boolValue = isDefault;
            so.FindProperty("automaticValue").boolValue = false;
            so.FindProperty("MenuSource").intValue = 1; // Children（子物体当菜单项）
            so.ApplyModifiedProperties();
        }

        // ---------- set_wd ----------

        static object SetWriteDefaults(GameObject avatar, string controller, JToken on)
        {
            if (on == null || on.Type != JTokenType.Boolean) return new ErrorResponse("on 要写 true（全开）或 false（全关）");
            if (string.IsNullOrEmpty(controller)) return new ErrorResponse("controller 要写动画控制器的名字（先用 animator 看有哪些）");
            bool value = on.Value<bool>();
            var hit = Controllers(avatar).Where(x => x.controller.name == controller).Select(x => x.controller).FirstOrDefault();
            if (hit == null) return new ErrorResponse($"模型用到的动画控制器里没有「{controller}」，现有：{string.Join("、", Controllers(avatar).Select(x => x.controller.name).Distinct())}");
            string assetPath = AssetDatabase.GetAssetPath(hit);
            if (assetPath.StartsWith("Packages/", StringComparison.Ordinal))
                return new ErrorResponse($"「{hit.name}」在 VPM 包里（{assetPath}），改不了也不该改（包更新会覆盖）。如果它是 MA Merge Animator 合并进来的，可以在那个 MA Merge Animator 上勾「Match Avatar Write Defaults」");
            int group = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName("AI 统一 Write Defaults");
            int changed = 0, total = 0;
            foreach (var layer in hit.layers)
                foreach (var s in States(layer.stateMachine))
                {
                    total++;
                    if (s.writeDefaultValues == value) continue;
                    Undo.RecordObject(s, "AI 统一 Write Defaults");
                    s.writeDefaultValues = value;
                    EditorUtility.SetDirty(s);
                    changed++;
                }
            Undo.CollapseUndoOperations(group);
            EditorUtility.SetDirty(hit);
            AssetDatabase.SaveAssetIfDirty(hit);
            return new SuccessResponse($"「{hit.name}」的 {total} 个状态里改了 {changed} 个，现在 Write Defaults 全{(value ? "开" : "关")}；Ctrl+Z 可以撤销", new { controller = hit.name, path = AssetDatabase.GetAssetPath(hit), changed, total, writeDefaults = value });
        }

        // ---------- add_prefab / setup_outfit ----------

        static object AddPrefab(GameObject avatar, string prefabPath)
        {
            prefabPath = (prefabPath ?? "").Trim().Replace('\\', '/');
            if (!prefabPath.StartsWith("Assets/", StringComparison.Ordinal) || !prefabPath.EndsWith(".prefab", StringComparison.OrdinalIgnoreCase))
                return new ErrorResponse("prefab 要写 Assets/ 开头的 .prefab 路径（用 manage_asset search 找）");
            var asset = AssetDatabase.LoadAssetAtPath<GameObject>(prefabPath);
            if (asset == null) return new ErrorResponse($"没有「{prefabPath}」这个 prefab");
            var descriptorType = FindType(DescriptorType);
            if (descriptorType != null && asset.GetComponentInChildren(descriptorType, true) != null)
                return new ErrorResponse("这是一个完整的模型（带 Avatar Descriptor），不是衣服 / 配件，不能放到模型下面");
            var go = PlacePrefab(asset, avatar.transform);
            if (go == null) return new ErrorResponse("放不进场景");
            EditorUtility.SetDirty(avatar);
            bool hasArmature = go.GetComponentsInChildren<Transform>(true).Any(x => x.name.IndexOf("hips", StringComparison.OrdinalIgnoreCase) >= 0);
            bool hasMa = go.GetComponentsInChildren<Component>(true).Any(c => c != null && Owner(c.GetType()) == "MA");
            return new SuccessResponse($"已把「{asset.name}」放到「{avatar.name}」下面；Ctrl+Z 可以撤销", new
            {
                path = RelPath(avatar.transform, go.transform),
                hasArmature,
                hasMaComponents = hasMa,
                next = hasArmature && !go.GetComponentsInChildren<Component>(true).Any(c => c != null && c.GetType().Name == "ModularAvatarMergeArmature")
                    ? "这是带骨架的衣服，接着用 setup_outfit" : hasMa ? "prefab 里已经有 MA 组件，一般不用再 setup_outfit" : "没有骨架，可能是配件；要挂到某根骨骼上时用 MA Bone Proxy",
            });
        }

        internal static GameObject PlacePrefab(GameObject asset, Transform parent, bool keepOffset = false)
        {
            var go = PrefabUtility.InstantiatePrefab(asset, parent.gameObject.scene) as GameObject;
            if (go == null) return null;
            Undo.RegisterCreatedObjectUndo(go, "放入 " + asset.name);
            Undo.SetTransformParent(go.transform, parent, "放入 " + asset.name);
            Undo.RecordObject(go.transform, "定位 " + asset.name);
            go.transform.localPosition = keepOffset ? asset.transform.localPosition : Vector3.zero;
            go.transform.localRotation = keepOffset ? asset.transform.localRotation : Quaternion.identity;
            go.transform.localScale = keepOffset ? asset.transform.localScale : Vector3.one;
            return go;
        }

        internal static MethodInfo FindSetupOutfit()
        {
            var editor = FindType("nadena.dev.modular_avatar.core.editor.SetupOutfit");
            return editor?.GetMethod("SetupOutfitUI", BindingFlags.Public | BindingFlags.Static, null, new[] { typeof(GameObject) }, null);
        }

        static object SetupOutfit(GameObject avatar, string outfitPath)
        {
            if (string.IsNullOrEmpty(outfitPath)) return new ErrorResponse("outfit 要写衣服在模型下面的路径（如 Dress）");
            var tr = avatar.transform.Find(outfitPath);
            if (tr == null) return new ErrorResponse($"模型下面没有「{outfitPath}」");
            return SetupOutfit(avatar, tr);
        }

        internal static object SetupOutfit(GameObject avatar, Transform tr)
        {
            var outfitPath = RelPath(avatar.transform, tr);
            var hips = avatar.GetComponent<Animator>() is Animator an && an.isHuman ? an.GetBoneTransform(HumanBodyBones.Hips) : null;
            if (hips != null && (hips == tr || hips.IsChildOf(tr))) return new ErrorResponse($"「{outfitPath}」是模型自己的骨架，不是衣服");
            var method = FindSetupOutfit();
            if (method == null) return new ErrorResponse("这个工程的 Modular Avatar 没有 Setup Outfit（没装或太旧），先在「Unity 工程 → 管理」装 / 更新 MA");
            method.Invoke(null, new object[] { tr.gameObject });
            var merge = tr.GetComponentsInChildren<Component>(true).FirstOrDefault(c => c != null && c.GetType().Name == "ModularAvatarMergeArmature");
            if (merge == null) return new ErrorResponse("MA 没能设置这件衣服（Unity 里可能弹了错误窗口，常见原因：衣服里找不到 Hips 骨骼、不是给人形模型做的）。请看一下 Unity 的提示");
            EditorUtility.SetDirty(avatar);
            return new SuccessResponse($"已对「{tr.name}」执行 MA Setup Outfit：衣服骨架会在上传 / 进 Play 时合到身体上；Ctrl+Z 可以撤销", new
            {
                outfit = RelPath(avatar.transform, tr),
                mergeArmature = RelPath(avatar.transform, merge.transform),
                note = "编辑模式下衣服骨骼还是分开的，这是正常的；进 Play 模式或用 capture 看效果",
            });
        }

        // ---------- capture（全身照） ----------

        static object CaptureBody(GameObject avatar, string angle, int size)
        {
            size = Mathf.Clamp(size, 256, 1024);
            int w = size * 3 / 4, h = size;
            var renderers = avatar.GetComponentsInChildren<Renderer>(false).Where(r => r.enabled && !(r is ParticleSystemRenderer)).ToList();
            if (renderers.Count == 0) return new ErrorResponse("模型下面没有显示中的网格，拍不了");
            var bounds = renderers[0].bounds;
            foreach (var r in renderers) bounds.Encapsulate(r.bounds);
            var root = avatar.transform;
            // 太离谱的范围（世界固定物体、超大特效）按身高收一收：以脚底到头顶为准
            var animator = avatar.GetComponent<Animator>();
            var head = animator != null && animator.isHuman ? animator.GetBoneTransform(HumanBodyBones.Head) : null;
            if (head != null)
            {
                float height = Mathf.Max(0.3f, (head.position.y - root.position.y) * 1.15f);
                if (bounds.size.y > height * 1.6f || bounds.size.x > height * 1.6f)
                    bounds = new Bounds(root.position + Vector3.up * height / 2, new Vector3(height * 0.8f, height, height * 0.8f));
            }
            float turn = angle == "back" ? 180f : angle == "side" ? 90f : angle == "three_quarter" ? 35f : 0f;
            Vector3 forward = Quaternion.AngleAxis(turn, Vector3.up) * Vector3.ProjectOnPlane(root.forward, Vector3.up).normalized;
            const float fov = 30f;
            float frameH = bounds.size.y * 1.08f, frameW = Mathf.Max(bounds.size.x, bounds.size.z) * 1.08f;
            float half = Mathf.Max(frameH * 0.5f, frameW * 0.5f * h / w);
            float distance = half / Mathf.Tan(fov * 0.5f * Mathf.Deg2Rad) + Mathf.Max(bounds.extents.x, bounds.extents.z);

            var holder = new GameObject("VrcAvatarCapture") { hideFlags = HideFlags.HideAndDontSave };
            var rt = new RenderTexture(w, h, 24, RenderTextureFormat.ARGB32, RenderTextureReadWrite.sRGB) { antiAliasing = 4 };
            var tex = new Texture2D(w, h, TextureFormat.RGB24, false);
            var previous = RenderTexture.active;
            try
            {
                var cam = holder.AddComponent<Camera>();
                cam.transform.position = bounds.center + forward * distance;
                cam.transform.LookAt(bounds.center);
                cam.fieldOfView = fov;
                cam.nearClipPlane = 0.01f;
                cam.farClipPlane = distance * 4;
                cam.clearFlags = CameraClearFlags.SolidColor;
                cam.backgroundColor = new Color(0.55f, 0.55f, 0.58f);
                cam.targetTexture = rt;
                var lightObject = new GameObject("VrcAvatarCaptureLight") { hideFlags = HideFlags.HideAndDontSave };
                lightObject.transform.SetParent(holder.transform);
                lightObject.transform.rotation = Quaternion.LookRotation(-forward + Vector3.down * 0.4f);
                var light = lightObject.AddComponent<Light>();
                light.type = LightType.Directional;
                light.intensity = 0.9f;
                cam.Render();
                RenderTexture.active = rt;
                tex.ReadPixels(new Rect(0, 0, w, h), 0, 0);
                tex.Apply();
                var jpg = tex.EncodeToJPG(85);
                return new SuccessResponse("拍好了", new { image = "data:image/jpeg;base64," + Convert.ToBase64String(jpg), angle, body = true });
            }
            finally
            {
                RenderTexture.active = previous;
                UnityEngine.Object.DestroyImmediate(holder);
                UnityEngine.Object.DestroyImmediate(tex);
                rt.Release();
                UnityEngine.Object.DestroyImmediate(rt);
            }
        }

        // ---------- fix_pose ----------

        static int Depth(Transform t)
        {
            int d = 0;
            for (var x = t; x != null; x = x.parent) d++;
            return d;
        }

        static object FixPose(GameObject avatar, bool dryRun)
        {
            var animator = avatar.GetComponent<Animator>();
            var model = animator != null ? animator.avatar : null;
            if (model == null || !model.isHuman) return new ErrorResponse("这个模型的 Animator 没有 Humanoid 的 Avatar，读不到导入时的姿势；请用户用「VRC 素材库 → 修复 T-Pose」窗口的「参照模型」方式");
            var pose = new Dictionary<string, (Vector3 pos, Quaternion rot)>();
            foreach (var b in model.humanDescription.skeleton)
                if (!string.IsNullOrEmpty(b.name) && !pose.ContainsKey(b.name)) pose[b.name] = (b.position, b.rotation);
            var hips = animator.GetBoneTransform(HumanBodyBones.Hips);
            if (hips == null || pose.Count == 0) return new ErrorResponse("找不到 Hips 骨骼或导入姿势");
            var armature = hips.parent != null && hips.parent != avatar.transform ? hips.parent : hips;

            var targets = new Dictionary<Transform, (Vector3 pos, Quaternion rot)>();
            var seen = new HashSet<string>();
            foreach (var t in armature.GetComponentsInChildren<Transform>(true).OrderBy(Depth))
                if (pose.TryGetValue(t.name, out var p) && seen.Add(t.name)) targets[t] = (p.pos, p.rot); // 同名的取最浅的那根

            int bones = 0;
            float maxAngle = 0;
            var changed = new List<Transform>();
            foreach (var pair in targets)
            {
                var t = pair.Key;
                float angle = Quaternion.Angle(t.localRotation, pair.Value.rot);
                bool movePos = t == hips && (t.localPosition - pair.Value.pos).sqrMagnitude > 1e-10f;
                if (angle < 0.01f && !movePos) continue;
                maxAngle = Mathf.Max(maxAngle, angle);
                changed.Add(t);
                bones++;
            }
            if (changed.Count == 0) return new SuccessResponse($"「{avatar.name}」的姿势和导入时一样，不用修", new { bones = 0 });
            if (dryRun) return new SuccessResponse($"「{avatar.name}」有 {bones} 根骨骼和导入姿势不一样（最多差 {maxAngle:0}°；只差几度的多半是手指，模型本来就这样摆，不用修）", new { bones, maxAngle = Mathf.Round(maxAngle) });
            Undo.IncrementCurrentGroup(); // 每次修复自成一步，Ctrl+Z 只撤这一次
            Undo.RecordObjects(changed.Cast<UnityEngine.Object>().ToArray(), "修复 T-Pose");
            foreach (var t in changed)
            {
                var p = targets[t];
                t.localRotation = p.rot;
                if (t == hips) t.localPosition = p.pos;
                PrefabUtility.RecordPrefabInstancePropertyModifications(t);
            }
            SceneView.RepaintAll();
            return new SuccessResponse($"恢复了「{avatar.name}」{bones} 根骨骼的姿势（最多差 {maxAngle:0}°），Ctrl+Z 可以撤销", new { bones, maxAngle = Mathf.Round(maxAngle) });
        }
    }
}