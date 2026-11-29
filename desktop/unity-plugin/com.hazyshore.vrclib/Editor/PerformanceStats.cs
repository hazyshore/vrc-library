// 性能检查：按 VRChat 的性能等级（PC）逐项统计一个 Avatar。
// 只读，不改场景里的任何东西。VRChat SDK 的组件（PhysBone、Contact、VRC 约束）按类型名认，不直接引用 SDK，
// 所以没装 SDK、或 SDK 改了程序集名字时也能编译。统计方式尽量和 VRChat 一致，但最终以 SDK 上传面板为准：
// Modular Avatar、AAO 这类非破坏工具会在上传时合并 / 优化，这里看到的是场景里现在的样子。
using System;
using System.Collections;
using System.Collections.Generic;
using System.Reflection;
using UnityEngine;
using UnityEngine.Animations;
using UnityEngine.Experimental.Rendering;

namespace Hazyshore.VrcLibrary.Editor
{
    internal enum Rank { Excellent, Good, Medium, Poor, VeryPoor }

    internal sealed class StatRow
    {
        public string Label;
        public string Tip;          // 超标时给的改法提示
        public string Unit = "";    // 显示单位
        public double Value;
        public bool IsBool;
        public double[] Limits;     // Excellent、Good、Medium、Poor 各自的上限；超过 Poor 就是 Very Poor
        public Vector3 BoundsSize;  // 只有「包围盒」用
        public Vector3[] BoundsLimits;
        public Rank Rank;
        public readonly List<UnityEngine.Object> Sources = new List<UnityEngine.Object>();

        public string Display
        {
            get
            {
                if (IsBool) return Value > 0 ? "开" : "关";
                if (BoundsLimits != null) return $"{BoundsSize.x:0.00} × {BoundsSize.y:0.00} × {BoundsSize.z:0.00} m";
                if (Unit == "MB") return $"{Value:0.0} MB";
                return Value.ToString("#,0") + Unit;
            }
        }

        // 下一档的上限，提示用（例如「Good ≤ 70,000」）
        public string NextLimit
        {
            get
            {
                if (Rank == Rank.Excellent || Limits == null && BoundsLimits == null) return "";
                int i = Math.Min((int)Rank - 1, 3);
                string name = ((Rank)i).ToString();
                if (BoundsLimits != null) { var b = BoundsLimits[i]; return $"{name} ≤ {b.x:0.#}×{b.y:0.#}×{b.z:0.#}"; }
                if (IsBool) return $"{name}：关";
                return Unit == "MB" ? $"{name} ≤ {Limits[i]:0} MB" : $"{name} ≤ {Limits[i]:#,0}";
            }
        }
    }

    internal static class PerformanceStats
    {
        // VRChat PC 的性能等级上限（Excellent, Good, Medium, Poor）
        static readonly Dictionary<string, double[]> Pc = new Dictionary<string, double[]>
        {
            { "tris", new double[] { 32000, 70000, 70000, 70000 } },
            { "texmem", new double[] { 40, 75, 110, 150 } },
            { "skinned", new double[] { 1, 2, 8, 16 } },
            { "meshes", new double[] { 4, 8, 16, 24 } },
            { "materials", new double[] { 4, 8, 16, 32 } },
            { "physbones", new double[] { 4, 8, 16, 32 } },
            { "pbTransforms", new double[] { 16, 64, 128, 256 } },
            { "pbColliders", new double[] { 4, 8, 16, 32 } },
            { "pbChecks", new double[] { 32, 128, 256, 512 } },
            { "contacts", new double[] { 8, 16, 24, 32 } },
            { "constraints", new double[] { 100, 250, 300, 350 } },
            { "animators", new double[] { 1, 4, 16, 32 } },
            { "bones", new double[] { 75, 150, 256, 400 } },
            { "lights", new double[] { 0, 0, 0, 1 } },
            { "particleSystems", new double[] { 0, 4, 8, 16 } },
            { "particles", new double[] { 0, 300, 1000, 2500 } },
            { "meshParticlePolys", new double[] { 0, 1000, 2000, 5000 } },
            { "trails", new double[] { 0, 0, 1, 1 } },
            { "particleCollision", new double[] { 0, 0, 1, 1 } },
            { "trailRenderers", new double[] { 1, 2, 4, 8 } },
            { "lineRenderers", new double[] { 1, 2, 4, 8 } },
            { "cloths", new double[] { 0, 1, 1, 1 } },
            { "clothVertices", new double[] { 0, 50, 100, 200 } },
            { "colliders", new double[] { 0, 1, 8, 8 } },
            { "rigidbodies", new double[] { 0, 1, 8, 8 } },
            { "audio", new double[] { 1, 4, 8, 8 } },
        };

