using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using MCPForUnity.Editor.Helpers;
using Newtonsoft.Json.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;

namespace MCPForUnity.Editor.Tools
{
    // AI 改模会话使用。预检和实际写入都在 Unity 内核对。
    [McpForUnityTool("vrc_assembly")]
    public static class VrcAssembly
    {
        const int MaxItems = 20;
        const int MaxSearchResults = 80;
        const string MenuRoot = "开关（VRC素材库）";
        static readonly string Domain = Guid.NewGuid().ToString("N");
        static readonly HumanBodyBones[] MountBones = {
            HumanBodyBones.Head, HumanBodyBones.Chest, HumanBodyBones.Hips,
            HumanBodyBones.LeftHand, HumanBodyBones.RightHand,
            HumanBodyBones.LeftFoot, HumanBodyBones.RightFoot
        };

        class Entry
        {
            public string path, name, kind, mount, status, message;
            public bool menu;
            internal GameObject asset;
            internal Transform parent;
            internal bool setup;
        }

        public static object HandleCommand(JObject args)
        {
            if (EditorApplication.isPlayingOrWillChangePlaymode || EditorApplication.isCompiling ||
                PrefabStageUtility.GetCurrentPrefabStage() != null)
                return new ErrorResponse("请退出运行模式和 Prefab 编辑，并等待 Unity 编译完成");
            try
            {
                switch (args?.Value<string>("action"))
                {
                    case "catalog":
                        return Catalog(args.Value<string>("query") ?? "");
                    case "preview":
                        return Plan(args, false);
                    case "apply":
                        return Plan(args, true);
                    default:
                        return new ErrorResponse("未知的模型装配操作");
                }
            }
            catch (Exception ex)
            {
                McpLog.Error("[VrcAssembly] " + ex);
                return new ErrorResponse("模型装配出错：" + ex.GetBaseException().Message);
            }
        }

        static bool IsSceneAvatar(GameObject go) =>
            go != null && go.scene.IsValid() && go.scene.isLoaded && !EditorUtility.IsPersistent(go);

        static GameObject[] Avatars()
        {
            var descriptor = VrcAvatar.FindType(VrcAvatar.DescriptorType);
            if (descriptor != null)
            {
                var roots = UnityEngine.Object.FindObjectsOfType(descriptor).OfType<Component>()
                    .Select(c => c.gameObject).Where(IsSceneAvatar).Distinct().ToArray();
                if (roots.Length > 0) return roots;
            }
            return UnityEngine.Object.FindObjectsOfType<Animator>().Where(a => a.isHuman && a.transform.parent == null)
                .Select(a => a.gameObject).Where(IsSceneAvatar).ToArray();
        }

        static Transform Bone(GameObject avatar, HumanBodyBones bone)
        {
            var animator = avatar.GetComponent<Animator>();
            return animator != null && animator.isHuman ? animator.GetBoneTransform(bone) : null;
        }

        static bool PrefabPath(string path) =>
            !string.IsNullOrEmpty(path) && path.Length <= 1024 && path.StartsWith("Assets/", StringComparison.Ordinal) &&
            path.EndsWith(".prefab", StringComparison.OrdinalIgnoreCase) && !path.Contains("\\") &&
            path.Split('/').All(p => p.Length > 0 && p != "." && p != "..");

        static object Catalog(string query)
        {
            var words = query.Trim().Split(new[] { ' ' }, StringSplitOptions.RemoveEmptyEntries);
            var paths = AssetDatabase.FindAssets("t:Prefab", new[] { "Assets" })
                .Select(AssetDatabase.GUIDToAssetPath)
                .Where(p => PrefabPath(p) && words.All(w => p.IndexOf(w, StringComparison.OrdinalIgnoreCase) >= 0))
                .OrderBy(p => p, StringComparer.OrdinalIgnoreCase).Take(MaxSearchResults + 1).ToArray();
            var avatars = Avatars().Select(g => new
            {
                id = g.GetInstanceID(),
                name = g.name,
                scene = g.scene.name,
                path = VrcAvatar.PathOf(g.transform),
                bones = MountBones.Where(b => Bone(g, b) != null).Select(b => b.ToString()).ToArray()
            }).ToArray();
            return new SuccessResponse("已读取工程", new
            {
                avatars,
                prefabs = paths.Take(MaxSearchResults).Select(p => new { path = p, name = Path.GetFileNameWithoutExtension(p) }).ToArray(),
                more = paths.Length > MaxSearchResults
            });
        }

