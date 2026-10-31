using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 仅在用户显式创建的 EditorOnly 数据根物体上使用；不自动添加到 Avatar。
    [AddComponentMenu("VRC 素材库/工作区团队数据")]
    public sealed class WorkspaceSceneData : MonoBehaviour
    {
        [SerializeField] string sceneGuid;
        [SerializeField] List<WorkspaceMark> marks = new List<WorkspaceMark>();
        internal IEnumerable<WorkspaceMark> Export()
        {
            var current = AssetDatabase.AssetPathToGUID(gameObject.scene.path);
            foreach (var mark in marks) { var copy = mark.Copy(); if (!string.IsNullOrEmpty(sceneGuid)) copy.key = copy.key.Replace(sceneGuid,current); yield return copy; }
        }
        internal WorkspaceMark Find(string key)
        {
            var own = marks.FirstOrDefault(m => m.key == key); if (own != null) return own;
            if (string.IsNullOrEmpty(sceneGuid) || !GlobalObjectId.TryParse(key,out var id)) return null;
            var old = marks.FirstOrDefault(m => m.key == key.Replace(id.assetGUID.ToString(),sceneGuid));
            if (old == null) return null; var copy = old.Copy(); copy.key = key; return copy;
        }
        internal void Put(string key, WorkspaceMark value)
        {
            string guid = AssetDatabase.AssetPathToGUID(gameObject.scene.path);
            if (!string.IsNullOrEmpty(sceneGuid) && guid != sceneGuid)
                foreach (var mark in marks) mark.key = mark.key.Replace(sceneGuid,guid);
            sceneGuid = guid; marks.RemoveAll(m => m.key == key);
            if (value != null) { var copy = value.Copy(); copy.key = key; marks.Add(copy); }
        }
    }
}
