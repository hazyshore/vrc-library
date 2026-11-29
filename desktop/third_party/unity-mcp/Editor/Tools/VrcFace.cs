using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using MCPForUnity.Editor.Helpers;
using Newtonsoft.Json.Linq;
using UnityEditor;
using UnityEngine;

namespace MCPForUnity.Editor.Tools
{
    // VRC 素材库加的「AI 捏脸」工具：找场景里模型的脸部网格，读写捏脸用的形态键，从正面拍一张脸。
    //   list    {target?, query?, offset?, limit?, names_only?}  全网格计数，按可调键名搜索 / 分页；详情含权重和形变提示
    //   set     {target?, weights}        weights = {形态键名: 0～100}，记 Undo，Ctrl+Z 能撤销
    //   capture {target?, angle?, size?}  angle = front | three_quarter | side；返回 JPEG 的 data URL，和眼睛在图里的高度 eyeY（从上往下 0～1）
    // 不依赖 VRChat SDK：Avatar Descriptor 用反射读，没有 SDK 时按 Humanoid Animator 找模型。
    [McpForUnityTool("vrc_face")]
    public static class VrcFace
    {
        const string DescriptorType = "VRC.SDK3.Avatars.Components.VRCAvatarDescriptor";

        public static object HandleCommand(JObject @params)
        {
            var p = new ToolParams(@params ?? new JObject());
            string action = (p.Get("action", "list") ?? "list").ToLowerInvariant();
            try
            {
                var avatar = FindAvatar(p.Get("target"), out string error);
                if (avatar == null) return new ErrorResponse(error);
                var face = FaceMesh(avatar);
                if (face == null || face.sharedMesh == null || face.sharedMesh.blendShapeCount == 0)
                    return new ErrorResponse($"在「{avatar.name}」上没找到带形态键的脸部网格");
                switch (action)
                {
                    case "list": return List(avatar, face, p);
                    case "set": return Set(avatar, face, @params?["weights"] as JObject);
                    case "capture": return Capture(avatar, p.Get("angle", "front"), p.GetInt("size", 768) ?? 768);
                    default: return new ErrorResponse("action 只能是 list、set 或 capture");
                }
            }
            catch (Exception ex)
            {
                McpLog.Error($"[VrcFace] {ex}");
                return new ErrorResponse("AI 捏脸出错：" + ex.Message);
            }
        }

        // ---------- 找模型 ----------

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

        static object Field(Component c, string name) =>
            c?.GetType().GetField(name, BindingFlags.Public | BindingFlags.Instance)?.GetValue(c);

        static Component Descriptor(GameObject avatar)
        {
            var type = FindType(DescriptorType);
            return type == null ? null : avatar.GetComponent(type);
        }

        // 脸：Descriptor 里设的口型网格；没有就找叫 Body / Face 的，再不行取形态键最多的
        static SkinnedMeshRenderer FaceMesh(GameObject avatar)
        {
            if (Field(Descriptor(avatar), "VisemeSkinnedMesh") is SkinnedMeshRenderer viseme && viseme != null) return viseme;
            var all = avatar.GetComponentsInChildren<SkinnedMeshRenderer>(true).Where(s => s.sharedMesh != null && s.sharedMesh.blendShapeCount > 0).ToList();
            return all.FirstOrDefault(s => s.name.Equals("Body", StringComparison.OrdinalIgnoreCase) || s.name.Equals("Face", StringComparison.OrdinalIgnoreCase))
                   ?? all.OrderByDescending(s => s.sharedMesh.blendShapeCount).FirstOrDefault();
        }

        // 口型、眨眼这些由 VRChat 驱动，不给 AI 动
        static HashSet<string> Driven(GameObject avatar)
        {
            var set = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            if (Field(Descriptor(avatar), "VisemeBlendShapes") is string[] visemes)
                foreach (var v in visemes) if (!string.IsNullOrEmpty(v)) set.Add(v);
            return set;
        }

        static bool Allowed(string name, HashSet<string> driven) =>
            !name.StartsWith("vrc.", StringComparison.OrdinalIgnoreCase) && !driven.Contains(name);

