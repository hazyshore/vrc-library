using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using System.Reflection.Emit;
using System.Security.Cryptography;
using System.Text;
using UnityEditor;
using UnityEditorInternal;
using UnityEngine;
#if VRCLIB_HAS_VRCHAT_SDK
using HarmonyLib;
#endif

namespace Hazyshore.VrcLibrary.Editor
{
    internal static partial class PluginLocalization
    {
        const string CatalogPath = "Packages/com.hazyshore.vrclib/Editor/Localization/zh-CN.json";
        const BindingFlags Methods = BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Instance |
            BindingFlags.Static | BindingFlags.DeclaredOnly;
        const string EreType = "ERMH.Localization.ERMHLoc";

        internal sealed class Target
        {
            public string Id, Label, Assembly;
        }

        internal static readonly Target[] Targets =
        {
            new Target { Id = "ere", Label = "EreMorph", Assembly = "EreMorph.Editor" },
            new Target { Id = "mochi", Label = "MochiFitter", Assembly = "OutfitRetargetingSystem" },
            new Target { Id = "fuwa", Label = "柔影着色器（ふんわり影シェーダー）", Assembly = "FUKA.FuwaShadow.Editor" },
            new Target { Id = "ava", Label = "AvaPo!", Assembly = "AvaPo.Editor" },
            new Target { Id = "mesh", Label = "Mesh Separator（网格分离）" },
        };

        [Serializable] sealed class Entry { public string key, text; }
        [Serializable] sealed class CatalogData
        {
            public Entry[] ere, mochi, fuwa, ava, mesh;
            public string[] mochiMethods, mochiTypes;
            public string[] avaMethods;
        }

        sealed class Catalog
        {
            public readonly Dictionary<string, string> Ere, Mochi, Fuwa, Ava, Mesh;
            public readonly string[] MochiMethods, MochiTypes;
            public readonly string[] FuwaMethods;
            public readonly string[] AvaMethods, MeshMethods;
            public readonly HashSet<string> AvaValues;

            public Catalog(CatalogData data)
            {
                Ere = Map(data.ere);
                Mochi = Map(data.mochi);
                Fuwa = Map(data.fuwa);
                Ava = Map(data.ava);
                AvaValues = new HashSet<string>(Ava.Values, StringComparer.Ordinal);
                Mesh = Map(data.mesh);
                MochiMethods = data.mochiMethods ?? Array.Empty<string>();
                MochiTypes = data.mochiTypes ?? Array.Empty<string>();
                FuwaMethods = Fuwa.Keys.Select(k => k.Substring(0, k.LastIndexOf('|'))).Distinct().ToArray();
                AvaMethods = data.avaMethods ?? Array.Empty<string>();
                MeshMethods = Mesh.Keys.Select(k => k.Substring(0, k.LastIndexOf('|'))).Distinct().ToArray();
            }

            static Dictionary<string, string> Map(Entry[] entries)
            {
                var map = new Dictionary<string, string>(StringComparer.Ordinal);
                foreach (var entry in entries ?? Array.Empty<Entry>())
                    if (!string.IsNullOrEmpty(entry.key) && !string.IsNullOrEmpty(entry.text)) map[entry.key] = entry.text;
                return map;
            }
        }

        static Catalog catalog;
        static readonly HashSet<string> Enabled = new HashSet<string>();
        static string Key(Target target) => "VrcLibrary.PluginLocalization." + Hash(Application.dataPath) + "." + target.Id;
        static string Owner(Target target) => "com.hazyshore.vrclib.localization." + target.Id;
        static Assembly FindAssembly(string name) =>
            AppDomain.CurrentDomain.GetAssemblies().FirstOrDefault(a => a.GetName().Name == name);
        static Assembly FindTargetAssembly(Target target)
        {
            if (target.Id != "mesh") return FindAssembly(target.Assembly);
            return AppDomain.CurrentDomain.GetAssemblies().FirstOrDefault(a =>
                a.GetType("MeshSeparatorRestoreState", false) != null &&
                a.GetType("MeshSeparator", false)?.IsSubclassOf(typeof(EditorWindow)) == true);
        }
        internal static bool Installed(Target target) => FindTargetAssembly(target) != null;
        internal static bool IsEnabled(Target target) => Enabled.Contains(target.Id);
        internal static bool IsPreparing(Target target) =>
#if VRCLIB_HAS_VRCHAT_SDK
            target == AvaPoTarget && avaPoPreparation != null;
#else
            false;
#endif
        internal static string AvaPoError { get; private set; }
        internal static bool HarmonyAvailable =>
#if VRCLIB_HAS_VRCHAT_SDK
            FindAssembly("0Harmony") != null;
#else
            false;
#endif