        static readonly Vector3[] PcBounds = { new Vector3(2.5f, 2.5f, 2.5f), new Vector3(4, 4, 4), new Vector3(5, 6, 5), new Vector3(5, 6, 5) };

        // 上一次 Analyze 的数值是不是来自 VRChat SDK（窗口、改模信息里提示用）
        public static bool FromSdk;

        public static Rank Worst(IEnumerable<StatRow> rows)
        {
            var worst = Rank.Excellent;
            foreach (var r in rows) if (r.Rank > worst) worst = r.Rank;
            return worst;
        }

        public static List<StatRow> Analyze(GameObject root)
        {
            var rows = new List<StatRow>();
            StatRow Row(string key, string label, string tip, string unit = "")
            {
                var r = new StatRow { Label = label, Tip = tip, Unit = unit, Limits = Pc[key] };
                rows.Add(r);
                return r;
            }

            var tris = Row("tris", "三角面", "删掉看不见的部分（衣服里的身体、不用的衣服），或用 AAO / lilNDMFMeshSimplifier 减面。");
            var bounds = new StatRow { Label = "包围盒", Tip = "有东西离身体太远（特效、拉长的骨骼、没放好的物件），把它挪回来或删掉。", BoundsLimits = PcBounds };
            rows.Add(bounds);
            var texmem = Row("texmem", "贴图显存", "把贴图的 Max Size 调小（2048 → 1024），去掉没用的贴图，压缩格式别用 RGBA32。", "MB");
            var skinned = Row("skinned", "蒙皮网格", "把多个 Skinned Mesh 合并（AAO 的 Merge Skinned Mesh 或 Modular Avatar 合并到身体上）。");
            var meshes = Row("meshes", "普通网格", "把小物件合并到一个网格里，或改成蒙皮网格后合并。");
            var materials = Row("materials", "材质槽", "合并材质（贴图打包到一张上），删掉没用的材质槽。");
            var physbones = Row("physbones", "PhysBone 组件", "把同一组头发 / 裙摆合成一个 PhysBone，删掉不需要摆动的。");
            var pbTransforms = Row("pbTransforms", "PhysBone 影响的骨骼", "用 Ignore Transforms 排除不用动的骨骼，或减少骨骼链长度。");
            var pbColliders = Row("pbColliders", "PhysBone 碰撞体", "删掉用不到的碰撞体，多个 PhysBone 共用同一个碰撞体。");
            var pbChecks = Row("pbChecks", "PhysBone 碰撞检测", "减少每个 PhysBone 挂的碰撞体，或减少受碰撞影响的骨骼。");
            var contacts = Row("contacts", "Contact 组件", "删掉不用的 Contact Sender / Receiver。");
            var constraints = Row("constraints", "约束", "删掉不用的约束，能用骨骼父子关系代替的就代替。");
            var animators = Row("animators", "Animator", "物件上多余的 Animator 删掉，只留根上的。");
            var bones = Row("bones", "骨骼", "删掉没有蒙皮权重的骨骼（AAO 的 Trace and Optimize 会自动做）。");
            var lights = Row("lights", "灯光", "Avatar 上的灯光很耗性能，尽量删掉。");
            var particleSystems = Row("particleSystems", "粒子系统", "减少粒子系统数量，或做成可开关的。");
            var particles = Row("particles", "最多粒子数", "调小粒子系统的 Max Particles。");
            var meshParticlePolys = Row("meshParticlePolys", "网格粒子面数", "网格粒子换成面数更少的网格，或改用公告板粒子。");
            var trails = Row("trails", "粒子拖尾", "关掉粒子的 Trails 模块。");
            trails.IsBool = true;
            var particleCollision = Row("particleCollision", "粒子碰撞", "关掉粒子的 Collision 模块。");
            particleCollision.IsBool = true;
            var trailRenderers = Row("trailRenderers", "Trail Renderer", "减少拖尾组件。");
            var lineRenderers = Row("lineRenderers", "Line Renderer", "减少线条组件。");
            var cloths = Row("cloths", "Cloth", "Cloth 很耗性能，换成 PhysBone。");
            var clothVertices = Row("clothVertices", "Cloth 顶点", "Cloth 用的网格换成顶点更少的。");
            var colliders = Row("colliders", "物理碰撞体", "删掉 Avatar 上的 Collider（PhysBone 碰撞体不算在这里）。");
            var rigidbodies = Row("rigidbodies", "刚体", "删掉 Rigidbody。");
            var audio = Row("audio", "音源", "减少 Audio Source。");

            // ---------- 网格、材质、骨骼、贴图 ----------
            var boneSet = new HashSet<Transform>();
            var texSet = new HashSet<Texture>();
            var matSet = new HashSet<Material>();
            Bounds? box = null;
            foreach (var r in Live<Renderer>(root))
            {
                Mesh mesh = null;
                if (r is SkinnedMeshRenderer smr)
                {
                    mesh = smr.sharedMesh;
                    Add(skinned, smr);
                    foreach (var b in smr.bones) if (b != null && boneSet.Add(b)) bones.Value++;
                }
                else if (r is MeshRenderer)
                {
                    var mf = r.GetComponent<MeshFilter>();
                    mesh = mf != null ? mf.sharedMesh : null;
                    Add(meshes, r);
                }
                else continue; // 粒子、拖尾、线条的渲染器在下面单独算

                if (mesh != null)
                {
                    long t = TriangleCount(mesh);
                    tris.Value += t;
                    if (t > 0) tris.Sources.Add(r.gameObject);
                }
                var mats = r.sharedMaterials;
                materials.Value += mats.Length;
                if (mats.Length > 0) materials.Sources.Add(r.gameObject);
                foreach (var m in mats) if (m != null) matSet.Add(m);
                if (r.enabled && r.gameObject.activeInHierarchy)
                {
                    if (box == null) box = r.bounds;
                    else { var bb = box.Value; bb.Encapsulate(r.bounds); box = bb; }
                    bounds.Sources.Add(r.gameObject);
                }
            }
            foreach (var m in matSet)
                foreach (var name in m.GetTexturePropertyNames())
                {
                    var tex = m.GetTexture(name);
                    if (tex != null && texSet.Add(tex))
                    {
                        texmem.Value += TextureBytes(tex) / (1024.0 * 1024.0);
                        texmem.Sources.Add(tex);
                    }
                }
            if (box != null)
            {
                // 包围盒以 Avatar 根为中心：脚下到头顶、左右前后
                bounds.BoundsSize = box.Value.size;
            }

            // ---------- 粒子、拖尾、灯光等 ----------
            foreach (var ps in Live<ParticleSystem>(root))
            {
                Add(particleSystems, ps);
                particles.Value += ps.main.maxParticles;
                particles.Sources.Add(ps.gameObject);
                if (ps.trails.enabled) { trails.Value = 1; trails.Sources.Add(ps.gameObject); }
                if (ps.collision.enabled) { particleCollision.Value = 1; particleCollision.Sources.Add(ps.gameObject); }
                var pr = ps.GetComponent<ParticleSystemRenderer>();
                if (pr != null && pr.renderMode == ParticleSystemRenderMode.Mesh && pr.mesh != null)
                {
                    meshParticlePolys.Value += TriangleCount(pr.mesh) * (double)ps.main.maxParticles;
                    meshParticlePolys.Sources.Add(ps.gameObject);
                }
            }
            foreach (var c in Live<TrailRenderer>(root)) Add(trailRenderers, c);
            foreach (var c in Live<LineRenderer>(root)) Add(lineRenderers, c);
            foreach (var c in Live<Light>(root)) Add(lights, c);
            foreach (var c in Live<Animator>(root)) Add(animators, c);
            foreach (var c in Live<Rigidbody>(root)) Add(rigidbodies, c);
            foreach (var c in Live<Collider>(root)) Add(colliders, c);
            foreach (var c in Live<AudioSource>(root)) Add(audio, c);
            foreach (var c in Live<Cloth>(root))
            {
                Add(cloths, c);
                var smr = c.GetComponent<SkinnedMeshRenderer>();
                if (smr != null && smr.sharedMesh != null) clothVertices.Value += smr.sharedMesh.vertexCount;
                clothVertices.Sources.Add(c.gameObject);
            }

            // ---------- VRChat 的组件（按类型名认）和约束 ----------
            foreach (var c in Live<Component>(root))
            {
                if (c == null) continue; // 丢了脚本的组件
                var type = c.GetType();
                string n = type.Name;
                if (n == "VRCPhysBone")
                {
                    Add(physbones, c);
                    int affected = PhysBoneTransforms(c);
                    pbTransforms.Value += affected;
                    pbTransforms.Sources.Add(c.gameObject);
                    int cols = CountList(Field(c, "colliders"));
                    if (cols > 0)
                    {
                        pbChecks.Value += affected * cols;
                        pbChecks.Sources.Add(c.gameObject);
                    }
                }
                else if (n == "VRCPhysBoneCollider") Add(pbColliders, c);
                else if (n == "VRCContactSender" || n == "VRCContactReceiver") Add(contacts, c);
                else if (c is IConstraint || (n.StartsWith("VRC") && n.EndsWith("Constraint"))) Add(constraints, c);
            }

            // ---------- 有 VRChat SDK 时用 SDK 自己的统计（和上传面板、AAO 一致）；「选中」用的物体清单还是上面收集的 ----------
            var sdk = SdkPerf.Capture(root);
            FromSdk = sdk != null;
            if (sdk != null)
            {
                void Use(StatRow row, string key) { var v = SdkPerf.Num(sdk, key); if (v != null) row.Value = v.Value; }
                Use(tris, "polyCount");
                Use(texmem, "textureMegabytes");
                Use(skinned, "skinnedMeshCount");
                Use(meshes, "meshCount");
                Use(materials, "materialCount");
                Use(physbones, "physBone.componentCount");
                Use(pbTransforms, "physBone.transformCount");
                Use(pbColliders, "physBone.colliderCount");
                Use(pbChecks, "physBone.collisionCheckCount");
                Use(contacts, "contactCount");
                Use(constraints, "constraintsCount");
                Use(animators, "animatorCount");
                Use(bones, "boneCount");
                Use(lights, "lightCount");
                Use(particleSystems, "particleSystemCount");
                Use(particles, "particleTotalCount");
                Use(meshParticlePolys, "particleMaxMeshPolyCount");
                Use(trails, "particleTrailsEnabled");
                Use(particleCollision, "particleCollisionEnabled");
                Use(trailRenderers, "trailRendererCount");
                Use(lineRenderers, "lineRendererCount");
                Use(cloths, "clothCount");
                Use(clothVertices, "clothMaxVertices");
                Use(colliders, "physicsColliderCount");
                Use(rigidbodies, "physicsRigidbodyCount");
                Use(audio, "audioSourceCount");
                if (SdkPerf.Size(sdk, "aabb") is Vector3 size) bounds.BoundsSize = size;
            }

            foreach (var r in rows) r.Rank = RankOf(r);
            return rows;
        }

