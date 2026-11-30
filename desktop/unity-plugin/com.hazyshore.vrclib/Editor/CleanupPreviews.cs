// 工程瘦身的缩略图：Unity 窗口和桌面版共用，256px PNG 缓存在工程的 Library/VrcLibrary/previews/<guid>.png。
//   - png / jpg 贴图直接读源文件、在 CPU 上缩小：不加载 Unity 资源（几十上百 MB 的法线贴图不会把编辑器内存撑满），也不需要显卡。
//   - 其它（材质、模型、预制体、tga / psd 等）用 Unity 的资源预览（AssetPreview，异步生成）；等不到就用图标。
//   - 缓存比源文件旧就重新生成。
// 桌面版要缩略图时写 Library/VrcLibrary/preview-request.json（{guids}），和扫描 / 回收的 request.json 分开，不会互相覆盖。
using System;
using System.Collections.Generic;
using System.IO;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class PreviewRequest { public List<string> guids = new List<string>(); }

    [InitializeOnLoad]
    internal static class CleanupPreviews
    {
        const int Size = 256;
        const double WorkInterval = 0.075;
        const double WaitPreview = 2;
        const int DesktopViewer = 0;

        sealed class PendingPreview
        {
            internal string guid, path;
            internal UnityEngine.Object asset;
            internal double started;
        }

        static readonly Dictionary<int, HashSet<string>> visible = new Dictionary<int, HashSet<string>>();
        static readonly HashSet<string> needed = new HashSet<string>();
        static readonly HashSet<string> processed = new HashSet<string>();
        static readonly Queue<string> queue = new Queue<string>();
        static PendingPreview pending;
        static double nextPoll, nextWork;
        internal static event Action<string> Ready; // 生成好一张（guid），窗口用来换图

        static string Dir => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "previews"));
        static string RequestPath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "preview-request.json"));
        internal static string FileOf(string guid) => Path.Combine(Dir, guid + ".png");

        static CleanupPreviews()
        {
            EditorApplication.update += Tick;
        }

        // 有没有新的缓存（不比源文件旧）
        internal static bool Fresh(string guid)
        {
            var path = AssetDatabase.GUIDToAssetPath(guid);
            var cache = FileOf(guid);
            if (string.IsNullOrEmpty(path) || !File.Exists(cache)) return false;
            try
            {
                var source = Path.GetFullPath(path);
                var t = File.GetLastWriteTimeUtc(cache);
                return !File.Exists(source) || t >= File.GetLastWriteTimeUtc(source) && t >= File.GetLastWriteTimeUtc(source + ".meta");
            }
            catch { return false; }
        }

        internal static void SetVisible(int viewer, HashSet<string> guids)
        {
            if (guids == null || guids.Count == 0)
            {
                if (!visible.Remove(viewer)) return;
            }
            else
            {
                if (visible.TryGetValue(viewer, out var previous) && previous.SetEquals(guids)) return;
                visible[viewer] = guids;
            }

            needed.Clear();
            foreach (var group in visible.Values) needed.UnionWith(group);
            if (pending != null && !needed.Contains(pending.guid)) pending = null;
            processed.IntersectWith(needed);
            queue.Clear();
            foreach (var guid in needed)
                if (!processed.Contains(guid) && pending?.guid != guid) queue.Enqueue(guid);
        }

        static void Tick()
        {
            var now = EditorApplication.timeSinceStartup;
            if (now >= nextPoll)
            {
                nextPoll = now + 0.25;
                if (File.Exists(RequestPath))
                {
                    try
                    {
                        string json = File.ReadAllText(RequestPath);
                        File.Delete(RequestPath);
                        var request = JsonUtility.FromJson<PreviewRequest>(json);
                        if (request?.guids != null) SetVisible(DesktopViewer, new HashSet<string>(request.guids));
                    }
                    catch (IOException) { /* 请求文件正在被替换。 */ }
                    catch (UnauthorizedAccessException) { }
                    catch (ArgumentException) { /* 文件已取走，忽略损坏的请求。 */ }
                }
            }

            if (now < nextWork || EditorApplication.isCompiling || EditorApplication.isUpdating ||
                (pending == null && queue.Count == 0)) return;
            nextWork = now + WorkInterval;
            var guid = pending != null ? pending.guid : queue.Dequeue();
            try
            {
                if (pending != null) PollPreview(now);
                else if (Fresh(guid)) { processed.Add(guid); Ready?.Invoke(guid); }
                else Make(guid);
            }
            catch (Exception e)
            {
                pending = null;
                processed.Add(guid);
                Debug.LogWarning("[VRC 素材库] 生成缩略图失败 " + AssetDatabase.GUIDToAssetPath(guid) + "：" + e.Message);
            }
        }

        static void PollPreview(double now)
        {
            var request = pending;
            var preview = request.asset ? AssetPreview.GetAssetPreview(request.asset) : null;
            double elapsed = now - request.started;
            if (!preview && request.asset && elapsed < WaitPreview &&
                (elapsed < 0.25 || AssetPreview.IsLoadingAssetPreview(request.asset.GetInstanceID()))) return;
            pending = null;
            processed.Add(request.guid);
            if (!preview) preview = AssetDatabase.GetCachedIcon(request.path) as Texture2D;
            if (preview) Save(request.guid, preview, false);
        }

        internal static void Make(string guid)
        {
            var path = AssetDatabase.GUIDToAssetPath(guid);
            if (string.IsNullOrEmpty(path)) return;
            var ext = Path.GetExtension(path).ToLowerInvariant();
            if ((ext == ".png" || ext == ".jpg" || ext == ".jpeg") && File.Exists(path))
            {
                var full = new Texture2D(2, 2, TextureFormat.RGBA32, false);
                try
                {
                    if (full.LoadImage(File.ReadAllBytes(path), false))
                    {
                        processed.Add(guid);
                        Save(guid, full, true);
                        return;
                    }
                }
                finally { UnityEngine.Object.DestroyImmediate(full); }
            }

            var asset = AssetDatabase.LoadMainAssetAtPath(path);
            pending = new PendingPreview { guid = guid, path = path, asset = asset, started = EditorApplication.timeSinceStartup };
        }

        // 缩到最长边 256（不放大），写 PNG。readable：texture 能直接读像素；否则先拷到 RenderTexture 再读
        static void Save(string guid, Texture source, bool readable)
        {
            Texture2D src = source as Texture2D;
            Texture2D copy = null;
            try
            {
                if (!readable || src == null || !src.isReadable)
                {
                    var rt = RenderTexture.GetTemporary(source.width, source.height, 0, RenderTextureFormat.ARGB32);
                    var active = RenderTexture.active;
                    try
                    {
                        Graphics.Blit(source, rt);
                        RenderTexture.active = rt;
                        copy = new Texture2D(source.width, source.height, TextureFormat.RGBA32, false);
                        copy.ReadPixels(new Rect(0, 0, source.width, source.height), 0, 0);
                        copy.Apply();
                    }
                    finally
                    {
                        RenderTexture.active = active;
                        RenderTexture.ReleaseTemporary(rt);
                    }
                    src = copy;
                }
                var scaled = Shrink(src);
                try
                {
                    Directory.CreateDirectory(Dir);
                    var tmp = FileOf(guid) + ".tmp";
                    File.WriteAllBytes(tmp, scaled.EncodeToPNG());
                    if (File.Exists(FileOf(guid))) File.Delete(FileOf(guid));
                    File.Move(tmp, FileOf(guid));
                }
                finally { if (scaled != src) UnityEngine.Object.DestroyImmediate(scaled); }
                Ready?.Invoke(guid);
            }
            finally { if (copy != null) UnityEngine.Object.DestroyImmediate(copy); }
        }

        // 在 CPU 上按块取平均缩小（不需要显卡，-nographics 下也能用）
        static Texture2D Shrink(Texture2D src)
        {
            int w = src.width, h = src.height;
            if (w <= Size && h <= Size) return src;
            float k = (float)Size / Math.Max(w, h);
            int tw = Math.Max(1, Mathf.RoundToInt(w * k)), th = Math.Max(1, Mathf.RoundToInt(h * k));
            var rgba = src.format == TextureFormat.RGBA32 ? src.GetRawTextureData<Color32>() : default;
            var rgb = src.format == TextureFormat.RGB24 ? src.GetRawTextureData<byte>() : default;
            var pixels = rgba.IsCreated || rgb.IsCreated ? null : src.GetPixels32();
            var outp = new Color32[tw * th];
            for (int y = 0; y < th; y++)
            {
                int y0 = y * h / th, y1 = Math.Max(y0 + 1, (y + 1) * h / th);
                for (int x = 0; x < tw; x++)
                {
                    int x0 = x * w / tw, x1 = Math.Max(x0 + 1, (x + 1) * w / tw);
                    // 大图只取块里的几个点，够缩略图用
                    int sy = Math.Max(1, (y1 - y0) / 4), sx = Math.Max(1, (x1 - x0) / 4);
                    long r = 0, g = 0, b = 0, a = 0, n = 0;
                    for (int yy = y0; yy < y1; yy += sy)
                        for (int xx = x0; xx < x1; xx += sx)
                        {
                            int index = yy * w + xx;
                            var c = pixels != null ? pixels[index] : rgba.IsCreated ? rgba[index]
                                : new Color32(rgb[index * 3], rgb[index * 3 + 1], rgb[index * 3 + 2], 255);
                            r += c.r; g += c.g; b += c.b; a += c.a; n++;
                        }
                    outp[y * tw + x] = new Color32((byte)(r / n), (byte)(g / n), (byte)(b / n), (byte)(a / n));
                }
            }
            var t = new Texture2D(tw, th, TextureFormat.RGBA32, false);
            t.SetPixels32(outp);
            t.Apply();
            return t;
        }

        // 读缓存给 Unity 窗口显示（小图，读 PNG 很快）
        internal static Texture2D Load(string guid)
        {
            var f = FileOf(guid);
            if (!File.Exists(f)) return null;
            var t = new Texture2D(2, 2, TextureFormat.RGBA32, false) { hideFlags = HideFlags.HideAndDontSave };
            try { if (t.LoadImage(File.ReadAllBytes(f), true)) return t; } catch { }
            UnityEngine.Object.DestroyImmediate(t);
            return null;
        }
    }
}
