using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using nadena.dev.ndmf;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.Dynamics;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3.Dynamics.PhysBone.Components;
using Object = UnityEngine.Object;

public static class PhysBoneMergeProbe
{
    static Type tool;
    const BindingFlags HiddenStatic = BindingFlags.Static | BindingFlags.NonPublic;

    static GameObject Child(string name, Transform parent)
    {
        var go = new GameObject(name);
        go.transform.SetParent(parent, false);
        return go;
    }

    static VRCPhysBone Bone(string name, Transform parent, float pull)
    {
        var go = Child(name, parent);
        Child("Tip", go.transform).transform.localPosition = Vector3.up;
        var bone = go.AddComponent<VRCPhysBone>();
        bone.pull = pull;
        bone.multiChildType = VRCPhysBoneBase.MultiChildType.Ignore;
        bone.allowGrabbing = VRCPhysBoneBase.AdvancedBool.False;
        bone.allowPosing = VRCPhysBoneBase.AdvancedBool.False;
        return bone;
    }

    static object Scan(GameObject scope)
    {
        var plan = tool.GetMethod("Scan", HiddenStatic).Invoke(null, new object[] { scope });
        Require(Field<string>(plan, "Error") == null, Field<string>(plan, "Error"));
        return plan;
    }

    static T Field<T>(object target, string name) => (T)target.GetType().GetField(name).GetValue(target);
    static object[] Groups(object plan) => Field<IEnumerable>(plan, "Groups").Cast<object>().ToArray();
    static string Key(object group) => (string)group.GetType().GetProperty("Key").GetValue(group);

    static void Require(bool condition, string message)
    {
        if (!condition) throw new Exception(message);
        Debug.Log("PHYSBONE_CHECK " + message);
    }

    public static void Run()
    {
        try
        {
            EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
            tool = Type.GetType("Hazyshore.VrcLibrary.Editor.PhysBoneMerge, Hazyshore.VrcLibrary.Editor", true);
            var avatar = new GameObject("Avatar");
            var descriptor = avatar.AddComponent<VRCAvatarDescriptor>();
            var clothes = Child("Clothes", avatar.transform);
            var hair = Child("Hair", avatar.transform);
            var a = Bone("A", clothes.transform, 0.2f);
            var b = Bone("B", clothes.transform, 0.2f);
            var different = Bone("Different pull", clothes.transform, 0.4f);
            var curve = Bone("Different curve", clothes.transform, 0.2f);
            curve.pullCurve = AnimationCurve.Linear(0, 0.2f, 1, 0.8f);
            var animated = Bone("Animated active", clothes.transform, 0.2f);
            var parameter = Bone("Parameter", clothes.transform, 0.2f);
            parameter.parameter = "Independent";
            Bone("Hair A", hair.transform, 0.2f);
            Bone("Hair B", hair.transform, 0.2f);
            var grabbedA = Bone("Grab A", hair.transform, 0.4f);
            var grabbedB = Bone("Grab B", hair.transform, 0.4f);
            grabbedA.allowGrabbing = grabbedB.allowGrabbing = VRCPhysBoneBase.AdvancedBool.True;
            var inactive = Bone("Disabled", clothes.transform, 0.2f);
            inactive.enabled = false;
            var collision = Bone("Different collider", clothes.transform, 0.2f);
            collision.colliders.Add(Child("Collider", avatar.transform).AddComponent<VRCPhysBoneCollider>());

            var clip = new AnimationClip();
            AnimationUtility.SetEditorCurve(clip, EditorCurveBinding.FloatCurve("Clothes/Animated active", typeof(GameObject), "m_IsActive"),
                AnimationCurve.Constant(0, 1, 0));
            AssetDatabase.CreateAsset(clip, AssetDatabase.GenerateUniqueAssetPath("Assets/Active.anim"));
            var controller = AnimatorController.CreateAnimatorControllerAtPath(AssetDatabase.GenerateUniqueAssetPath("Assets/FX.controller"));
            controller.layers[0].stateMachine.AddState("Toggle").motion = clip;
            descriptor.customizeAnimationLayers = true;
            descriptor.baseAnimationLayers = new[] { new VRCAvatarDescriptor.CustomAnimLayer { animatorController = controller } };

            var plan = Scan(clothes);
            var groups = Groups(plan);
            Require(groups.Length == 1, "衣服范围只得到一组合并");
            Require(Field<List<Component>>(groups[0], "Bones").SequenceEqual(new Component[] { a, b }),
                "只选中设置相同的两个组件，跳过不同数值、曲线、碰撞体、动画、参数和停用项");
            var all = Groups(Scan(avatar));
            Require(all.Length == 3 && all.Count(g => Field<bool>(g, "Selected")) == 2,
                "整模扫描分开各父级，可抓取组默认不勾选");

            var selected = new HashSet<string> { Key(groups[0]) };
            var apply = tool.GetMethod("Apply", HiddenStatic);
            int before = avatar.GetComponentsInChildren<VRCPhysBone>(true).Length;
            b.pull = 0.6f;
            bool staleRejected = false;
            try { apply.Invoke(null, new object[] { clothes, selected }); }
            catch (TargetInvocationException e) { staleRejected = e.InnerException is InvalidOperationException; }
            Require(staleRejected && clothes.transform.childCount == 8, "扫描后更改参数时拒绝使用旧分组");
            b.pull = 0.2f;
            int saved = (int)apply.Invoke(null, new object[] { clothes, selected });
            Require(saved == 1 && a.transform.parent == clothes.transform && b.transform.parent == clothes.transform &&
                avatar.GetComponentsInChildren<VRCPhysBone>(true).Length == before, "生成配置后原骨骼和原组件都保留");
            Require(Groups(Scan(clothes)).Length == 0, "已经配置的动骨不会重复合并");
            var clone = Object.Instantiate(avatar);
            AvatarProcessor.ProcessAvatar(clone);
            Require(clone.GetComponentsInChildren<VRCPhysBone>(true).Length == before - 1,
                "NDMF 和 AAO 真实处理后的组件数量减少一个");
            Require(avatar.GetComponentsInChildren<VRCPhysBone>(true).Length == before &&
                different != null && animated != null, "构建副本未改变原场景");
            Undo.PerformUndo();
            Require(Groups(Scan(clothes)).Length == 1, "一次撤销后可重新配置");
            Undo.PerformRedo();
            Require(Groups(Scan(clothes)).Length == 0, "重做后恢复原合并配置与组件引用");
            EditorApplication.Exit(0);
        }
        catch (Exception error)
        {
            Debug.LogException(error);
            EditorApplication.Exit(1);
        }
    }
}
