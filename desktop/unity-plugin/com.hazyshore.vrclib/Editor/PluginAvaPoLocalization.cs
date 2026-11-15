#if VRCLIB_HAS_VRCHAT_SDK
using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using System.Reflection.Emit;
using HarmonyLib;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static partial class PluginLocalization
    {
        const int AvaPoChineseIndex = 3;
        static readonly string[] AvaPoLanguageChoices = { "日本語", "English", "한국어", "简体中文" };
        static readonly Type[] AvaPoTextSignature = { typeof(string), typeof(string), typeof(string) };
        static Target AvaPoTarget => Targets[3];

        static void InstallAvaPoPickers(Target target, Assembly assembly)
        {
            var paths = new[]
            {
                "AvaPoSettingsWindow|DrawBasicSettingsTab",
                "AvaPoTutorialWindow|DrawLanguagePopup",
                "AvaPo.Editor.AvaPoTermsWindow|DrawLanguagePopup",
                "AvaPo.Editor.AvaPoThanksMessage+AvaPoThanksMessageWindow|DrawLanguagePopup",
            };
            var harmony = new Harmony(Owner(target) + ".picker");
            try
            {
                if (PatchMethods(harmony, assembly, paths, nameof(AvaPoPickerInstructions)) == 0)
                    throw new InvalidOperationException("找不到这个版本的 AvaPo! 语言下拉框。");
            }
            catch
            {
                harmony.UnpatchAll(harmony.Id);
                throw;
            }
        }

        static IEnumerable<CodeInstruction> AvaPoPickerInstructions(IEnumerable<CodeInstruction> instructions)
        {
            var layoutPopup = typeof(EditorGUILayout).GetMethod("Popup",
                new[] { typeof(GUIContent), typeof(int), typeof(string[]), typeof(GUILayoutOption[]) });
            var rectPopup = typeof(EditorGUI).GetMethod("Popup", new[] { typeof(Rect), typeof(int), typeof(string[]) });
            foreach (var instruction in instructions)
            {
                if (instruction.Calls(layoutPopup)) instruction.operand = typeof(PluginLocalization).GetMethod(nameof(AvaPoLayoutPopup), Methods);
                if (instruction.Calls(rectPopup)) instruction.operand = typeof(PluginLocalization).GetMethod(nameof(AvaPoRectPopup), Methods);
                yield return instruction;
            }
        }

        static bool IsAvaPoLanguagePopup(string[] choices) =>
            choices?.Length == 3 && choices[0] == AvaPoLanguageChoices[0] &&
            choices[1] == AvaPoLanguageChoices[1] && choices[2] == AvaPoLanguageChoices[2];

        static int AvaPoLayoutPopup(GUIContent label, int index, string[] choices, GUILayoutOption[] options)
        {
            if (!IsAvaPoLanguagePopup(choices)) return EditorGUILayout.Popup(label, index, choices, options);
            int selected = EditorGUILayout.Popup(label, IsEnabled(AvaPoTarget) ? AvaPoChineseIndex : index, AvaPoLanguageChoices, options);
            return ApplyAvaPoSelection(index, selected);
        }

        static int AvaPoRectPopup(Rect rect, int index, string[] choices)
        {
            if (!IsAvaPoLanguagePopup(choices)) return EditorGUI.Popup(rect, index, choices);
            int selected = EditorGUI.Popup(rect, IsEnabled(AvaPoTarget) ? AvaPoChineseIndex : index, AvaPoLanguageChoices);
            return ApplyAvaPoSelection(index, selected);
        }

        static int ApplyAvaPoSelection(int nativeIndex, int selected)
        {
            bool chinese = selected == AvaPoChineseIndex;
            if (chinese != IsEnabled(AvaPoTarget))
                EditorApplication.delayCall += () =>
                {
                    try { SetEnabled(AvaPoTarget, chinese); }
                    catch (Exception e) { Debug.LogWarning("[VRC 素材库] AvaPo! 语言切换：" + e.GetBaseException().Message); }
                };
            // 中文单独保存；原插件只接收它已有的三种语言。
            return chinese ? nativeIndex : selected;
        }

        static void PatchAvaPo(Harmony harmony, Assembly assembly)
        {
            var prefix = PatchMethod(nameof(AvaPoText));
            int count = 0;
            foreach (var type in assembly.GetTypes())
            {
                if (type.ContainsGenericParameters) continue;
                var method = type.GetMethod("L", Methods, null, AvaPoTextSignature, null);
                if (method == null || !method.IsStatic || method.ReturnType != typeof(string)) continue;
                harmony.Patch(method, prefix: prefix);
                count++;
            }
            if (count == 0) throw new InvalidOperationException("找不到这个版本的 AvaPo! 语言入口。");
            PatchMethods(harmony, assembly, catalog.AvaMethods, nameof(AvaPoInstructions));

            var lang = assembly.GetType("AvaPo.PhotoEdit.PhotoText")?.GetProperty("Lang", Methods)?.GetGetMethod(true);
            if (lang != null) harmony.Patch(lang, postfix: PatchMethod(nameof(AvaPoCacheLanguage)));
        }

        // AvaPo! 的短语言函数可能已经被 Mono 内联；常量调用点也安装译文。
        static IEnumerable<CodeInstruction> AvaPoInstructions(IEnumerable<CodeInstruction> instructions, MethodBase original)
        {
            var list = instructions.ToList();
            for (int i = 3; i < list.Count; i++)
            {
                if (list[i].opcode != OpCodes.Call || !(list[i].operand is MethodInfo call) ||
                    call.DeclaringType?.Assembly != original.DeclaringType?.Assembly || call.Name != "L" ||
                    call.ReturnType != typeof(string) || !call.GetParameters().Select(p => p.ParameterType).SequenceEqual(AvaPoTextSignature) ||
                    list[i - 3].opcode != OpCodes.Ldstr || list[i - 2].opcode != OpCodes.Ldstr || list[i - 1].opcode != OpCodes.Ldstr ||
                    !(list[i - 2].operand is string english) || !catalog.Ava.TryGetValue(Hash(english), out var value))
                    continue;
                list[i - 3].operand = list[i - 2].operand = list[i - 1].operand = value;
            }
            return list;
        }

        static bool AvaPoText(string __1, ref string __result)
        {
            if (__1 == null || catalog.AvaValues.Contains(__1) || !catalog.Ava.TryGetValue(Hash(__1), out var value)) return true;
            __result = value;
            return false;
        }

        static void AvaPoCacheLanguage(ref int __result) => __result = AvaPoChineseIndex;

        static void RefreshAvaPoLanguage(Assembly assembly)
        {
            var settings = assembly.GetType("AvaPoSettingsWindow");
            foreach (var window in Resources.FindObjectsOfTypeAll<EditorWindow>())
                if (window.GetType() == settings)
                    settings.GetMethod("UpdateTabLabels", Methods)?.Invoke(window, null);
        }

        static IEnumerable<CodeInstruction> MeshInstructions(IEnumerable<CodeInstruction> instructions, MethodBase original)
        {
            string prefix = original.DeclaringType.FullName + "|" + original.Name + "|";
            foreach (var instruction in instructions)
            {
                if (instruction.opcode == OpCodes.Ldstr && instruction.operand is string text &&
                    catalog.Mesh.TryGetValue(prefix + Hash(text), out var value))
                    instruction.operand = value;
                yield return instruction;
            }
        }
    }
}
#endif
