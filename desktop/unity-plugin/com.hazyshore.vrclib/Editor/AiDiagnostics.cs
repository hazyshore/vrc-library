// AI 改模 · 报错检查：桌面版发 aiScan 时收集 Console 里的错误和场景里的问题，写到 Library/VrcLibrary/ai-issues.json。
// 这里只收集，不调用 AI，也不改文件（都在桌面版 desktop/aifix*.go）。
using System;
using System.Collections.Generic;
using System.IO;
using System.Reflection;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class AiIssue { public string kind = "", message = "", stack = "", file = "", @object = ""; public int line; }
    [Serializable] internal sealed class AiIssueFile { public string scan = ""; public List<AiIssue> issues = new List<AiIssue>(); }

    internal static class AiDiagnostics
    {
        const int MaxIssues = 200, MaxText = 6000;
        // UnityEditor.LogEntry.mode 的错误位：Error、Assert、Fatal、AssetImportError、ScriptingError、ScriptCompileError、ScriptingException、ScriptingAssertion
        const int ErrorMask = 1 | 2 | 16 | 64 | 256 | 2048 | 131072 | 2097152;
        const int CompileError = 2048;
        const int ShowErrors = 1 << 9; // ConsoleFlags.LogLevelError：Console 窗口关掉错误显示时也要读得到
        static string FilePath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "ai-issues.json"));

        static string Clip(string text) => text == null ? "" : text.Length <= MaxText ? text : text.Substring(0, MaxText) + "…";

        internal static void Scan(string id)
        {
            var file = new AiIssueFile { scan = id ?? "" };
            try { Console(file.issues); }
            catch (Exception e) { Debug.LogWarning("[VRC 素材库] 读取 Console 失败：" + e.Message); }
            if (!EditorApplication.isPlayingOrWillChangePlaymode) Scenes(file.issues);
            var tmp = FilePath + ".tmp";
            File.WriteAllText(tmp, JsonUtility.ToJson(file));
            File.Copy(tmp, FilePath, true); File.Delete(tmp);
        }

        // UnityEditor.LogEntries 是内部接口，读法和 Console 窗口一样。
        internal static void Console(List<AiIssue> issues)
        {
            var assembly = typeof(EditorApplication).Assembly; var flags = BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic;
            var entries = assembly.GetType("UnityEditor.LogEntries"); var entryType = assembly.GetType("UnityEditor.LogEntry");
            var consoleFlags = entries.GetProperty("consoleFlags", flags); int saved = consoleFlags != null ? (int)consoleFlags.GetValue(null) : 0;
            var seen = new HashSet<string>(); var entry = Activator.CreateInstance(entryType); var read = entries.GetMethod("GetEntryInternal", flags);
            var message = entryType.GetField("message"); var fileField = entryType.GetField("file"); var lineField = entryType.GetField("line"); var mode = entryType.GetField("mode");
            try
            {
                consoleFlags?.SetValue(null, saved | ShowErrors);
                int count = (int)entries.GetMethod("StartGettingEntries", flags).Invoke(null, null);
                for (int i = 0; i < count && issues.Count < MaxIssues; i++)
                {
                    read.Invoke(null, new object[] { i, entry });
                    int bits = (int)mode.GetValue(entry); if ((bits & ErrorMask) == 0) continue;
                    var text = (string)message.GetValue(entry) ?? ""; if (!seen.Add(text)) continue;
                    int cut = text.IndexOf('\n');
                    issues.Add(new AiIssue
                    {
                        kind = (bits & CompileError) != 0 ? "compile" : "console", message = Clip(cut < 0 ? text : text.Substring(0, cut)), stack = Clip(cut < 0 ? "" : text.Substring(cut + 1)),
                        file = ((string)fileField.GetValue(entry) ?? "").Replace('\\', '/'), line = (int)lineField.GetValue(entry)
                    });
                }
            }
            finally
            {
                entries.GetMethod("EndGettingEntries", flags).Invoke(null, null);
                consoleFlags?.SetValue(null, saved);
            }
        }

        internal static void Scenes(List<AiIssue> issues)
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode) return;
            for (int i = 0; i < SceneManager.sceneCount; i++)
            {
                var scene = SceneManager.GetSceneAt(i); if (!scene.isLoaded) continue;
                foreach (var root in scene.GetRootGameObjects())
                {
                    foreach (var transform in root.GetComponentsInChildren<Transform>(true))
                    {
                        if (issues.Count >= MaxIssues) return;
                        string problem = WorkspaceHierarchyInsight.InspectProblem(transform.gameObject);
                        if (problem.Length == 0) continue;
                        issues.Add(new AiIssue { kind = "scene", message = problem, @object = scene.name + "/" + PathOf(transform) });
                    }
                }
            }
        }
        static string PathOf(Transform transform)
        {
            var path = transform.name;
            for (var p = transform.parent; p; p = p.parent) path = p.name + "/" + path;
            return path;
        }
    }
}