        static string PathOf(Transform t) => t.parent == null ? t.name : PathOf(t.parent) + "/" + t.name;

        // ---------- 读 / 写 ----------

        static object List(GameObject avatar, SkinnedMeshRenderer face, ToolParams p)
        {
            var driven = Driven(avatar);
            var mesh = face.sharedMesh;
            // 工作台和撤销快照只需要完整的原始权重；AI 查询按匹配顺序分页。
            bool snapshot = p.GetBool("all_weights");
            bool namesOnly = !snapshot && p.GetBool("names_only");
            string query = snapshot ? "" : p.Get("query", "") ?? "";
            int offset = snapshot ? 0 : Math.Max(0, p.GetInt("offset", 0) ?? 0);
            int limit = snapshot ? mesh.blendShapeCount : Mathf.Clamp(p.GetInt("limit", 100) ?? 100, 1, 200);
            int adjustable = 0, matched = 0;
            var page = new List<int>();
            for (int i = 0; i < mesh.blendShapeCount; i++)
            {
                string name = mesh.GetBlendShapeName(i);
                if (!Allowed(name, driven)) continue;
                adjustable++;
                if (name.IndexOf(query, StringComparison.OrdinalIgnoreCase) < 0) continue;
                if (matched++ >= offset && page.Count < limit) page.Add(i);
            }
            var hints = !snapshot && !namesOnly && page.Count > 0 ? ShapeHints(avatar, face, driven) : null;
            var shapes = new List<object>();
            foreach (int i in page)
            {
                string name = mesh.GetBlendShapeName(i);
                if (namesOnly) shapes.Add(name);
                else if (snapshot) shapes.Add(new { name, weight = face.GetBlendShapeWeight(i) });
                else shapes.Add(new { name, weight = face.GetBlendShapeWeight(i), hint = hints.TryGetValue(i, out var h) ? h : "" });
            }
            bool hasMore = offset < matched - page.Count;
            return new SuccessResponse($"网格共 {mesh.blendShapeCount} 个形态键，其中可调 {adjustable} 个；名称匹配 {matched} 个，本页 {page.Count} 个。" +
                (hasMore ? "还有下一页，继续用 nextOffset 读取。" : ""), new
            {
                avatar = avatar.name,
                mesh = PathOf(face.transform),
                total = mesh.blendShapeCount, adjustable, excluded = mesh.blendShapeCount - adjustable,
                filter = "可调列表排除 vrc.* 和 Descriptor 指定的 Viseme；名称搜索只匹配键名。",
                query, matched, offset, returned = page.Count, hasMore, nextOffset = hasMore ? (int?)(offset + page.Count) : null,
                blendShapes = shapes,
            });
        }

        // ---------- 形态键动的是哪里 ----------
        // 形态键名常是日文或缩写，AI 看不懂。这里读每个键拉满时各顶点的位移，换到模型的坐标（上 = 头顶方向，前 = 脸朝向，
        // 角色自己的右 = +x），左右对折（x 改成离中线的距离，往外为正），再把位移拆成「整体平移」和「相对中心往外 / 往里」两部分：
        // 平移占大头就说往上 / 往下 / 往外 / 往里 / 往前凸 / 往后凹，否则说变大 / 变小。部位按中心的高度分段：
        // 有眼睛骨骼时以眼睛的高度为准，没有时按脸的范围（所有脸部键动到的顶点）估。写成「眼 · 两侧 · 变大 · 中」这样一句。
        // 只是粗略的判断，拿不准时让 AI 小幅设一下拍照看。
        // 脸的范围（模型坐标），list 时算好记下，capture 时用来算脸在截图里的位置
        static readonly Dictionary<int, Bounds> FaceBoxCache = new Dictionary<int, Bounds>();

        struct ShapeStat { public bool moved; public Vector3 center, move, min, max; public float expand, trans, reach; public bool left, right; }