        static object Plan(JObject args, bool apply)
        {
            int id = args.Value<int?>("avatar") ?? 0;
            var avatar = Avatars().FirstOrDefault(g => g.GetInstanceID() == id);
            if (avatar == null) return new ErrorResponse("目标模型已变化，请刷新工程后重新选择");
            if (!(args["items"] is JArray items) || items.Count == 0 || items.Count > MaxItems || items.Any(x => !(x is JObject)))
                return new ErrorResponse("请选择 1～20 个 Prefab");
            bool addMenu = args.Value<bool?>("menu") == true;
            var existing = new HashSet<string>(avatar.GetComponentsInChildren<Transform>(true)
                .Where(t => t != avatar.transform && PrefabUtility.IsAnyPrefabInstanceRoot(t.gameObject))
                .Select(t => PrefabUtility.GetPrefabAssetPathOfNearestInstanceRoot(t.gameObject)), StringComparer.OrdinalIgnoreCase);
            var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            var entries = items.Cast<JObject>().Select(item => Prepare(avatar, item, existing, seen, addMenu)).ToArray();
            var snapshot = new JArray(Domain, id, avatar.scene.handle, VrcAvatar.PathOf(avatar.transform), addMenu);
            foreach (var e in entries)
                snapshot.Add(new JArray(e.path, e.kind, e.mount, e.status, e.message, e.setup, e.menu,
                    e.parent == null ? 0 : e.parent.GetInstanceID(),
                    e.asset == null ? "" : AssetDatabase.GetAssetDependencyHash(e.path).ToString()));
            string stamp = Hash128.Compute(snapshot.ToString(Newtonsoft.Json.Formatting.None)).ToString();
            if (!apply) return new SuccessResponse("预检完成", new { stamp, entries });
            if (args.Value<string>("stamp") != stamp)
                return new ErrorResponse("预检后模型或素材发生变化，请重新预检");
            if (!entries.Any(e => e.status == "ready"))
                return new ErrorResponse("当前没有可装配的素材");
            return Apply(avatar, entries);
        }

        static Entry Prepare(GameObject avatar, JObject item, HashSet<string> existing, HashSet<string> seen, bool addMenu)
        {
            var path = item.Value<string>("path") ?? "";
            var e = new Entry { path = path, name = Path.GetFileNameWithoutExtension(path), kind = item.Value<string>("kind"),
                mount = item.Value<string>("mount") ?? "", status = "blocked" };
            if (!PrefabPath(path) || (e.asset = AssetDatabase.LoadAssetAtPath<GameObject>(path)) == null)
                return Block(e, "Prefab 不在 Assets 中或已移走");
            var descriptor = VrcAvatar.FindType(VrcAvatar.DescriptorType);
            if (descriptor != null && e.asset.GetComponentInChildren(descriptor, true) != null)
                return Block(e, "这是完整模型，请选择衣服或配件的 Prefab");
            if (existing.Contains(path) || !seen.Add(path))
            {
                e.status = "skipped";
                e.message = "目标下已有同源 Prefab，或本次清单中重复";
                return e;
            }
            var components = e.asset.GetComponentsInChildren<Component>(true).Where(c => c != null)
                .Select(c => c.GetType().Name).ToArray();
            bool hasMerge = components.Contains("ModularAvatarMergeArmature");
            bool hasProxy = components.Contains("ModularAvatarBoneProxy");
            e.parent = avatar.transform;
            if (e.kind == "outfit")
            {
                if (!hasMerge)
                {
                    if (VrcAvatar.FindSetupOutfit() == null)
                        return Block(e, "需要工程里安装支持 Setup Outfit 的 Modular Avatar");
                    if (Bone(avatar, HumanBodyBones.Hips) == null ||
                        !e.asset.GetComponentsInChildren<Transform>(true).Any(t =>
                            t.name.IndexOf("hips", StringComparison.OrdinalIgnoreCase) >= 0))
                        return Block(e, "没有找到可自动匹配的 Hips，需在 Unity 中手动检查骨架");
                    e.setup = true;
                }
                e.message = hasMerge ? "保留 Prefab 已有的骨架合并设置" : "运行 Modular Avatar Setup Outfit";
            }
            else if (e.kind == "accessory")
            {
                if (e.mount != "")
                {
                    if (hasMerge || hasProxy)
                        return Block(e, "Prefab 已有 MA 挂接设置，请选择模型根节点以保留它");
                    if (!Enum.TryParse(e.mount, out HumanBodyBones bone) || !MountBones.Contains(bone) ||
                        (e.parent = Bone(avatar, bone)) == null)
                        return Block(e, "这个模型没有所选挂点");
                }
                e.message = e.mount == "" ? "放到模型根节点" : "挂到 " + e.mount;
            }
            else return Block(e, "请选择穿戴或配件");

            bool hasMenu = components.Any(c => c == "ModularAvatarMenuItem" || c == "ModularAvatarMenuInstaller" ||
                c == "ModularAvatarObjectToggle");
            if (addMenu && !hasMenu && (VrcAvatar.MaType("ModularAvatarMenuItem") == null ||
                VrcAvatar.MaType("ModularAvatarMenuInstaller") == null || VrcAvatar.MaType("ModularAvatarObjectToggle") == null))
                return Block(e, "添加菜单开关需要支持该功能的 Modular Avatar");
            e.menu = addMenu && !hasMenu;
            if (e.menu) e.message += "，添加独立开关";
            else if (addMenu && hasMenu) e.message += "，保留原有菜单";
            e.status = "ready";
            return e;
        }

