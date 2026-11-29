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
        const int AvaPoTextCacheLimit = 4096;
        static readonly string[] AvaPoLanguageChoices = { "日本語", "English", "한국어", "简体中文" };
        static readonly Type[] AvaPoTextSignature = { typeof(string), typeof(string), typeof(string) };
        static readonly Dictionary<string, string> AvaPoTextCache = new Dictionary<string, string>(StringComparer.Ordinal);
        static Target AvaPoTarget => Targets[3];
        static bool AvaPoChineseRequested => IsEnabled(AvaPoTarget) || IsPreparing(AvaPoTarget);
        static AvaPoPreparation avaPoPreparation;

        sealed class AvaPoPreparation
        {
            internal Assembly assembly;
            internal Harmony harmony;
            internal IEnumerator<MethodBase> patches;
            internal bool wasRequested;
        }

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
            int selected = EditorGUILayout.Popup(label, AvaPoChineseRequested ? AvaPoChineseIndex : index, AvaPoLanguageChoices, options);
            return ApplyAvaPoSelection(index, selected);
        }

        static int AvaPoRectPopup(Rect rect, int index, string[] choices)
        {
            if (!IsAvaPoLanguagePopup(choices)) return EditorGUI.Popup(rect, index, choices);
            int selected = EditorGUI.Popup(rect, AvaPoChineseRequested ? AvaPoChineseIndex : index, AvaPoLanguageChoices);
            return ApplyAvaPoSelection(index, selected);
        }

        static int ApplyAvaPoSelection(int nativeIndex, int selected)
        {
            bool chinese = selected == AvaPoChineseIndex;
            if (chinese != AvaPoChineseRequested)
                EditorApplication.delayCall += () =>
                {
                    try { SetEnabled(AvaPoTarget, chinese); }
                    catch (Exception e) { Debug.LogWarning("[VRC 素材库] AvaPo! 语言切换：" + e.GetBaseException().Message); }
                };
            // 中文单独保存；原插件只接收它已有的三种语言。
            return chinese ? nativeIndex : selected;
        }

        static void PrepareAvaPo(Assembly assembly, Harmony harmony)
        {
            var key = Key(AvaPoTarget);
            bool wasRequested = EditorPrefs.GetBool(key, false);
            EditorPrefs.SetBool(key, true);
            AvaPoError = null;
            avaPoPreparation = new AvaPoPreparation
            {
                assembly = assembly,
                harmony = harmony,
                patches = PatchAvaPo(harmony, assembly).GetEnumerator(),
                wasRequested = wasRequested,
            };
            EditorApplication.update += AdvanceAvaPoPreparation;
        }

        static void AdvanceAvaPoPreparation()
        {
            if (EditorApplication.isCompiling || EditorApplication.isUpdating) return;
            var pending = avaPoPreparation;
            if (pending == null) return;
            // Harmony 逐个生成方法。每帧留出时间让 Unity 处理输入和重绘。
            double deadline = EditorApplication.timeSinceStartup + .008;
            try
            {
                do
                {
                    if (pending.patches.MoveNext()) continue;
                    EndAvaPoPreparation();
                    CompleteLanguageChange(AvaPoTarget, pending.assembly, true);
                    return;
                }
                while (EditorApplication.timeSinceStartup < deadline);
            }
            catch (Exception e)
            {
                EndAvaPoPreparation();
                Enabled.Remove(AvaPoTarget.Id);
                EditorPrefs.SetBool(Key(AvaPoTarget), pending.wasRequested);
                AvaPoError = "AvaPo!：" + e.GetBaseException().Message;
                Debug.LogWarning("[VRC 素材库] " + AvaPoError);
                pending.harmony.UnpatchAll(pending.harmony.Id);
                RefreshViews(AvaPoTarget, pending.assembly);
            }
        }

        static AvaPoPreparation EndAvaPoPreparation()
        {
            EditorApplication.update -= AdvanceAvaPoPreparation;
            var pending = avaPoPreparation;
            avaPoPreparation = null;
            pending?.patches.Dispose();
            return pending;
        }

        static void CancelAvaPoPreparation()
        {
            var pending = EndAvaPoPreparation();
            pending.harmony.UnpatchAll(pending.harmony.Id);
            CompleteLanguageChange(AvaPoTarget, pending.assembly, false);
        }

        static IEnumerable<MethodBase> PatchAvaPo(Harmony harmony, Assembly assembly)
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
                yield return method;
            }
            if (count == 0) throw new InvalidOperationException("找不到这个版本的 AvaPo! 语言入口。");
            var transpiler = PatchMethod(nameof(AvaPoInstructions));
            foreach (var method in FindPatchableMethods(assembly, catalog.AvaMethods))
            {
                PatchTranspiler(harmony, method, transpiler);
                yield return method;
            }

            var lang = assembly.GetType("AvaPo.PhotoEdit.PhotoText")?.GetProperty("Lang", Methods)?.GetGetMethod(true);
            if (lang != null) harmony.Patch(lang, postfix: PatchMethod(nameof(AvaPoCacheLanguage)));
        }

        // 短语言函数可能已被 Mono 内联。常量调用点也检查中文状态，全部补丁就绪时统一切换。
        static IEnumerable<CodeInstruction> AvaPoInstructions(IEnumerable<CodeInstruction> instructions, MethodBase original)
        {
            var list = instructions.ToList();
            var translateLiteral = typeof(PluginLocalization).GetMethod(nameof(AvaPoLiteral), Methods);
            for (int i = 3; i < list.Count; i++)
            {
                if (list[i].opcode != OpCodes.Call || !(list[i].operand is MethodInfo call) ||
                    call.DeclaringType?.Assembly != original.DeclaringType?.Assembly || call.Name != "L" ||
                    call.ReturnType != typeof(string) || !call.GetParameters().Select(p => p.ParameterType).SequenceEqual(AvaPoTextSignature) ||
                    list[i - 3].opcode != OpCodes.Ldstr || list[i - 2].opcode != OpCodes.Ldstr || list[i - 1].opcode != OpCodes.Ldstr ||
                    !(list[i - 2].operand is string english))
                    continue;
                var value = FindAvaPoText(english);
                if (value == null) continue;
                var translate = new CodeInstruction(OpCodes.Call, translateLiteral);
                foreach (var block in list[i].blocks)
                    if (block.blockType == ExceptionBlockType.EndExceptionBlock) translate.blocks.Add(block);
                list[i].blocks.RemoveAll(block => block.blockType == ExceptionBlockType.EndExceptionBlock);
                list.Insert(i + 1, new CodeInstruction(OpCodes.Ldstr, value));
                list.Insert(i + 2, translate);
                i += 2;
            }
            return list;
        }

        static string FindAvaPoText(string english)
        {
            if (AvaPoTextCache.TryGetValue(english, out var value)) return value;
            catalog.Ava.TryGetValue(Hash(english), out value);
            if (AvaPoTextCache.Count >= AvaPoTextCacheLimit) AvaPoTextCache.Clear();
            AvaPoTextCache[english] = value;
            return value;
        }

        static string AvaPoLiteral(string original, string translated) => IsEnabled(AvaPoTarget) ? translated : original;

        static bool AvaPoText(string __1, ref string __result)
        {
            if (!IsEnabled(AvaPoTarget) || __1 == null || catalog.AvaValues.Contains(__1)) return true;
            var value = FindAvaPoText(__1);
            if (value == null) return true;
            __result = value;
            return false;
        }

        static void AvaPoCacheLanguage(ref int __result)
        {
            if (IsEnabled(AvaPoTarget)) __result = AvaPoChineseIndex;
        }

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
