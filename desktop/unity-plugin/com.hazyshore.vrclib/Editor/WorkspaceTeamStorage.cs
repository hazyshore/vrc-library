using System;
using System.IO;
using System.Linq;
using System.Collections.Generic;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [Serializable] internal sealed class WorkspaceMetaUndoEntry { public string guid; public WorkspaceMark value; public bool present; }
    [FilePath("Library/VrcLibrary/workspace-meta-undo.asset",FilePathAttribute.Location.ProjectFolder)]
    internal sealed class WorkspaceMetaUndoLedger : ScriptableSingleton<WorkspaceMetaUndoLedger>
    {
        public List<WorkspaceMetaUndoEntry> entries = new List<WorkspaceMetaUndoEntry>();
        internal void Persist() => Save(true);
    }
    internal static class WorkspaceTeamStorage
    {
        const string Begin = "\n[VRC-LIBRARY-WORKSPACE]", End = "[/VRC-LIBRARY-WORKSPACE]";
        internal static WorkspaceMark ReadFolder(string guid)
        {
            var importer = AssetImporter.GetAtPath(AssetDatabase.GUIDToAssetPath(guid)); if (!importer) return null;
            var text = importer.userData ?? ""; int start = text.IndexOf(Begin,StringComparison.Ordinal); if (start < 0) return null;
            int end = text.IndexOf(End,start,StringComparison.Ordinal); if (end < 0) return null;
            try { var mark = JsonUtility.FromJson<WorkspaceMark>(text.Substring(start + Begin.Length,end - start - Begin.Length)); if (mark != null) mark.key = guid; return mark; }
            catch (ArgumentException) { return null; }
        }
        internal static void WriteFolder(string guid, WorkspaceMark value)
        {
            var ledger = WorkspaceMetaUndoLedger.instance;
            var entry = ledger.entries.FirstOrDefault(e => e.guid == guid);
            if (entry == null)
            { var old = ReadFolder(guid); entry = new WorkspaceMetaUndoEntry { guid = guid, value = old, present = old != null }; ledger.entries.Add(entry); }
            Undo.RecordObject(ledger,"设置文件夹团队数据");
            entry.value = value?.Copy(); entry.present = value != null; ledger.Persist(); WriteRaw(guid,value);
        }
        static void WriteRaw(string guid, WorkspaceMark value)
        {
            string path = AssetDatabase.GUIDToAssetPath(guid); var importer = AssetImporter.GetAtPath(path); if (!importer || !AssetDatabase.IsValidFolder(path)) return;
            string text = importer.userData ?? ""; int start = text.IndexOf(Begin,StringComparison.Ordinal);
            if (start >= 0)
            {
                int end = text.IndexOf(End,start,StringComparison.Ordinal);
                if (end < 0) throw new IOException("文件夹的工作区 meta 数据不完整，拒绝覆盖：" + path);
                text = text.Remove(start,end + End.Length - start);
            }
            text += value == null ? "" : Begin + JsonUtility.ToJson(value) + End;
            if (text == (importer.userData ?? "")) return; // 编辑器里每次撤销都会走到这里，没变就不写 meta
            importer.userData = text;
            EditorUtility.SetDirty(importer); AssetDatabase.WriteImportSettingsIfDirty(path);
        }
        internal static void RestoreUndo()
        {
            var ledger = WorkspaceMetaUndoLedger.instance;
            foreach (var entry in ledger.entries) WriteRaw(entry.guid,entry.present ? entry.value : null);
            ledger.Persist();
        }
        internal static void MergeFoldersBack()
        {
            var data = WorkspaceAppearanceData.instance;
            foreach (var path in AssetDatabase.GetAllAssetPaths().Where(AssetDatabase.IsValidFolder))
            {
                var guid = AssetDatabase.AssetPathToGUID(path); var mark = ReadFolder(guid); if (mark == null) continue;
                data.folderMarks.RemoveAll(m => m.key == guid); data.folderMarks.Add(mark.Copy());
            }
            foreach (var empty in WorkspaceMetaUndoLedger.instance.entries.Where(e => !e.present)) data.folderMarks.RemoveAll(m => m.key == empty.guid);
        }
        internal static void MergeScenesBack()
        {
            var data = WorkspaceAppearanceData.instance;
            foreach (var component in Resources.FindObjectsOfTypeAll<WorkspaceSceneData>().Where(c => c && c.gameObject.scene.IsValid()))
                foreach (var mark in component.Export()) { data.objectMarks.RemoveAll(m => m.key == mark.key); data.objectMarks.Add(mark); }
        }
        internal static WorkspaceSceneData SceneData(Scene scene) => scene.IsValid() ? Resources.FindObjectsOfTypeAll<WorkspaceSceneData>().FirstOrDefault(c => c && c.gameObject.scene == scene) : null;
        internal static WorkspaceSceneData Create(Scene scene)
        {
            if (!scene.IsValid() || !scene.isLoaded || EditorApplication.isPlayingOrWillChangePlaymode) return null;
            var existing = SceneData(scene); if (existing) return existing;
            var go = new GameObject("VRC 素材库 · 工作区团队数据") { tag = "EditorOnly" };
            Undo.RegisterCreatedObjectUndo(go,"创建工作区团队数据"); SceneManager.MoveGameObjectToScene(go,scene);
            var component = Undo.AddComponent<WorkspaceSceneData>(go); var data = WorkspaceAppearanceData.instance;
            foreach (var mark in data.objectMarks.ToArray())
            {
                var obj = WorkspaceAppearanceStore.ResolveObject(mark.key); if (obj && obj.scene == scene) component.Put(mark.key,mark);
            }
            EditorSceneManager.MarkSceneDirty(scene); return component;
        }
    }
}
