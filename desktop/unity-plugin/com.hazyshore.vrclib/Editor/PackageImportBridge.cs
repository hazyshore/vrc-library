using System;
using System.Diagnostics;
using System.IO;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 每个 Unity 实例只读自己工程的请求目录，避免多个编辑器同时打开时把包交给别的工程。
    [InitializeOnLoad]
    internal static class PackageImportBridge
    {
        [Serializable] sealed class Request
        {
            public string project = "", packagePath = "";
            public string[] packagePaths;
            public long expires = 0;
        }

        [Serializable] sealed class Reply
        {
            public int pid;
            public string error = "";
        }

        static readonly string Project = Path.GetFullPath(Path.Combine(Application.dataPath, ".."));
        static readonly string Inbox = Path.Combine(Project, "Library", "VrcLibrary", "imports");
        const string PendingKey = "VrcLibrary.PendingPackageImports";
        static string active = "";
        static double activeSince, nextCheck;

        [Serializable] sealed class Queue { public string[] paths; }

        static PackageImportBridge()
        {
            EditorApplication.update += Tick;
            AssetDatabase.importPackageCompleted += Finish;
            AssetDatabase.importPackageCancelled += Finish;
            AssetDatabase.importPackageFailed += (name, error) => Finish(name);
        }

        static void Tick()
        {
            if (EditorApplication.timeSinceStartup < nextCheck) return;
            nextCheck = EditorApplication.timeSinceStartup + 1;
            Check();
        }

        static bool HasImportWindow()
        {
            foreach (var window in Resources.FindObjectsOfTypeAll<EditorWindow>())
                if (window != null && window.GetType().FullName == "UnityEditor.PackageImport") return true;
            return false;
        }

        internal static void Check()
        {
            if (EditorApplication.isCompiling || EditorApplication.isUpdating) return;
            try
            {
                if (active.Length != 0)
                {
                    // Unity 的右上角关闭、Nothing to import 的 OK 等路径可能没有结束回调。
                    // 只在编辑器空闲且导入窗口确实消失后恢复，不能打断仍打开的确认框。
                    if (HasImportWindow()) { activeSince = EditorApplication.timeSinceStartup; return; }
                    if (EditorApplication.timeSinceStartup - activeSince < 3) return;
                    active = "";
                }
                var files = Directory.Exists(Inbox) ? Directory.GetFiles(Inbox, "import-*.request") : Array.Empty<string>();
                if (files.Length == 0 && SessionState.GetString(PendingKey, "").Length == 0) return;
                if (HasImportWindow()) return; // 包括手动打开的窗口和脚本重载前留下的窗口
                if (!EditorApplication.isPlayingOrWillChangePlaymode && StartNext()) return;
                foreach (var file in files)
                {
                    var claimed = file + ".claimed";
                    try { File.Move(file, claimed); }
                    catch (IOException) { continue; } // 桌面端已经撤回请求
                    Dispatch(file, claimed);
                    break;
                }
            }
            catch (Exception e)
            {
                UnityEngine.Debug.LogWarning("[VRC 素材库] 读取导入请求失败：" + e.Message);
            }
        }

        static void Dispatch(string file, string claimed)
        {
            var reply = new Reply();
            using (var process = Process.GetCurrentProcess()) reply.pid = process.Id;
            try
            {
                var req = JsonUtility.FromJson<Request>(File.ReadAllText(claimed));
                if (req == null || req.expires <= DateTimeOffset.UtcNow.ToUnixTimeMilliseconds()) return;
                if (string.IsNullOrEmpty(req.project) || !string.Equals(Path.GetFullPath(req.project), Project, StringComparison.OrdinalIgnoreCase))
                    throw new InvalidOperationException("导入目标与当前 Unity 工程不一致");
                if (EditorApplication.isPlayingOrWillChangePlaymode)
                    throw new InvalidOperationException("请先退出目标 Unity 工程的运行模式，再导入素材");
                var paths = req.packagePaths ?? new[] { req.packagePath };
                if (paths.Length == 0 || paths.Length > 64)
                    throw new InvalidOperationException("导入的包数量不正确");
                foreach (var path in paths) Validate(path);
                if (SessionState.GetString(PendingKey, "").Length != 0)
                    throw new InvalidOperationException("这个工程还有待导入的包，请先处理现有队列");
                SaveQueue(paths);
                try { StartNext(); }
                catch { SessionState.EraseString(PendingKey); throw; }
            }
            catch (Exception e) { reply.error = e.Message; }
            finally
            {
                File.Delete(claimed);
            }
            var tmp = file + ".reply.tmp";
            File.WriteAllText(tmp, JsonUtility.ToJson(reply));
            File.Move(tmp, file + ".reply");
        }

        static void Validate(string path)
        {
            if (string.IsNullOrEmpty(path) || !Path.IsPathRooted(path) ||
                !string.Equals(Path.GetExtension(path), ".unitypackage", StringComparison.OrdinalIgnoreCase) || !File.Exists(path))
                throw new FileNotFoundException("下载的 unitypackage 文件不存在", path);
        }

        static void SaveQueue(string[] paths)
        {
            if (paths.Length == 0) SessionState.EraseString(PendingKey);
            else SessionState.SetString(PendingKey, JsonUtility.ToJson(new Queue { paths = paths }));
        }

        static bool StartNext()
        {
            var json = SessionState.GetString(PendingKey, "");
            if (json.Length == 0) return false;
            var paths = JsonUtility.FromJson<Queue>(json).paths;
            var remaining = new string[paths.Length - 1];
            Array.Copy(paths, 1, remaining, 0, remaining.Length);
            SaveQueue(remaining); // 先记下余下的包，脚本重新加载后仍会继续
            Validate(paths[0]);
            active = Path.GetFileNameWithoutExtension(paths[0]);
            activeSince = EditorApplication.timeSinceStartup;
            try { AssetDatabase.ImportPackage(paths[0], true); activeSince = EditorApplication.timeSinceStartup; }
            catch { active = ""; throw; }
            return true;
        }

        static void Finish(string name)
        {
            var file = Path.GetFileName(name);
            if (string.Equals(file, active, StringComparison.OrdinalIgnoreCase) ||
                string.Equals(file, active + ".unitypackage", StringComparison.OrdinalIgnoreCase))
                active = "";
        }
    }
}
