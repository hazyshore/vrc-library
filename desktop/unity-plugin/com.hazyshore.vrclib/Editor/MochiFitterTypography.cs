#if VRCLIB_HAS_VRCHAT_SDK
using System;
using System.Reflection;
using System.Runtime.CompilerServices;
using HarmonyLib;
using UnityEditor;
using UnityEngine;
using UnityEngine.UIElements;
using FontAsset = UnityEngine.TextCore.Text.FontAsset;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static partial class PluginLocalization
    {
        sealed class MochiTypography
        {
            public readonly StyleEnum<FontStyle> Weight;
            public readonly StyleFontDefinition Font;

            public MochiTypography(IStyle style)
            {
                Weight = style.unityFontStyleAndWeight;
                Font = style.unityFontDefinition;
            }
        }

        static readonly ConditionalWeakTable<VisualElement, MochiTypography> MochiOriginalTypography =
            new ConditionalWeakTable<VisualElement, MochiTypography>();
        static FontAsset mochiChineseFont;
        static bool mochiChineseFontSearched;

        static void PatchMochiTypography(Harmony harmony, Assembly assembly)
        {
            var workaround = assembly.GetType("MochiFitterEditorFontWorkaround");
            var apply = workaround?.GetMethod("ApplyToUiToolkitRoot", Methods, null,
                new[] { typeof(VisualElement) }, null);
            var rebind = workaround?.GetMethod("SetUiToolkitFont", Methods, null,
                new[] { typeof(VisualElement), typeof(StyleFontDefinition) }, null);
            // MochiFitter 会在重建控件和刷新字体资源时重新应用其日文字体。
            var patch = PatchMethod(nameof(ApplyMochiTypography));
            if (apply != null) harmony.Patch(apply, prefix: patch);
            if (rebind != null) harmony.Patch(rebind, prefix: patch);
        }

        static bool ApplyMochiTypography(VisualElement __0)
        {
            if (__0 == null || !IsEnabled(Targets[1])) return true;
            var font = GetMochiChineseFont();
            StyleFontDefinition definition = font != null ? FontDefinition.FromSDFFont(font) : default;

            void Apply(VisualElement element)
            {
                var style = element.style;
                if (!MochiOriginalTypography.TryGetValue(element, out _))
                    MochiOriginalTypography.Add(element, new MochiTypography(style));
                style.unityFontStyleAndWeight = FontStyle.Normal;
                if (font != null) style.unityFontDefinition = definition;
            }

            Apply(__0);
            __0.Query<TextElement>().ForEach(Apply);
            return font == null;
        }

        static void RestoreMochiTypography(VisualElement root)
        {
            void Restore(VisualElement element)
            {
                if (!MochiOriginalTypography.TryGetValue(element, out var previous)) return;
                var style = element.style;
                style.unityFontStyleAndWeight = previous.Weight;
                style.unityFontDefinition = previous.Font;
                MochiOriginalTypography.Remove(element);
            }

            Restore(root);
            root.Query<TextElement>().ForEach(Restore);
        }

        static FontAsset GetMochiChineseFont()
        {
            if (mochiChineseFontSearched) return mochiChineseFont;
            mochiChineseFontSearched = true;
            var families = Application.platform == RuntimePlatform.WindowsEditor
                ? new[] { "Microsoft YaHei UI", "Microsoft YaHei", "Noto Sans SC", "Noto Sans CJK SC" }
                : new[] { "PingFang SC", "Noto Sans SC", "Noto Sans CJK SC" };
            foreach (var family in families)
            {
                FontAsset font;
                try { font = FontAsset.CreateFontAsset(family, "Regular", 90); }
                catch (Exception) { continue; }
                if (font == null) continue;
                font.hideFlags = HideFlags.HideAndDontSave;
                if (font.material != null) font.material.hideFlags = HideFlags.HideAndDontSave;
                foreach (var texture in font.atlasTextures)
                    if (texture != null) texture.hideFlags = HideFlags.HideAndDontSave;
                mochiChineseFont = font;
                AssemblyReloadEvents.beforeAssemblyReload += ReleaseMochiChineseFont;
                return font;
            }
            return null;
        }

        static void ReleaseMochiChineseFont()
        {
            if (mochiChineseFont == null) return;
            var material = mochiChineseFont.material;
            var textures = mochiChineseFont.atlasTextures;
            UnityEngine.Object.DestroyImmediate(mochiChineseFont);
            if (material != null) UnityEngine.Object.DestroyImmediate(material);
            foreach (var texture in textures)
                if (texture != null) UnityEngine.Object.DestroyImmediate(texture);
        }
    }
}
#endif