        // VRChat 上传时整个删掉打了 EditorOnly 标签的物体（含子物体），统计时也不算
        internal static IEnumerable<T> Live<T>(GameObject root) where T : Component
        {
            foreach (var c in root.GetComponentsInChildren<T>(true))
            {
                bool editorOnly = false;
                for (var t = c == null ? null : c.transform; t != null; t = t.parent)
                {
                    if (t.CompareTag("EditorOnly")) { editorOnly = true; break; }
                    if (t == root.transform) break;
                }
                if (!editorOnly) yield return c;
            }
        }

        static void Add(StatRow row, Component c)
        {
            row.Value++;
            row.Sources.Add(c.gameObject);
        }

        static Rank RankOf(StatRow r)
        {
            if (r.BoundsLimits != null)
            {
                for (int i = 0; i < 4; i++)
                {
                    var l = r.BoundsLimits[i];
                    if (r.BoundsSize.x <= l.x && r.BoundsSize.y <= l.y && r.BoundsSize.z <= l.z) return (Rank)i;
                }
                return Rank.VeryPoor;
            }
            for (int i = 0; i < 4; i++) if (r.Value <= r.Limits[i] + 1e-9) return (Rank)i;
            return Rank.VeryPoor;
        }

        internal static long TriangleCount(Mesh mesh)
        {
            long n = 0;
            for (int i = 0; i < mesh.subMeshCount; i++)
            {
                var topo = mesh.GetTopology(i);
                if (topo == MeshTopology.Triangles) n += (long)mesh.GetIndexCount(i) / 3;
                else if (topo == MeshTopology.Quads) n += (long)mesh.GetIndexCount(i) / 4 * 2;
            }
            return n;
        }

