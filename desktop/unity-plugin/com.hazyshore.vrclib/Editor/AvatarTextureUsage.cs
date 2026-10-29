// 参考 lilAvatarUtils 的「选定 Avatar → 追踪对象引用」思路，独立实现，只读且不依赖该插件。
// https://github.com/lilxyzw/lilAvatarUtils （核对版本 2.1.2）
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class AvatarTextureUsage
    {
        public readonly HashSet<Texture> textures = new HashSet<Texture>();
        public readonly HashSet<string> paths = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        static readonly HashSet<string> Metadata = new HashSet<string> { "m_GameObject", "m_Script", "m_CorrespondingSourceObject", "m_PrefabInstance", "m_PrefabAsset" };

        static bool EditorOnly(Transform t)
        {
            for (; t != null; t = t.parent) if (t.CompareTag("EditorOnly")) return true;
            return false;
        }
        internal static AvatarTextureUsage Collect(GameObject avatar)
        {
            if (avatar == null || EditorOnly(avatar.transform)) throw new IOException("请选择有效的 Avatar 根物体（不能是 EditorOnly）");
            var result = new AvatarTextureUsage();
            var pending = new Queue<UnityEngine.Object>();
            var visited = new HashSet<int>();
            Action<UnityEngine.Object> add = o => { if (o != null) pending.Enqueue(o); };
            // 非激活对象也可能由动画启用；不能只看当前显示的衣服。
            foreach (var component in avatar.GetComponentsInChildren<Component>(true)) add(component);
            while (pending.Count > 0)
            {
                var o = pending.Dequeue();
                if (o == null || !visited.Add(o.GetInstanceID())) continue;
                if (o is Component c && EditorOnly(c.transform)) continue;
                if (o is Texture texture)
                {
                    result.textures.Add(texture);
                    var p = AssetDatabase.GetAssetPath(texture);
                    if (!string.IsNullOrEmpty(p)) result.paths.Add(p);
                    if (texture is CustomRenderTexture crt) { add(crt.material); add(crt.initializationMaterial); }
                    continue;
                }
                // 不沿父物体、Prefab 源对象或约束 Transform 走到场景中的其他 Avatar。
                if (o is GameObject linked)
                {
                    // 显式引用的 Prefab（工具可能据此生成部件）保留其依赖；场景 GameObject 不扩散到兄弟模型。
                    if (EditorUtility.IsPersistent(linked)) result.paths.UnionWith(AssetDatabase.GetDependencies(AssetDatabase.GetAssetPath(linked), true));
                    continue;
                }
                if (o is Transform || o is Mesh || o is Shader || o is TextAsset || o is UnityEditor.Animations.AnimatorTransitionBase) continue;
                if (o is Material material)
                {
                    // 有效属性通过子材质读取，覆盖值不会把父材质已被替换的贴图也算进来。
                    var effective = new HashSet<string>(material.GetTexturePropertyNames());
                    foreach (var name in effective) add(material.GetTexture(name));
                    // 也保留材质里仍存着的旧属性槽；按最近的材质优先，避免父链重复或覆盖。
                    var chain = new HashSet<int>();
                    for (var current = material; current != null && chain.Add(current.GetInstanceID()); current = current.parent)
                    {
                        using (var serialized = new SerializedObject(current))
                        {
                            var entries = serialized.FindProperty("m_SavedProperties.m_TexEnvs");
                            if (entries == null || !entries.isArray) continue;
                            for (int i = 0; i < entries.arraySize; i++)
                            {
                                var entry = entries.GetArrayElementAtIndex(i);
                                var key = entry.FindPropertyRelative("first");
                                var value = entry.FindPropertyRelative("second.m_Texture");
                                if (key != null && value != null && effective.Add(key.stringValue)) add(value.objectReferenceValue);
                            }
                        }
                    }
                    continue;
                }
                if (o is Sprite sprite) { add(sprite.texture); continue; }
                // 组件字段（含 MA 等工具的控制器引用）、参数菜单图标、Animator、动画换图等。
                using (var serialized = new SerializedObject(o))
                using (var property = serialized.GetIterator())
                {
                    bool children = true;
                    while (property.Next(children))
                    {
                        children = property.propertyType != SerializedPropertyType.String;
                        if (property.propertyType == SerializedPropertyType.ObjectReference && !Metadata.Contains(property.name)) add(property.objectReferenceValue);
                    }
                }
            }
            // Sprite 的附加贴图、导入器依赖也保留；生成/内置纹理没有 Assets 源文件，不参与删除。
            foreach (var path in result.paths.ToArray()) result.paths.UnionWith(AssetDatabase.GetDependencies(path, true));
            return result;
        }
    }
}