        static Dictionary<int, string> ShapeHints(GameObject avatar, SkinnedMeshRenderer face, HashSet<string> driven)
        {
            var hints = new Dictionary<int, string>();
            var mesh = face.sharedMesh;
            int n = mesh.vertexCount;
            if (n == 0 || n > 400000) return hints;
            var toAvatar = avatar.transform.worldToLocalMatrix * face.transform.localToWorldMatrix;
            var verts = mesh.vertices;
            var pos = new Vector3[n];
            for (int v = 0; v < n; v++) pos[v] = toAvatar.MultiplyPoint3x4(verts[v]);
            var dv = new Vector3[n];
            var dn = new Vector3[n];
            var dt = new Vector3[n];
            var d = new Vector3[n];

            float neckY = float.NegativeInfinity, midX = 0, eyeY = float.NaN;
            var animator = avatar.GetComponent<Animator>();
            if (animator != null && animator.isHuman)
            {
                var neck = animator.GetBoneTransform(HumanBodyBones.Neck) ?? animator.GetBoneTransform(HumanBodyBones.Head);
                if (neck != null) { var np = avatar.transform.InverseTransformPoint(neck.position); neckY = np.y; midX = np.x; }
                var l = animator.GetBoneTransform(HumanBodyBones.LeftEye);
                var r = animator.GetBoneTransform(HumanBodyBones.RightEye);
                if (l != null || r != null)
                    eyeY = avatar.transform.InverseTransformPoint(l != null && r != null ? (l.position + r.position) * 0.5f : (l ?? r).position).y;
            }

            var stats = new Dictionary<int, ShapeStat>();
            for (int i = 0; i < mesh.blendShapeCount; i++)
            {
                if (!Allowed(mesh.GetBlendShapeName(i), driven)) continue;
                int frames = mesh.GetBlendShapeFrameCount(i);
                if (frames == 0) continue;
                mesh.GetBlendShapeFrameVertices(i, frames - 1, dv, dn, dt);
                float maxMag = 0;
                for (int v = 0; v < n; v++) { d[v] = toAvatar.MultiplyVector(dv[v]); maxMag = Mathf.Max(maxMag, d[v].sqrMagnitude); }
                maxMag = Mathf.Sqrt(maxMag);
                var s = new ShapeStat { min = Vector3.positiveInfinity, max = Vector3.negativeInfinity };
                if (maxMag < 1e-6f) { stats[i] = s; continue; }
                float cut = maxMag * 0.15f, wsum = 0, msum = 0;
                Vector3 center = Vector3.zero, fcenter = Vector3.zero, move = Vector3.zero;
                for (int v = 0; v < n; v++)
                {
                    float m = d[v].magnitude;
                    if (m < cut) continue;
                    float side = pos[v].x - midX, sign = side > 0.002f ? 1 : side < -0.002f ? -1 : 0;
                    var fp = new Vector3(Mathf.Abs(side), pos[v].y, pos[v].z);       // 对折后的位置
                    var fd = new Vector3(d[v].x * sign, d[v].y, d[v].z);             // 对折后的位移：x 往外为正
                    center += pos[v] * m; fcenter += fp * m; move += fd * m; wsum += m; msum += m * m;
                    s.min = Vector3.Min(s.min, pos[v]); s.max = Vector3.Max(s.max, pos[v]);
                    if (sign < 0) s.left = true; else if (sign > 0) s.right = true;
                }
                center /= wsum; fcenter /= wsum; move /= wsum;
                float avg = msum / wsum;                                              // 动的顶点平均挪了多远
                float expand = 0;
                for (int v = 0; v < n; v++)
                {
                    float m = d[v].magnitude;
                    if (m < cut) continue;
                    float side = pos[v].x - midX, sign = side > 0.002f ? 1 : side < -0.002f ? -1 : 0;
                    var fp = new Vector3(Mathf.Abs(side), pos[v].y, 0) - new Vector3(fcenter.x, fcenter.y, 0);
                    var rest = new Vector3(d[v].x * sign, d[v].y, 0) - new Vector3(move.x, move.y, 0); // 去掉整体平移后剩下的
                    if (fp.sqrMagnitude > 1e-10f) expand += Vector3.Dot(rest, fp.normalized) * m;
                }
                s.moved = true; s.center = center; s.move = move; s.reach = maxMag;
                s.expand = expand / wsum / Mathf.Max(1e-6f, avg); s.trans = move.magnitude / Mathf.Max(1e-6f, avg);
                stats[i] = s;
            }

            // 脸的范围：中心在脖子以上的键动到的顶点
            var fmin = Vector3.positiveInfinity; var fmax = Vector3.negativeInfinity;
            foreach (var s in stats.Values)
                if (s.moved && s.center.y > neckY) { fmin = Vector3.Min(fmin, s.min); fmax = Vector3.Max(fmax, s.max); }
            float fh = fmax.y - fmin.y, fw = fmax.x - fmin.x;
            bool haveFace = fh > 1e-4f && fw > 1e-4f;
            if (haveFace && (float.IsNaN(eyeY) || eyeY < fmin.y || eyeY > fmax.y)) eyeY = fmin.y + fh * 0.6f; // 没有眼睛骨骼：按脸的六成高估
            if (haveFace) { var fb = new Bounds(); fb.SetMinMax(fmin, fmax); FaceBoxCache[face.sharedMesh.GetInstanceID()] = fb; }

            foreach (var pair in stats)
            {
                var s = pair.Value;
                if (!s.moved) { hints[pair.Key] = "不动（空的形态键）"; continue; }
                if (s.center.y <= neckY || !haveFace) { hints[pair.Key] = haveFace ? "身体（不是脸）" : ""; continue; }
                float e = (s.center.y - eyeY) / fh;                  // 相对眼睛的高度：正 = 眼睛以上
                float spanY = (s.max.y - s.min.y) / fh, spanX = (s.max.x - s.min.x) / fw;
                float side = Mathf.Abs(s.center.x - midX) / (fw * 0.5f);
                string part;
                if (spanY > 0.55f && spanX > 0.5f) part = "整张脸 / 脸型";
                else if (side > 0.75f && e > -0.3f && e < 0.25f) part = "耳";
                else if (e > 0.12f) part = "眉 / 额头";
                else if (e > -0.14f) part = side > 0.6f ? "眼角 / 太阳穴" : "眼"; // 下睫毛、下眼皮也算眼
                else if (e > -0.22f) part = side > 0.35f ? "脸颊" : "鼻";
                else if (e > -0.42f) part = side > 0.5f ? "脸颊下部 / 腮" : "嘴";
                else part = side > 0.45f ? "下颌" : "下巴";
                string where = s.left && s.right ? "两侧" : s.right ? "角色右侧" : s.left ? "角色左侧" : "中间";
                if (!(s.left && s.right) && side < 0.12f) where = "中间";
                string how;
                if (s.trans > 0.55f) // 整体平移为主：看平移的方向（x 已经对折，正 = 往外）
                {
                    var m = s.move; float ax = Mathf.Abs(m.x), ay = Mathf.Abs(m.y), az = Mathf.Abs(m.z);
                    if (ay >= ax && ay >= az) how = m.y > 0 ? "往上" : "往下";
                    else if (az >= ax) how = m.z > 0 ? "往前凸" : "往后凹";
                    else how = where == "中间" ? (m.x > 0 ? "往角色右" : "往角色左") : m.x > 0 ? "往外" : "往里";
                }
                else if (s.expand > 0.3f) how = "变大 / 张开";
                else if (s.expand < -0.3f) how = "变小 / 收拢";
                else how = "变形";
                float rel = s.reach / fh;
                string amount = rel > 0.08f ? "大" : rel > 0.025f ? "中" : "小";
                hints[pair.Key] = $"{part} · {where} · {how} · {amount}";
            }
            // 模型的动画（Avatar Descriptor 里各层的 Animator Controller）在用的形态键：多半是表情，游戏里由动画控制
            var animated = AnimatedShapes(avatar, face);
            foreach (var i in hints.Keys.ToList())
                if (animated.Contains(mesh.GetBlendShapeName(i))) hints[i] = "动画里有（游戏里可能被表情 / 面部追踪覆盖） · " + hints[i];
            return hints;
        }

