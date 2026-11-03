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
    //   list    {target?}                 模型、脸部网格和形态键（vrc.* 和口型用的不列）
    //   set     {target?, weights}        weights = {形态键名: 0～100}，记 Undo，Ctrl+Z 能撤销
    //   capture {target?, angle?, size?}  angle = front | three_quarter | side；返回 JPEG 的 data URL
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
                    case "list": return List(avatar, face);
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

        static object List(GameObject avatar, SkinnedMeshRenderer face)
        {
            var driven = Driven(avatar);
            var mesh = face.sharedMesh;
            var shapes = new List<object>();
            for (int i = 0; i < mesh.blendShapeCount && shapes.Count < 500; i++)
            {
                string name = mesh.GetBlendShapeName(i);
                if (Allowed(name, driven)) shapes.Add(new { name, weight = Mathf.Round(face.GetBlendShapeWeight(i) * 10) / 10 });
            }
            return new SuccessResponse($"「{avatar.name}」的脸部网格 {face.name} 有 {shapes.Count} 个可调的形态键", new
            {
                avatar = avatar.name,
                mesh = PathOf(face.transform),
                blendShapes = shapes,
            });
        }

        static object Set(GameObject avatar, SkinnedMeshRenderer face, JObject weights)
        {
            if (weights == null || !weights.HasValues) return new ErrorResponse("weights 要写成 {形态键名: 0～100}");
            var driven = Driven(avatar);
            var mesh = face.sharedMesh;
            Undo.RecordObject(face, "AI 捏脸");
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
                face.SetBlendShapeWeight(index, Mathf.Clamp(pair.Value.Value<float>(), 0f, 100f));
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
                return new SuccessResponse("拍好了", new { image = "data:image/jpeg;base64," + Convert.ToBase64String(jpg), angle });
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