        [InitializeOnLoadMethod]
        static void RestorePreferences()
        {
            EditorApplication.delayCall += () =>
            {
#if VRCLIB_HAS_VRCHAT_SDK
                if (!HarmonyAvailable) return;
                foreach (var target in Targets)
                {
                    var assembly = FindTargetAssembly(target);
                    if (assembly == null) continue;
                    try
                    {
                        InstallLanguagePicker(target, assembly);
                        if (EditorPrefs.GetBool(Key(target), false)) SetEnabled(target, true);
                    }
                    catch (Exception e)
                    {
                        Debug.LogWarning("[VRC 素材库] " + target.Label + " 汉化：" + e.GetBaseException().Message);
                    }
                }
#endif
            };
        }

        internal static void SetEnabled(Target target, bool enabled)
        {
#if VRCLIB_HAS_VRCHAT_SDK
            if (IsPreparing(target))
            {
                if (!enabled) CancelAvaPoPreparation();
                return;
            }
            if (enabled == IsEnabled(target)) return;
            var assembly = FindTargetAssembly(target) ?? throw new InvalidOperationException("这个工程里没有加载该插件。");
            InstallLanguagePicker(target, assembly);
            var harmony = new Harmony(Owner(target));
            if (enabled)
            {
                if (catalog == null)
                {
                    var text = AssetDatabase.LoadAssetAtPath<TextAsset>(CatalogPath);
                    if (text == null) throw new InvalidOperationException("VRC 素材库的汉化字典没有加载。");
                    catalog = new Catalog(JsonUtility.FromJson<CatalogData>(text.text));
                }
                if (target == AvaPoTarget)
                {
                    PrepareAvaPo(assembly, harmony);
                    return;
                }
                try
                {
                    switch (target.Id)
                    {
                        case "ere":
                            var loc = assembly.GetType(EreType)?.GetMethod("T", Methods, null, new[] { typeof(string) }, null);
                            if (loc == null) throw new InvalidOperationException("找不到这个版本的 EreMorph 语言入口。");
                            harmony.Patch(loc, prefix: PatchMethod(nameof(EreText)));
                            break;
                        case "mochi":
                            int prefixes = 0;
                            foreach (var typeName in catalog.MochiTypes)
                            {
                                var method = assembly.GetType(typeName)?.GetMethod("L", Methods, null,
                                    new[] { typeof(string), typeof(string) }, null);
                                if (method == null) continue;
                                harmony.Patch(method, prefix: PatchMethod(nameof(MochiText)));
                                prefixes++;
                            }
                            if (prefixes == 0) throw new InvalidOperationException("找不到这个版本的 MochiFitter 语言入口。");
                            PatchMethods(harmony, assembly, catalog.MochiMethods, nameof(MochiInstructions));
                            PatchMochiTypography(harmony, assembly);
                            break;
                        case "fuwa":
                            if (PatchMethods(harmony, assembly, catalog.FuwaMethods, nameof(FuwaInstructions)) == 0)
                                throw new InvalidOperationException("找不到这个版本的柔影着色器 Inspector。");
                            break;
                        case "mesh":
                            if (PatchMethods(harmony, assembly, catalog.MeshMethods, nameof(MeshInstructions)) == 0)
                                throw new InvalidOperationException("找不到这个版本的 Mesh Separator 窗口。");
                            break;
                    }
                }
                catch
                {
                    harmony.UnpatchAll(harmony.Id);
                    throw;
                }
            }
            else
            {
                harmony.UnpatchAll(harmony.Id);
            }
            CompleteLanguageChange(target, assembly, enabled);
#else
            throw new InvalidOperationException("插件汉化需要加载 VRChat SDK 中的 Harmony。");
#endif
        }

#if VRCLIB_HAS_VRCHAT_SDK
        static HarmonyMethod PatchMethod(string name) => new HarmonyMethod(typeof(PluginLocalization).GetMethod(name, Methods));

        static void CompleteLanguageChange(Target target, Assembly assembly, bool enabled)
        {
            if (enabled) Enabled.Add(target.Id);
            else Enabled.Remove(target.Id);
            EditorPrefs.SetBool(Key(target), enabled);
            RefreshViews(target, assembly);
        }

        static int PatchMethods(Harmony harmony, Assembly assembly, IEnumerable<string> methods, string patch)
        {
            int count = 0;
            var transpiler = PatchMethod(patch);
            foreach (var method in FindPatchableMethods(assembly, methods, patch == nameof(MochiInstructions)))
            {
                PatchTranspiler(harmony, method, transpiler);
                count++;
            }
            return count;
        }

