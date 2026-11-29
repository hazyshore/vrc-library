using System;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PluginLocalizationWindow : EditorWindow
    {
        string error;

        [MenuItem("VRC 素材库/插件汉化", priority = 7)]
        static void Open()
        {
            var window = GetWindow<PluginLocalizationWindow>("插件汉化");
            window.minSize = new Vector2(440, 285);
        }

        void OnGUI()
        {
            using (new EditorGUILayout.VerticalScope(EditorStyles.inspectorDefaultMargins))
            {
                EditorGUILayout.Space();
                bool available = PluginLocalization.HarmonyAvailable;
                foreach (var target in PluginLocalization.Targets)
                {
                    bool installed = PluginLocalization.Installed(target);
                    bool enabled = PluginLocalization.IsEnabled(target);
                    bool preparing = PluginLocalization.IsPreparing(target);
                    using (new EditorGUILayout.HorizontalScope(EditorStyles.helpBox))
                    {
                        EditorGUILayout.LabelField(target.Label, EditorStyles.boldLabel);
                        EditorGUILayout.LabelField(!installed ? "未安装" : preparing ? "正在启用" : enabled ? "简体中文" : "原语言",
                            EditorStyles.miniLabel, GUILayout.Width(63));
                        using (new EditorGUI.DisabledScope(!installed || !available))
                        {
                            if (GUILayout.Button(enabled || preparing ? "恢复原语言" : "启用中文", GUILayout.Width(91)))
                            {
                                error = null;
                                SetLanguage(target, !enabled && !preparing);
                            }
                        }
                    }
                }

                EditorGUILayout.Space();
                using (new EditorGUI.DisabledScope(!available || !PluginLocalization.Targets.Any(t =>
                    PluginLocalization.Installed(t) && !PluginLocalization.IsEnabled(t) && !PluginLocalization.IsPreparing(t))))
                {
                    if (GUILayout.Button("为已安装插件启用中文"))
                    {
                        error = null;
                        foreach (var target in PluginLocalization.Targets.Where(PluginLocalization.Installed))
                            SetLanguage(target, true);
                    }
                }
                EditorGUILayout.Space();
                if (!available)
                    EditorGUILayout.HelpBox("未加载 Harmony。请确认 VRChat SDK 已在当前工程中正常加载。", MessageType.Warning);
                if (!string.IsNullOrEmpty(error))
                    EditorGUILayout.HelpBox(error.TrimEnd(), MessageType.Error);
                if (!string.IsNullOrEmpty(PluginLocalization.AvaPoError))
                    EditorGUILayout.HelpBox(PluginLocalization.AvaPoError, MessageType.Error);
            }
        }

        void SetLanguage(PluginLocalization.Target target, bool enabled)
        {
            try { PluginLocalization.SetEnabled(target, enabled); }
            catch (Exception e) { error += target.Label + "：" + e.GetBaseException().Message + "\n"; }
        }
    }
}
