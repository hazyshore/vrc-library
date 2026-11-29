using System;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceIconCustomization
    {
        internal static bool AssetKey(UnityEngine.Object image, out string key)
        {
            key = ""; if (!(image is Texture2D) && !(image is Sprite)) return false;
            string path = AssetDatabase.GetAssetPath(image); if (string.IsNullOrEmpty(path)) return false;
            if (!AssetDatabase.LoadAssetAtPath<Texture2D>(path)) return false;
            key = AssetDatabase.AssetPathToGUID(path); return key.Length>0;
        }
        internal static string ImportImage(string source)
        {
            string extension = Path.GetExtension(source).ToLowerInvariant();
            if (!new[] { ".png",".jpg",".jpeg" }.Contains(extension) || !File.Exists(source)) throw new IOException("请选择有效的 PNG 或 JPG 图片。");
            string directory = "Assets/VrcLibrary/WorkspaceIcons";
            if (!AssetDatabase.IsValidFolder("Assets/VrcLibrary")) AssetDatabase.CreateFolder("Assets","VrcLibrary");
            if (!AssetDatabase.IsValidFolder(directory)) AssetDatabase.CreateFolder("Assets/VrcLibrary","WorkspaceIcons");
            string target = AssetDatabase.GenerateUniqueAssetPath(directory+"/"+Path.GetFileName(source));
            File.Copy(source,target,false); AssetDatabase.ImportAsset(target,ImportAssetOptions.ForceSynchronousImport);
            var importer = AssetImporter.GetAtPath(target) as TextureImporter;
            if (importer == null) throw new IOException("图片无法作为图标导入。");
            // 只调整新建的独立图标副本，绝不修改用户原贴图的导入设置。
            importer.textureType = TextureImporterType.GUI; importer.textureCompression = TextureImporterCompression.Uncompressed;
            importer.mipmapEnabled = false; importer.alphaIsTransparency = true; importer.npotScale = TextureImporterNPOTScale.None;
            importer.maxTextureSize = 4096; importer.filterMode = FilterMode.Bilinear; importer.wrapMode = TextureWrapMode.Clamp; importer.SaveAndReimport();
            if (!AssetDatabase.LoadAssetAtPath<Texture2D>(target)) throw new IOException("图标导入失败。");
            return AssetDatabase.AssetPathToGUID(target);
        }
        internal static void Add(bool hierarchy, string icon, int row = -1)
        {
            var data = WorkspaceAppearanceData.instance; var palette = data.Palette(hierarchy);
            if (row < 0 && palette.rows.Any(r=>r.icons.Contains(icon))) return;
            data.Changed("添加调色板图标");
            if (row < 0) row = palette.rows.FindIndex(r=>r.icons.Count==0 || r.icons.All(k=>k.Length==32 || k.StartsWith("Assets/",StringComparison.Ordinal)));
            if (row < 0) { palette.rows.Add(new WorkspaceIconRow()); row = palette.rows.Count-1; }
            if (row >= palette.rows.Count) throw new InvalidOperationException("调色板已改变，请重新打开图标选择器。");
            palette.rows[row].icons.Add(icon); palette.rows[row].enabled = true; data.Persist();
        }
        internal static void Replace(bool hierarchy, int row, int slot, string icon)
        {
            var data = WorkspaceAppearanceData.instance; var p = data.Palette(hierarchy);
            if (row < 0 || row >= p.rows.Count || slot < 0 || slot >= p.rows[row].icons.Count) throw new InvalidOperationException("图标选项已改变，请重新选择。");
            data.Changed("替换调色板图标"); p.rows[row].icons[slot] = icon; data.Persist();
        }
        internal static void Apply(bool hierarchy, string[] targets, string icon, bool recursive)
        {
            var session = new WorkspacePaletteSession(hierarchy,targets); session.Hover(-1,icon,recursive); session.Finish(true);
        }
    }
}