        static HashSet<string> AnimatedShapes(GameObject avatar, SkinnedMeshRenderer face)
        {
            var names = new HashSet<string>();
            var controllers = new List<RuntimeAnimatorController>();
            var descriptor = Descriptor(avatar);
            foreach (var field in new[] { "baseAnimationLayers", "specialAnimationLayers" })
                if (Field(descriptor, field) is Array layers)
                    foreach (var layer in layers)
                        if (layer?.GetType().GetField("animatorController")?.GetValue(layer) is RuntimeAnimatorController c && c != null) controllers.Add(c);
            string path = AnimationUtility.CalculateTransformPath(face.transform, avatar.transform);
            foreach (var c in controllers)
                foreach (var clip in c.animationClips)
                {
                    if (clip == null) continue;
                    foreach (var b in AnimationUtility.GetCurveBindings(clip))
                        if (b.type == typeof(SkinnedMeshRenderer) && b.path == path && b.propertyName.StartsWith("blendShape.", StringComparison.Ordinal))
                            names.Add(b.propertyName.Substring("blendShape.".Length));
                }
            return names;
        }

        static object Set(GameObject avatar, SkinnedMeshRenderer face, JObject weights)
        {
            if (weights == null || !weights.HasValues) return new ErrorResponse("weights 要写成 {形态键名: 0～100}");
            var driven = Driven(avatar);
            var mesh = face.sharedMesh;
            int applied = 0;
            var unknown = new List<string>();
            foreach (var pair in weights)
            {
                int index = mesh.GetBlendShapeIndex(pair.Key);
                if (index < 0 || !Allowed(pair.Key, driven) || pair.Value.Type != JTokenType.Float && pair.Value.Type != JTokenType.Integer)
                {
                    unknown.Add(pair.Key);
                    continue;
                }
                float weight = Mathf.Clamp(pair.Value.Value<float>(), 0f, 100f);
                if (face.GetBlendShapeWeight(index) == weight) continue;
                if (applied == 0) Undo.RecordObject(face, "AI 捏脸");
                face.SetBlendShapeWeight(index, weight);
                applied++;
            }
            if (applied > 0)
            {
                PrefabUtility.RecordPrefabInstancePropertyModifications(face);
                EditorUtility.SetDirty(face);
                SceneView.RepaintAll();
            }
            return new SuccessResponse($"调了 {applied} 个形态键" + (unknown.Count > 0 ? $"，{unknown.Count} 个没有或不能改" : ""), new { applied, unknown });
        }