        // 贴图占的显存：按格式的块大小逐级 mipmap 累加（和 VRChat 的算法一样只看贴图本身，不含读写副本）
        internal static long TextureBytes(Texture tex)
        {
            var format = tex.graphicsFormat;
            if (format == GraphicsFormat.None) return 0;
            long blockSize = GraphicsFormatUtility.GetBlockSize(format);
            int bw = (int)Math.Max(1, GraphicsFormatUtility.GetBlockWidth(format));
            int bh = (int)Math.Max(1, GraphicsFormatUtility.GetBlockHeight(format));
            int w = tex.width, h = tex.height, mips = Math.Max(1, tex.mipmapCount);
            long sum = 0;
            for (int i = 0; i < mips; i++)
            {
                sum += (long)((w + bw - 1) / bw) * ((h + bh - 1) / bh) * blockSize;
                w = Math.Max(1, w / 2);
                h = Math.Max(1, h / 2);
            }
            if (tex is Cubemap) sum *= 6;
            else if (tex is Texture2DArray arr) sum *= arr.depth;
            else if (tex is Texture3D t3) sum *= t3.depth;
            return sum;
        }

        // PhysBone 影响的骨骼：Root Transform（没填就是组件自己的物体）下面的所有骨骼，去掉 Ignore Transforms 及其子骨骼；
        // Endpoint Position 不为 0 时每条链末端多一根虚拟骨骼
        internal static int PhysBoneTransforms(Component pb)
        {
            var root = Field(pb, "rootTransform") as Transform;
            if (root == null) root = pb.transform;
            var ignore = new HashSet<Transform>();
            if (Field(pb, "ignoreTransforms") is IEnumerable list)
                foreach (var o in list) if (o is Transform t && t != null) ignore.Add(t);
            bool endpoint = Field(pb, "endpointPosition") is Vector3 ep && ep != Vector3.zero;
            int count = 0;
            void Walk(Transform t)
            {
                if (ignore.Contains(t)) return;
                count++;
                int kids = 0;
                foreach (Transform child in t) if (!ignore.Contains(child)) { kids++; Walk(child); }
                if (kids == 0 && endpoint) count++;
            }
            Walk(root);
            return count;
        }

        internal static object Field(object o, string name)
        {
            for (var t = o.GetType(); t != null; t = t.BaseType)
            {
                var f = t.GetField(name, BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Instance);
                if (f != null) return f.GetValue(o);
            }
            return null;
        }

        internal static int CountList(object o)
        {
            int n = 0;
            if (o is IEnumerable list) foreach (var x in list) if (x is UnityEngine.Object u && u != null) n++;
            return n;
        }
    }
}
