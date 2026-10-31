using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] public sealed class WorkspaceIconRow
    {
        public bool enabled = true;
        public List<string> icons = new List<string>();
        public WorkspaceIconRow() { }
        public WorkspaceIconRow(params string[] values) { icons.AddRange(values); }
    }

    [Serializable] public sealed class WorkspacePaletteDefinition
    {
        public int schemaVersion;
        public bool colorsEnabled = true, gradients = true;
        public bool hierarchy;
        public float saturation = 1, brightness = 1;
        public List<Color> colors = new List<Color>();
        public List<WorkspaceIconRow> rows = new List<WorkspaceIconRow>();
        public Color ColorAt(int index)
        {
            if (index <= 0 || index > colors.Count) return Color.clear;
            if (hierarchy && index == 1) { var grey = colors[0]; grey.a = 1; return grey; }
            var color = Color.LerpUnclamped(new Color(.2f,.2f,.2f), colors[index - 1], brightness);
            Color.RGBToHSV(color, out var h, out var s, out var v);
            color = Color.HSVToRGB(h, Mathf.Clamp01(s * saturation), v); color.a = 1;
            return color;
        }
        internal static WorkspacePaletteDefinition Defaults(bool hierarchy)
        {
            var p = new WorkspacePaletteDefinition { hierarchy = hierarchy, schemaVersion = 1 };
            if (hierarchy) p.colors.Add(EditorGUIUtility.isProSkin ? new Color(.16f,.16f,.16f) : new Color(.9f,.9f,.9f));
            int count = hierarchy ? 8 : 10;
            for (int i = 0; i < count; i++)
            {
                float hue = i / (float)count;
                if (!hierarchy)
                {
                    float[] offsets = { .01f,-.02f,-.015f,-.01f,.02f,.01f,0,0,-.01f,0 };
                    hue += offsets[i];
                }
                Color c = Hsl(hue, EditorGUIUtility.isProSkin ? (hierarchy ? .45f : .61f) : (hierarchy ? .62f : .99f), EditorGUIUtility.isProSkin ? (hierarchy ? .35f : .57f) : (hierarchy ? .8f : .75f));
                if (EditorGUIUtility.isProSkin)
                {
                    float[] factors = hierarchy ? new[] { 1.2f,1.1f,1f,1f,1f,1.35f,1.3f,1.05f } : new[] { 1.16f,1.17f,1.03f,1f,1f,1f,1.2f,1.55f,1.2f,1.08f };
                    c *= factors[i];
                }
                else if (!hierarchy && i < 2) c *= i == 0 ? 1.1f : 1.05f;
                c.a = 1; p.colors.Add(c);
            }
            if (hierarchy)
            {
                p.rows.Add(new WorkspaceIconRow("Folder Icon", "Canvas Icon", "AvatarMask On Icon", "cs Script Icon", "StandaloneInputModule Icon", "EventSystem Icon", "Terrain Icon", "ScriptableObject Icon"));
                p.rows.Add(new WorkspaceIconRow("Camera Icon", "ParticleSystem Icon", "TrailRenderer Icon", "Material Icon", "ReflectionProbe Icon"));
                p.rows.Add(new WorkspaceIconRow("Light Icon", "DirectionalLight Icon", "LightmapParameters Icon", "LightProbes Icon"));
                p.rows.Add(new WorkspaceIconRow("Rigidbody Icon", "BoxCollider Icon", "SphereCollider Icon", "CapsuleCollider Icon", "WheelCollider Icon", "MeshCollider Icon"));
                p.rows.Add(new WorkspaceIconRow("AudioSource Icon", "AudioClip Icon", "AudioListener Icon", "AudioEchoFilter Icon", "AudioReverbZone Icon"));
                p.rows.Add(new WorkspaceIconRow("PreMatCube", "PreMatSphere", "PreMatCylinder", "PreMatQuad", "Favorite", "Settings Icon"));
            }
            else
            {
                p.rows.Add(new WorkspaceIconRow("SceneAsset Icon", "Prefab Icon", "PrefabModel Icon", "Material Icon", "Texture Icon", "Mesh Icon", "cs Script Icon", "Shader Icon", "ComputeShader Icon", "ScriptableObject Icon"));
                p.rows.Add(new WorkspaceIconRow("Light Icon", "LightProbes Icon", "LightmapParameters Icon", "LightingDataAsset Icon", "Cubemap Icon"));
                p.rows.Add(new WorkspaceIconRow("PhysicMaterial Icon", "BoxCollider Icon", "TerrainCollider Icon", "MeshCollider Icon", "WheelCollider Icon", "Rigidbody Icon"));
                p.rows.Add(new WorkspaceIconRow("AudioClip Icon", "AudioMixerController Icon", "AudioMixerGroup Icon", "AudioEchoFilter Icon", "AudioSource Icon"));
                p.rows.Add(new WorkspaceIconRow("TextAsset Icon", "AssemblyDefinitionAsset Icon", "TerrainData Icon", "Terrain Icon", "AnimatorController Icon", "AnimationClip Icon", "Font Icon", "RawImage Icon", "Settings Icon"));
            }
            return p;
        }
        static Color Hsl(float hue, float saturation, float lightness)
        {
            hue = Mathf.Repeat(hue, 1);
            var c = Color.HSVToRGB(hue, 1, 1);
            float chroma = (1 - Mathf.Abs(2 * lightness - 1)) * saturation, offset = lightness - chroma * .5f;
            return new Color(c.r * chroma + offset, c.g * chroma + offset, c.b * chroma + offset, 1);
        }
    }

    public sealed class WorkspacePaletteAsset : ScriptableObject
    {
        public WorkspacePaletteDefinition palette;
    }

    [Serializable] internal sealed class WorkspaceFeatureOptions
    {
        public bool navigation = true, twoLineNames, automaticIcons = true, lines = true, zebra = true;
        public bool minimap = true, backgrounds = true, minimal, activation = true, sceneSelector = true, foldersFirst;
        public bool expand = true, isolate = true, collapse = true, active = true, focus = true, delete = true, defaultParent = true;
        public bool animate = true;
        public bool problems = true, meshStats = true, folderSize = true, sources = true;
        public bool oneColumnHistory, forceCompact, forceNoCompact;
    }

    // 目录仅保存名称；绘制走 Unity 的主题 / DPI 加载路径，不能被目录里的低清贴图覆盖。
    internal static class WorkspaceIcons
    {
        static readonly Dictionary<string, Texture> cache = new Dictionary<string, Texture>();
        static readonly MethodInfo loadIcon = typeof(EditorGUIUtility).GetMethod("LoadIcon",BindingFlags.Static|BindingFlags.Public|BindingFlags.NonPublic,null,new[] { typeof(string) },null);
        static string[] catalog;
        static WorkspaceIcons() { EditorApplication.projectChanged += () => cache.Clear(); }
        internal static Texture Get(string key)
        {
            if (string.IsNullOrEmpty(key)) return null;
            string cacheKey = key+"|"+EditorGUIUtility.isProSkin+"|"+EditorGUIUtility.pixelsPerPoint.ToString("R",System.Globalization.CultureInfo.InvariantCulture);
            if (cache.TryGetValue(cacheKey, out var t) && t) return t;
            if (key.StartsWith("Assets/",StringComparison.Ordinal) || key.StartsWith("Packages/",StringComparison.Ordinal)) t = AssetDatabase.LoadAssetAtPath<Texture2D>(key);
            else if (key.Length == 32) t = AssetDatabase.LoadAssetAtPath<Texture2D>(AssetDatabase.GUIDToAssetPath(key));
            else
            {
                t = loadIcon?.Invoke(null,new object[] { key }) as Texture;
                if (!t) t = EditorGUIUtility.FindTexture(key);
            }
            if (t) cache[cacheKey] = t;
            return t;
        }
        internal static IEnumerable<string> Available
        {
            get
            {
                if (catalog != null) return catalog;
                var names = new HashSet<string>(Resources.FindObjectsOfTypeAll<Texture2D>().Where(t => t && !string.IsNullOrEmpty(t.name) && string.IsNullOrEmpty(AssetDatabase.GetAssetPath(t))).Select(t => t.name));
                var bundle = typeof(EditorGUIUtility).GetMethod("GetEditorAssetBundle",BindingFlags.Static | BindingFlags.NonPublic)?.Invoke(null,null) as AssetBundle;
                if (bundle)
                    foreach (var path in bundle.GetAllAssetNames().Where(p => p.StartsWith("icons/",StringComparison.Ordinal)))
                    {
                        var texture = bundle.LoadAsset<Texture2D>(path);
                        if (!texture || texture.name.StartsWith("d_",StringComparison.OrdinalIgnoreCase) || texture.name.Contains("@")) continue;
                        names.Add(texture.name);
                    }
                return catalog = names.OrderBy(n => n,StringComparer.OrdinalIgnoreCase).ToArray();
            }
        }
        internal static void Draw(Rect rect, string key, Color color)
        {
            var t = Get(key); if (!t || Event.current.type != EventType.Repaint) return;
            float scale = EditorGUIUtility.pixelsPerPoint;
            rect = Rect.MinMaxRect(Mathf.Round(rect.xMin*scale)/scale,Mathf.Round(rect.yMin*scale)/scale,Mathf.Round(rect.xMax*scale)/scale,Mathf.Round(rect.yMax*scale)/scale);
            var old = GUI.color; GUI.color = color; GUI.DrawTexture(rect, t, ScaleMode.ScaleToFit); GUI.color = old;
        }
    }
}