        // ---------- 拍脸 ----------

        static object Capture(GameObject avatar, string angle, int size)
        {
            size = Mathf.Clamp(size, 256, 1024);
            var root = avatar.transform;
            Transform head = null;
            var animator = avatar.GetComponent<Animator>();
            if (animator != null && animator.isHuman) head = animator.GetBoneTransform(HumanBodyBones.Head);
            if (head == null) head = avatar.GetComponentsInChildren<Transform>(true).FirstOrDefault(t => t.name.Equals("Head", StringComparison.OrdinalIgnoreCase));
            if (head == null) return new ErrorResponse("找不到头部骨骼，拍不了脸");

            float height = Mathf.Max(0.3f, head.position.y - root.position.y);
            Vector3 center = head.position + Vector3.up * height * 0.06f;
            float frame = height * 0.3f; // 画面高度：大约一个头加一点头发
            const float fov = 20f;
            float distance = frame * 0.5f / Mathf.Tan(fov * 0.5f * Mathf.Deg2Rad);
            float turn = angle == "side" ? 90f : angle == "three_quarter" ? 35f : 0f;
            Vector3 forward = Quaternion.AngleAxis(turn, Vector3.up) * Vector3.ProjectOnPlane(root.forward, Vector3.up).normalized;

            var holder = new GameObject("VrcFaceCapture") { hideFlags = HideFlags.HideAndDontSave };
            var rt = new RenderTexture(size, size, 24, RenderTextureFormat.ARGB32, RenderTextureReadWrite.sRGB) { antiAliasing = 4 };
            var tex = new Texture2D(size, size, TextureFormat.RGB24, false);
            var previous = RenderTexture.active;
            try
            {
                var cam = holder.AddComponent<Camera>();
                cam.transform.position = center + forward * distance;
                cam.transform.LookAt(center);
                cam.fieldOfView = fov;
                cam.nearClipPlane = 0.01f;
                cam.farClipPlane = distance * 4;
                cam.clearFlags = CameraClearFlags.SolidColor;
                cam.backgroundColor = new Color(0.55f, 0.55f, 0.58f);
                cam.targetTexture = rt;
                var lightObject = new GameObject("VrcFaceCaptureLight") { hideFlags = HideFlags.HideAndDontSave };
                lightObject.transform.SetParent(holder.transform);
                lightObject.transform.rotation = Quaternion.LookRotation(-forward + Vector3.down * 0.3f);
                var light = lightObject.AddComponent<Light>();
                light.type = LightType.Directional;
                light.intensity = 0.9f;
                cam.Render();
                RenderTexture.active = rt;
                tex.ReadPixels(new Rect(0, 0, size, size), 0, 0);
                tex.Apply();
                var jpg = tex.EncodeToJPG(88);
                // 眼睛在图里的高度：拼对比图时画一条线（没有眼睛骨骼时不给）
                float eyeY = 0;
                if (animator != null && animator.isHuman)
                {
                    var l = animator.GetBoneTransform(HumanBodyBones.LeftEye);
                    var r = animator.GetBoneTransform(HumanBodyBones.RightEye);
                    if (l != null || r != null)
                    {
                        var eye = l != null && r != null ? (l.position + r.position) * 0.5f : (l ?? r).position;
                        var vp = cam.WorldToViewportPoint(eye);
                        if (vp.z > 0 && vp.y > 0 && vp.y < 1) eyeY = Mathf.Round((1 - vp.y) * 1000) / 1000;
                    }
                }
                // 脸在截图里的范围 [x, y, w, h]（从左上角算，0～1）：拼对比图时把截图也裁到脸，和参考图的脸对齐
                float[] faceBox = null;
                var face = FaceMesh(avatar);
                if (face != null && face.sharedMesh != null)
                {
                    if (!FaceBoxCache.ContainsKey(face.sharedMesh.GetInstanceID())) ShapeHints(avatar, face, Driven(avatar));
                    if (FaceBoxCache.TryGetValue(face.sharedMesh.GetInstanceID(), out var fb))
                    {
                        float x0 = 1, y0 = 1, x1 = 0, y1 = 0;
                        for (int k = 0; k < 8; k++)
                        {
                            var corner = new Vector3((k & 1) == 0 ? fb.min.x : fb.max.x, (k & 2) == 0 ? fb.min.y : fb.max.y, (k & 4) == 0 ? fb.min.z : fb.max.z);
                            var vp = cam.WorldToViewportPoint(avatar.transform.TransformPoint(corner));
                            x0 = Mathf.Min(x0, vp.x); x1 = Mathf.Max(x1, vp.x); y0 = Mathf.Min(y0, 1 - vp.y); y1 = Mathf.Max(y1, 1 - vp.y);
                        }
                        x0 = Mathf.Clamp01(x0); y0 = Mathf.Clamp01(y0); x1 = Mathf.Clamp01(x1); y1 = Mathf.Clamp01(y1);
                        if (x1 - x0 > 0.1f && y1 - y0 > 0.1f)
                            faceBox = new[] { x0, y0, x1 - x0, y1 - y0 }.Select(f => Mathf.Round(f * 1000) / 1000).ToArray();
                    }
                }
                return new SuccessResponse("拍好了", new { image = "data:image/jpeg;base64," + Convert.ToBase64String(jpg), angle, eyeY, faceBox });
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
    }
}