        static Entry Block(Entry entry, string message)
        {
            entry.message = message;
            return entry;
        }

        static void NeedSuccess(object result)
        {
            if (result is ErrorResponse error) throw new InvalidOperationException(error.Error);
        }

        static object Apply(GameObject avatar, Entry[] entries)
        {
            const string undoName = "VRC 素材库 · 模型装配";
            Undo.IncrementCurrentGroup();
            int batch = Undo.GetCurrentGroup();
            Undo.SetCurrentGroupName(undoName);
            int applied = 0;
            foreach (var e in entries.Where(x => x.status == "ready"))
            {
                Undo.IncrementCurrentGroup();
                int group = Undo.GetCurrentGroup();
                try
                {
                    string name = GameObjectUtility.GetUniqueNameForSibling(e.parent, e.asset.name.Replace('/', '／'));
                    var go = VrcAvatar.PlacePrefab(e.asset, e.parent, e.kind == "accessory");
                    if (go == null) throw new InvalidOperationException("Unity 无法放入这个 Prefab");
                    Undo.RecordObject(go, undoName);
                    go.name = name;
                    if (e.setup) NeedSuccess(VrcAvatar.SetupOutfit(avatar, go.transform));
                    if (e.menu)
                    {
                        string label = go.name.Length > 32 ? go.name.Substring(0, 32) : go.name;
                        var parent = avatar.transform.Find(MenuRoot);
                        if (parent != null) label = GameObjectUtility.GetUniqueNameForSibling(parent, label);
                        string path = VrcAvatar.RelPath(avatar.transform, go.transform);
                        if (avatar.transform.Find(path) != go.transform)
                            throw new InvalidOperationException("挂点的名称路径不唯一，无法安全创建开关");
                        NeedSuccess(VrcAvatar.AddToggle(avatar, new JObject
                        {
                            ["name"] = label,
                            ["objects"] = new JArray(path),
                            ["default_on"] = go.activeSelf
                        }));
                    }
                    e.status = "done";
                    applied++;
                }
                catch (Exception ex)
                {
                    Undo.FlushUndoRecordObjects();
                    Undo.RevertAllDownToGroup(group);
                    e.status = "failed";
                    e.message = ex.GetBaseException().Message;
                }
            }
            Undo.FlushUndoRecordObjects();
            Undo.CollapseUndoOperations(batch);
            Undo.IncrementCurrentGroup();
            object report = null;
            if (applied > 0)
            {
                EditorSceneManager.MarkSceneDirty(avatar.scene);
                try
                {
                    if (VrcAvatar.Check(avatar) is SuccessResponse check)
                        report = new { summary = check.Message, data = check.Data };
                }
                catch (Exception ex) { McpLog.Error("[VrcAssembly] 装配后检查：" + ex.Message); }
            }
            return new SuccessResponse("装配完成", new { entries, applied, report });
        }
    }
}
