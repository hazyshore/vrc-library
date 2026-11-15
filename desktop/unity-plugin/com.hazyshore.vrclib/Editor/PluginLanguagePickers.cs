#if VRCLIB_HAS_VRCHAT_SDK
using System;
using System.Collections.Generic;
using System.Reflection;
using HarmonyLib;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static partial class PluginLocalization
    {
        const int ChineseIndex = 2;
        static readonly string[] LanguageChoices = { "日本語", "English", "简体中文" };
        static readonly HashSet<string> InstalledPickers = new HashSet<string>();
        static MethodInfo ereCurrent, ereSetLanguage;

        static void InstallLanguagePicker(Target target, Assembly assembly)
        {
            if (target.Id == "fuwa" || target.Id == "mesh" || InstalledPickers.Contains(target.Id)) return;

            if (target.Id == "ava")
            {
                InstallAvaPoPickers(target, assembly);
                InstalledPickers.Add(target.Id);
                return;
            }

            MethodInfo picker;
            string prefix;
            if (target.Id == "ere")
            {
                var type = assembly.GetType(EreType);
                picker = type?.GetMethod("DrawLanguagePopup", Methods, null, Type.EmptyTypes, null);
                ereCurrent = type?.GetProperty("Current", Methods)?.GetGetMethod();
                ereSetLanguage = ereCurrent == null ? null :
                    type.GetMethod("Set", Methods, null, new[] { ereCurrent.ReturnType }, null);
                if (ereSetLanguage == null || !ereCurrent.ReturnType.IsEnum) picker = null;
                prefix = nameof(DrawEreLanguagePopup);
            }
            else
            {
                var type = assembly.GetType("OrsUnityEditor.MochiFitterUI");
                picker = type?.GetMethod("IndexPopup", Methods, null,
                    new[] { typeof(string), typeof(IList<string>), typeof(int), typeof(Action<int>), typeof(float) }, null);
                prefix = nameof(ExtendMochiLanguagePopup);
            }

            if (picker == null) throw new InvalidOperationException("找不到该版本的语言下拉框。");
            // 与译文补丁使用不同的 Harmony ID，恢复英日语后仍可选择中文。
            new Harmony(Owner(target) + ".picker").Patch(picker, prefix: PatchMethod(prefix));
            InstalledPickers.Add(target.Id);
        }

        static bool DrawEreLanguagePopup()
        {
            var target = Targets[0];
            int nativeIndex = Convert.ToInt32(ereCurrent.Invoke(null, null)) == 0 ? 0 : 1;
            int index = IsEnabled(target) ? ChineseIndex : nativeIndex;
            int selected;
            using (new EditorGUILayout.HorizontalScope())
            {
                EditorGUILayout.PrefixLabel(index == ChineseIndex ? "语言" : "Language");
                selected = EditorGUILayout.Popup(index, LanguageChoices);
            }
            if (selected != index) SelectEreLanguage(selected);
            return false;
        }

        static void SelectEreLanguage(int index)
        {
            SelectLanguage(Targets[0], index, nativeIndex =>
                ereSetLanguage.Invoke(null, new[] { Enum.ToObject(ereCurrent.ReturnType, nativeIndex) }));
            SceneView.RepaintAll();
        }

        static void RefreshEreLanguage(Assembly assembly)
        {
            const BindingFlags StaticFields = BindingFlags.Static | BindingFlags.NonPublic;
            assembly.GetType(EreType)?.GetMethod("ClearDisplayCaches", Methods)?.Invoke(null, null);
            assembly.GetType("ERMH.UI.EreMorphTabDefs")?.GetField("_cache", StaticFields)?.SetValue(null, null);
            var inspector = assembly.GetType("ERMH.UI.EreMorphInspectorUI");
            inspector?.GetField("_polySubTabs", StaticFields)?.SetValue(null, null);
            inspector?.GetField("_multiPolySubTabs", StaticFields)?.SetValue(null, null);
        }

        static void ExtendMochiLanguagePopup(ref string __0, ref IList<string> __1, ref int __2, ref Action<int> __3)
        {
            if (__0 != "言語 / Language" || __1 == null || __1.Count != 2 ||
                __1[0] != LanguageChoices[0] || __1[1] != LanguageChoices[1] || __3 == null) return;

            var target = Targets[1];
            var nativeSelect = __3;
            __1 = LanguageChoices;
            if (IsEnabled(target))
            {
                __0 = "语言";
                __2 = ChineseIndex;
            }
            __3 = index => EditorApplication.delayCall += () =>
            {
                if (nativeSelect.Target is EditorWindow window && window == null) return;
                SelectLanguage(target, index, nativeSelect);
            };
        }

        static void SelectLanguage(Target target, int index, Action<int> nativeSelect)
        {
            if (index < 0 || index >= LanguageChoices.Length) return;
            try
            {
                if (index == ChineseIndex)
                {
                    SetEnabled(target, true);
                    return;
                }
                nativeSelect(index);
                if (IsEnabled(target)) SetEnabled(target, false);
                else RefreshViews(target, FindAssembly(target.Assembly));
            }
            catch (Exception e)
            {
                Debug.LogWarning("[VRC 素材库] " + target.Label + " 语言切换：" + e.GetBaseException().Message);
                RefreshViews(target, FindAssembly(target.Assembly));
            }
        }
    }
}
#endif
