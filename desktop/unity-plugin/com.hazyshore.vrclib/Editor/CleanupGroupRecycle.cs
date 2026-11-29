// 组回收先完整备份，再重新核对保留边界；中途失败恢复已移除文件，不留下半条引用链。
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static partial class TextureCleanup
    {
#if VRCLIB_CLEANUP_TESTS
        internal static Action TestAfterGroupBackup; // 仅临时测试 DLL 的故障注入；用户插件中不编译此分支。
#endif
        static bool SameSnapshot(TextureCleanupRow a, TextureCleanupRow b) => a.guid == b.guid && a.path == b.path && a.bytes == b.bytes && a.modified == b.modified && a.metaModified == b.metaModified;

        static TextureCleanupResult RecycleGroup(TextureCleanupReport prior, IEnumerable<string> chosen, TextureCleanupSettings settings, TextureCleanupReport fresh, bool interactive)
        {
            var wanted = new HashSet<string>(chosen);
            var selected = prior.rows.Where(r => r.candidate && wanted.Contains(r.guid)).ToList();
            var eligible = fresh.rows.Where(r => r.candidate).ToDictionary(r => r.guid);
            var result = new TextureCleanupResult();
            var stable = new List<TextureCleanupRow>();
            foreach (var old in selected)
            {
                if (eligible.TryGetValue(old.guid, out var row) && SameSnapshot(old, row)) stable.Add(row);
                else { result.skipped++; result.errors.Add(old.path + "：引用、保护或文件已变化，保留"); }
            }
            var safe = fresh.graph.SafeSelection(stable.Select(r => r.path));
            foreach (var row in stable.Where(r => !safe.Contains(r.path)))
            { result.skipped++; result.errors.Add(row.path + "：仍保留的文件在引用它，请补全关联组或保留此项"); }
            var plan = stable.Where(r => safe.Contains(r.path)).ToList();
            if (plan.Count == 0) return result;

            var batch = new TextureTrashBatch { atomicGroup = true, project = Project, time = DateTimeOffset.UtcNow.ToString("o"), id = DateTime.UtcNow.ToString("yyyyMMdd-HHmmss") + "-" + Guid.NewGuid().ToString("N") };
            var directory = Path.Combine(TrashRoot, batch.id);
            result.directory = directory;
            bool manifestSaved = false, deletionStarted = false;
            try
            {
                CheckTrashDirectory(directory);
                for (int i = 0; i < plan.Count; i++)
                {
                    var row = plan[i];
                    Progress("整组备份（尚未删除） " + (i + 1) + " / " + plan.Count + "：" + row.path, i, plan.Count, interactive);
                    var file = AssetFile(row.path); AssetFile(row.path + ".meta");
                    var backup = BackupFile(directory, row.path);
                    Directory.CreateDirectory(Path.GetDirectoryName(backup));
                    File.Copy(file, backup, false); File.Copy(file + ".meta", backup + ".meta", false);
                    batch.entries.Add(new TextureTrashEntry { path = row.path, guid = row.guid, imageHash = HashFile(backup), metaHash = HashFile(backup + ".meta"), state = "prepared" });
                }
                SaveBatch(directory, batch); // 一次写入全组 prepared；进程意外退出也能找回整组。
                manifestSaved = true;
#if VRCLIB_CLEANUP_TESTS
                TestAfterGroupBackup?.Invoke();
#endif
                for (int i = 0; i < batch.entries.Count; i++)
                {
                    var entry = batch.entries[i];
                    Progress("核对备份内容 " + (i + 1) + " / " + batch.entries.Count + "：" + entry.path, i, batch.entries.Count, interactive);
                    var file = AssetFile(entry.path); AssetFile(entry.path + ".meta");
                    if (HashFile(file) != entry.imageHash || HashFile(file + ".meta") != entry.metaHash) throw new IOException("备份期间文件内容改变，整组保留：" + entry.path);
                }
                AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport); // 备份期间外部新建/修改的引用文件也必须重新导入。
                var final = Scan(settings, interactive, prior.avatar, prior.avatarMode, prior.sceneMode, prior.allResources, true);
                if (!final.complete || final.sceneKey != prior.sceneKey) throw new IOException("备份后场景 / 扫描状态已变化，整组保留：" + final.error);
                var finalRows = final.rows.Where(r => r.candidate).ToDictionary(r => r.guid);
                if (plan.Any(r => !finalRows.TryGetValue(r.guid, out var row) || !SameSnapshot(r, row)) || final.graph.SafeSelection(plan.Select(r => r.path)).Count != plan.Count)
                    throw new IOException("备份期间出现新的保留引用或文件变化，整组未删除，请重新扫描");
                RequireEditMode();
                // 删除阶段不接受半途取消；失败立即回滚。停止导入，避免逐个文件触发重复导入。
                AssetDatabase.StartAssetEditing();
                try
                {
                    for (int i = 0; i < batch.entries.Count; i++)
                    {
                        var entry = batch.entries[i];
                        if (interactive) EditorUtility.DisplayProgressBar("整组回收（失败自动恢复）", (i + 1) + " / " + plan.Count + "：" + entry.path, (float)i / plan.Count);
                        deletionStarted = true; // DeleteAsset 返回 false 也可能已经移除了图片或 meta 的一部分。
                        if (!AssetDatabase.DeleteAsset(entry.path)) throw new IOException("Unity 未能移除资源，正在恢复整组：" + entry.path);
                        entry.state = "removed";
                    }
                }
                finally { AssetDatabase.StopAssetEditing(); }
                SaveBatch(directory, batch);
                result.done = plan.Count;
            }
            catch (Exception e)
            {
                result.errors.Add(e is OperationCanceledException ? "已取消整组回收" : e.Message);
                if (deletionStarted)
                {
                    try
                    {
                        var recovery = Restore(directory);
                        if (recovery.skipped > 0) result.errors.Add("自动恢复遇到冲突，请在回收记录恢复：" + string.Join("；", recovery.errors.Take(3)));
                        else result.errors.Add("本批已移除的文件已自动恢复，原引用链保留");
                    }
                    catch (Exception restoreError) { result.errors.Add("自动恢复未完成，请保留回收记录并恢复：" + restoreError.Message); }
                }
                else if (manifestSaved)
                {
                    foreach (var entry in batch.entries) entry.state = File.Exists(Path.Combine(Project, entry.path)) && File.Exists(Path.Combine(Project, entry.path) + ".meta") ? "restored" : "prepared";
                    try { SaveBatch(directory, batch); } catch (Exception saveError) { result.errors.Add("未删除源文件；回收记录更新失败：" + saveError.Message); }
                }
                result.done = deletionStarted ? batch.entries.Count(entry => !File.Exists(Path.Combine(Project, entry.path))) : 0;
                result.skipped = selected.Count - result.done;
            }
            finally { if (interactive) EditorUtility.ClearProgressBar(); AssetDatabase.Refresh(ImportAssetOptions.ForceSynchronousImport); }
            return result;
        }

        static bool CheckGroupRestore(TextureTrashBatch batch, string directory, TextureCleanupResult result)
        {
            var pending = batch.entries.Where(e => e.state != "restored").ToList();
            foreach (var entry in pending)
            {
                try
                {
                    if (!System.Text.RegularExpressions.Regex.IsMatch(entry.guid ?? "", "^[0-9a-f]{32}$")) throw new IOException("GUID 无效");
                    var file = AssetFile(entry.path); AssetFile(entry.path + ".meta");
                    var backup = BackupFile(directory, entry.path);
                    if (HashFile(backup) != entry.imageHash || HashFile(backup + ".meta") != entry.metaHash) throw new IOException("备份损坏");
                    var other = AssetDatabase.GUIDToAssetPath(entry.guid);
                    if (!string.IsNullOrEmpty(other) && other != entry.path) throw new IOException("GUID 冲突");
                    if ((File.Exists(file) && HashFile(file) != entry.imageHash) || (File.Exists(file + ".meta") && HashFile(file + ".meta") != entry.metaHash)) throw new IOException("原位置有不同内容，未覆盖");
                }
                catch (Exception e) { result.errors.Add(entry.path + "：整组恢复未执行，" + e.Message); }
            }
            if (result.errors.Count == 0) return true;
            result.skipped = pending.Count;
            return false;
        }
    }
}