        static IEnumerable<MethodBase> FindPatchableMethods(Assembly assembly, IEnumerable<string> methods, bool skipComplexHandlers = false)
        {
            foreach (var path in methods)
            {
                int separator = path.LastIndexOf('|');
                if (separator < 0) continue;
                var type = assembly.GetType(path.Substring(0, separator), false);
                if (type == null || type.ContainsGenericParameters) continue;
                string name = path.Substring(separator + 1);
                foreach (var method in type.GetMethods(Methods).Cast<MethodBase>().Concat(type.GetConstructors(Methods)))
                {
                    if (method.Name != name || method.IsAbstract || method.ContainsGenericParameters) continue;
                    var body = method.GetMethodBody();
                    if (body == null) continue;
                    // SDK 所带 Harmony 在 Mono 上无法重新生成部分含多重异常处理的状态机。
                    // MochiFitter 的语言前缀仍适用于这些方法中的非内联调用。
                    if (skipComplexHandlers && body.ExceptionHandlingClauses.Count > 1) continue;
                    yield return method;
                }
            }
        }

        static void PatchTranspiler(Harmony harmony, MethodBase method, HarmonyMethod transpiler)
        {
            try { harmony.Patch(method, transpiler: transpiler); }
            catch (Exception e) { throw new InvalidOperationException("无法切换 " + method.DeclaringType.Name + "." + method.Name + " 的语言。", e); }
        }

        static void RefreshViews(Target target, Assembly assembly)
        {
            try
            {
                if (target.Id == "ere") RefreshEreLanguage(assembly);
                if (target.Id == "ava") RefreshAvaPoLanguage(assembly);
                if (target.Id == "mesh")
                    foreach (var window in Resources.FindObjectsOfTypeAll<EditorWindow>())
                        if (window.GetType().Assembly == assembly && window.GetType().FullName == "MeshSeparator")
                            window.titleContent = new GUIContent(IsEnabled(target) ? "Mesh Separator · 网格分离" : "Mesh Separator");
                if (target.Id == "mochi")
                {
                    assembly.GetType("OutfitRetargetingSystem")?.GetMethod("SyncUiLanguageFromPrefs", Methods)?.Invoke(null, null);
                    assembly.GetType("OrsUnityEditor.MochiFitterMeshEditorWindow")?.GetMethod("ReadLanguage", Methods)?.Invoke(null, null);
                    foreach (var window in Resources.FindObjectsOfTypeAll<EditorWindow>())
                    {
                        var type = window.GetType();
                        if (type.Assembly != assembly) continue;
                        if (!IsEnabled(target)) RestoreMochiTypography(window.rootVisualElement);
                        if (type.FullName == "OutfitRetargetingSystem")
                            type.GetMethod("RequestRebuild", Methods, null, new[] { typeof(bool) }, null)?.Invoke(window, new object[] { false });
                        if (type.FullName == "OrsUnityEditor.MochiFitterMeshEditorWindow")
                            type.GetMethod("RebuildAll", Methods, null, Type.EmptyTypes, null)?.Invoke(window, null);
                    }
                }
            }
            catch (TargetInvocationException e)
            {
                Debug.LogWarning("[VRC 素材库] 请重新打开 " + target.Label + " 的界面：" + e.GetBaseException().Message);
            }
            InternalEditorUtility.RepaintAllViews();
        }

        static bool EreText(string __0, ref string __result)
        {
            if (__0 == null || !catalog.Ere.TryGetValue(__0, out var value)) return true;
            __result = value;
            return false;
        }

        static bool MochiText(string __1, ref string __result)
        {
            if (string.IsNullOrEmpty(__1) || !catalog.Mochi.TryGetValue(Hash(__1), out var value)) return true;
            __result = value;
            return false;
        }

        static IEnumerable<CodeInstruction> MochiInstructions(IEnumerable<CodeInstruction> instructions)
        {
            var list = instructions.ToList();
            for (int i = 2; i < list.Count; i++)
            {
                if (list[i].opcode != OpCodes.Call || !(list[i].operand is MethodInfo call) ||
                    call.Name != "L" || call.ReturnType != typeof(string) ||
                    !catalog.MochiTypes.Contains(call.DeclaringType?.FullName) ||
                    list[i - 2].opcode != OpCodes.Ldstr || list[i - 1].opcode != OpCodes.Ldstr ||
                    !(list[i - 1].operand is string english) || !catalog.Mochi.TryGetValue(Hash(english), out var value))
                    continue;
                list[i - 2].operand = value;
                list[i - 1].operand = value;
            }
            return list;
        }

        static IEnumerable<CodeInstruction> FuwaInstructions(IEnumerable<CodeInstruction> instructions, MethodBase original)
        {
            string path = original.DeclaringType.FullName + "|" + original.Name + "|";
            foreach (var instruction in instructions)
            {
                if (instruction.opcode == OpCodes.Ldstr && instruction.operand is string text &&
                    catalog.Fuwa.TryGetValue(path + Hash(text), out var value))
                    instruction.operand = value;
                yield return instruction;
            }
        }
#endif

        static string Hash(string text)
        {
            using (var sha = SHA256.Create())
                return BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(text))).Replace("-", "").ToLowerInvariant();
        }
    }
}
