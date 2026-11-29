// 桌面版「Unity 工程 → 管理 → 工程瘦身」：桌面版写请求（request.json，ModInfo.cs 每秒看一次），这里扫描并把结果写给桌面版看
// （Library/VrcLibrary/cleanup.json）。桌面版里只看和选；回收时由这里弹 Unity 的确认框，用户在 Unity 里点确定才会删，
// 之后照旧走 TextureCleanup.Recycle：重新扫描、整批备份、核对引用边界，失败整组恢复。保护目录和恢复仍在 Unity 窗口里做。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class BridgeRow
    {
        public string path, guid, kind, reason;
        public long bytes;
        public int group, groupSize;
        public bool candidate, sceneUsed;
        public int[] deps; // 这个候选直接引用的其它候选（rows 里的序号），桌面版用来按最终选择算哪些会因为未选的引用者而保留
    }
    [Serializable] internal sealed class BridgeState
    {
        public string id = "", state = "", error = "", scenes = "", trash = "", resultDir = "";
        public long time;
        public int groupCount, done, skipped;
        public List<string> folders = new List<string>(), errors = new List<string>();
        public List<BridgeRow> rows = new List<BridgeRow>();
    }

    internal static class CleanupBridge
    {
        static TextureCleanupReport last; // 最近一次由桌面版发起的扫描；Unity 重新加载后就没了，要重新扫描
        static string lastId = "";
        static BridgeState current = new BridgeState();
        internal static BridgeState Current => current;
        internal static string StatePath => Path.GetFullPath(Path.Combine(Application.dataPath, "..", "Library", "VrcLibrary", "cleanup.json"));
        // 确认框：测试里换成直接返回结果（批处理模式下 Unity 的对话框一律当取消）
        internal static Func<string, string, bool> Confirm = (title, text) => EditorUtility.DisplayDialog(title, text, "重新检查并回收", "取消");

        static void Save(BridgeState s)
        {
            current = s;
            s.time = DateTimeOffset.UtcNow.ToUnixTimeSeconds();
            var file = StatePath;
            Directory.CreateDirectory(Path.GetDirectoryName(file));
            var tmp = file + ".tmp";
            File.WriteAllText(tmp, JsonUtility.ToJson(s), new UTF8Encoding(false));
            // 桌面版每秒读一次这个文件：正好在读时替换会被 Windows 拒绝（「无法删除要被替换的文件」），稍等再试
            for (int i = 0; ; i++)
            {
                try { if (File.Exists(file)) File.Replace(tmp, file, null); else File.Move(tmp, file); return; }
                catch (IOException) when (i < 40) { System.Threading.Thread.Sleep(50); }
                catch (UnauthorizedAccessException) when (i < 40) { System.Threading.Thread.Sleep(50); }
            }
        }

        // Unity 重新加载（编译、重开工程）时，上次没做完的扫描 / 回收不会再继续了：改成错误，免得桌面版一直显示「正在扫描」
        [InitializeOnLoadMethod]
        static void ResetUnfinished()
        {
            try
            {
                if (!File.Exists(StatePath)) return;
                var s = JsonUtility.FromJson<BridgeState>(File.ReadAllText(StatePath));
                if (s != null && (s.state == "scanning" || s.state == "confirming" || s.state == "recycling"))
                    Save(new BridgeState { id = s.id, state = "error", trash = s.trash, error = "Unity 重新加载过，上一次" + (s.state == "scanning" ? "扫描" : "回收") + "没有完成，请重新扫描" });
            }
            catch (Exception e) { Debug.LogWarning("[VRC 素材库] 读工程瘦身状态失败：" + e.Message); }
        }

        internal static void Handle(DesktopRequest req)
        {
            // 直接在读请求的这次 EditorApplication.update 里做：放进 delayCall 的话，Unity 在后台时一直不执行（实测）
            if (req.action == "cleanupScan")
            {
                Save(new BridgeState { id = req.id, state = "scanning" });
                RunScan(req.id);
            }
            else if (req.action == "cleanupRecycle" && PrepareRecycle(req.id, req.guids ?? new List<string>()))
                RunRecycle(req.id, req.guids);
        }

        internal static void RunScan(string id)
        {
            var s = new BridgeState { id = id, trash = TextureCleanup.TrashRoot };
            try
            {
                var settings = TextureCleanup.LoadSettings();
                s.folders = settings.folders.Where(f => f.enabled).Select(f => f.path).ToList();
                var report = TextureCleanup.Scan(settings, !Application.isBatchMode, null, false, true, true, true);
                if (!report.complete) throw new IOException(report.error);
                last = report; lastId = id;
                CleanupMarks.Set(report);
                s.scenes = report.sceneNames; s.groupCount = report.groupCount;
                var index = new Dictionary<string, int>(StringComparer.OrdinalIgnoreCase);
                for (int i = 0; i < report.rows.Count; i++) index[report.rows[i].path] = i;
                foreach (var r in report.rows)
                {
                    var row = new BridgeRow { path = r.path, guid = r.guid, kind = r.kind, reason = r.reason, bytes = r.bytes, group = r.groupId, groupSize = r.groupSize, candidate = r.candidate, sceneUsed = r.sceneUsed };
                    if (r.candidate && report.graph != null && report.graph.edges.TryGetValue(r.path, out var deps))
                        row.deps = deps.Where(d => index.TryGetValue(d, out var j) && report.rows[j].candidate).Select(d => index[d]).Distinct().ToArray();
                    s.rows.Add(row);
                }
                s.state = "done";
            }
            catch (Exception e) { last = null; s.state = "error"; s.error = e.Message; }
            finally { EditorUtility.ClearProgressBar(); }
            Save(s);
        }

        // 回收前：这次扫描还在不在。不在就写错误让桌面版提示重新扫描；在就写「等 Unity 里确认」
        internal static bool PrepareRecycle(string id, List<string> guids)
        {
            if (last == null || lastId != id || !last.complete)
            {
                Save(new BridgeState { id = id, state = "error", trash = TextureCleanup.TrashRoot, error = "这次扫描结果在 Unity 里已经没有了（Unity 重新加载过，或已经回收过），请在桌面版里重新扫描" });
                return false;
            }
            Save(new BridgeState { id = id, state = "confirming", trash = TextureCleanup.TrashRoot });
            return true;
        }

        internal static void RunRecycle(string id, List<string> guids)
        {
            var result = new BridgeState { id = id, trash = TextureCleanup.TrashRoot };
            if (last == null || lastId != id) { result.state = "error"; result.error = "扫描结果已失效，请重新扫描"; Save(result); return; }
            var report = last;
            var wanted = new HashSet<string>(guids);
            var picked = report.rows.Where(r => r.candidate && wanted.Contains(r.guid)).ToList();
            var safe = report.graph != null ? report.graph.SafeSelection(picked.Select(r => r.path)) : new HashSet<string>(picked.Select(r => r.path));
            var bytes = picked.Where(r => safe.Contains(r.path)).Sum(r => r.bytes);
            // 确认在 Unity 里做（用户定的：桌面版里看和选，Unity 里确认）
            var ok = Confirm("回收所选资源（来自桌面版）",
                "桌面版里选了 " + picked.Count + " 项，按当前引用边界可回收 " + safe.Count + " 项，约 " + EditorUtility.FormatBytes(bytes) + "。按场景「" + report.sceneNames + "」重新检查；场景 / 保护根、仍保留的文件所引用的项和已变化的文件都会保留。\n\n"
                + "整批源文件与 .meta 先备份、再次检查后才回收；中途失败自动恢复。可以在 Unity 菜单「VRC 素材库 → 工程瘦身」窗口底部恢复整组。\n\n回收区：" + TextureCleanup.TrashRoot);
            if (!ok) { result.state = "canceled"; Save(result); return; }
            Save(new BridgeState { id = id, state = "recycling", trash = TextureCleanup.TrashRoot });
            try
            {
                var r = TextureCleanup.Recycle(report, guids, TextureCleanup.LoadSettings(), !Application.isBatchMode);
                result.state = "recycled"; result.done = r.done; result.skipped = r.skipped; result.errors = r.errors; result.resultDir = r.directory ?? "";
            }
            catch (Exception e) { result.state = "error"; result.error = "没有回收：" + e.Message; }
            finally { EditorUtility.ClearProgressBar(); }
            last = null; // 回收后引用变了，要重新扫描
            Save(result);
        }
    }
}
