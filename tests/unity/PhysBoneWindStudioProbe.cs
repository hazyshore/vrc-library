using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3.Dynamics.PhysBone.Components;
using Object = UnityEngine.Object;

public static class PhysBoneWindStudioProbe
{
    const string Key = "VrcLib.PhysBoneWindStudioProbe.Pending";
    const BindingFlags Hidden = BindingFlags.Instance | BindingFlags.NonPublic;
    static double time, deadline;
    static int phase;
    static EditorWindow window;
    static object panel;
    static GameObject avatar;
    static VRCPhysBone[] components;
    static bool[] originalFlags;
    static Dictionary<Transform, Vector3> baseline;
    static List<Transform> hair, clothes;
    static RuntimeAnimatorController originalController;

    static Type Find(string name) => Type.GetType("Hazyshore.VrcLibrary.Editor." + name + ", Hazyshore.VrcLibrary.Editor", true);
    static object Invoke(string name, params object[] args) => panel.GetType().GetMethod(name, Hidden).Invoke(panel, args);
    static object InvokeWindow(string name, params object[] args) => window.GetType().GetMethod(name, Hidden).Invoke(window, args);
    static object Field(string name) => panel.GetType().GetField(name, Hidden).GetValue(panel);
    static void SetField(string name, object value) => panel.GetType().GetField(name, Hidden).SetValue(panel, value);
    static void Setting(string name, float value) => Field("settings").GetType().GetField(name).SetValue(Field("settings"), value);
    static void Check(bool value, string message) { if (!value) throw new Exception(message); }

    public static void Run()
    {
        var windMenuItems = Find("PhysBoneWindWindow").Assembly.GetTypes()
            .SelectMany(type => type.GetMethods(BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic))
            .SelectMany(method => method.GetCustomAttributesData())
            .Where(attribute => attribute.AttributeType == typeof(MenuItem))
            .Select(attribute => (string)attribute.ConstructorArguments[0].Value).ToArray();
        Check(windMenuItems.Count(item => item == "VRC 素材库/PhysBone 风场") == 1 &&
            !windMenuItems.Contains("VRC 素材库/VRChat 模型风源") && !windMenuItems.Contains("VRC 素材库/Unity 拍照风源"),
            "Wind tools still register duplicate top-level entries");
        bool whiteLily = Environment.GetCommandLineArgs().Contains("-useWhiteLily");
        if (whiteLily) EditorSceneManager.OpenScene("Assets/WindOffscreenSnapshot.unity");
        else EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);

        var selected = Object.FindObjectsOfType<VRCAvatarDescriptor>()
            .OrderByDescending(a => a.GetComponentsInChildren<VRCPhysBone>().Length).FirstOrDefault();
        if (selected == null)
        {
            var model = new GameObject("Studio Fixture");
            model.AddComponent<Animator>();
            selected = model.AddComponent<VRCAvatarDescriptor>();
            AddChain(model.transform, "Hair", 1.5f);
            AddChain(model.transform, "Skirt", 0.8f);
        }
        foreach (var v in Object.FindObjectsOfType<VRCAvatarDescriptor>())
            if (v != selected) v.gameObject.SetActive(false);
        foreach (var root in selected.gameObject.scene.GetRootGameObjects())
            if (root.name == "VrcLib Scene Wind") root.SetActive(false);
        EditorSceneManager.SaveScene(selected.gameObject.scene, "Assets/White Lily - Unity Wind Studio.unity", true);
        SessionState.SetString(Key + "Avatar", selected.name);
        SessionState.SetBool(Key, true);
        EditorApplication.EnterPlaymode();
    }

    static void AddChain(Transform parent, string name, float y)
    {
        var pivot = new GameObject(name).transform;
        pivot.SetParent(parent, false);
        pivot.localPosition = Vector3.up * y;
        var current = pivot;
        for (int i = 0; i < 3; i++)
        {
            var child = new GameObject("Segment " + i).transform;
            child.SetParent(current, false);
            child.localPosition = Vector3.down * 0.10f;
            current = child;
        }
        var bone = pivot.gameObject.AddComponent<VRCPhysBone>();
        bone.radius = 0.03f;
        bone.pull = 0.45f;
    }

    [InitializeOnLoadMethod]
    static void Resume()
    {
        if (!SessionState.GetBool(Key, false)) return;
        deadline = EditorApplication.timeSinceStartup + 50;
        EditorApplication.update += Tick;
    }

    static void Tick()
    {
        double now = EditorApplication.timeSinceStartup;
        try
        {
            if (now > deadline) throw new Exception("Studio preview test timed out");
            if (!EditorApplication.isPlaying || now < time) return;
            switch (phase++)
            {
                case 0:
                    avatar = GameObject.Find(SessionState.GetString(Key + "Avatar", ""));
                    window = (EditorWindow)ScriptableObject.CreateInstance(Find("PhysBoneWindWindow"));
                    InvokeWindow("SelectAvatar", avatar);
                    InvokeWindow("SwitchAvatarMode", 1);
                    panel = window.GetType().GetField("studio", Hidden).GetValue(window);
                    originalController = avatar.GetComponent<Animator>().runtimeAnimatorController;
                    var targets = ((IEnumerable)Field("targets")).Cast<object>().ToArray();
                    var first = targets.First(t => t.GetType().GetField("suggested").GetValue(t).ToString() == "Hair");
                    var firstBone = first.GetType().GetField("bone").GetValue(first);
                    var area = Find("PhysBoneWind+Area");
                    Invoke("SetArea", first, Enum.Parse(area, "Off"));
                    Invoke("Scan");
                    Check(!((IDictionary)Field("assignment")).Contains(firstBone), "Manual bone exclusion was lost on rescan");
                    Invoke("SetArea", first, Enum.Parse(area, "Hair"));
                    components = ((IDictionary)Field("assignment")).Keys.Cast<VRCPhysBone>().ToArray();
                    originalFlags = components.Select(b => b.isAnimated).ToArray();
                    hair = Nodes("Hair");
                    clothes = Nodes("Clothes");
                    Check(hair.Count > 0 && clothes.Count > 0, "Missing test hair or clothing chains");
                    break;
                case 1:
                    baseline = hair.Concat(clothes).Distinct().ToDictionary(t => t, t => t.position);
                    Setting("strength", 1f);
                    Setting("gust", 0f);
                    Setting("clothesWeight", 1f);
                    SetField("startOnPlay", true);
                    InvokeWindow("PlayModeChanged", PlayModeStateChange.EnteredPlayMode);
                    break;
                case 2:
                    Check(Field("session") != null, "Studio session failed: " + Field("status"));
                    float hairRear = Motion(hair, -avatar.transform.forward);
                    float clothesRear = Motion(clothes, -avatar.transform.forward);
                    Debug.Log($"STUDIO_FRONT hair={hairRear:F4} clothes={clothesRear:F4}");
                    Check(hairRear > 0.009f && clothesRear > 0.005f, "Hair and clothes did not move in the studio");
                    Setting("direction", 90f);
                    break;
                case 3:
                    float side = Motion(hair, -avatar.transform.right);
                    Debug.Log($"STUDIO_SIDE hair={side:F4}");
                    Check(side > 0.008f, "Live direction changes did not affect the bones");
                    Setting("hairWeight", 0f);
                    break;
                case 4:
                    Check(Motion(hair, -avatar.transform.right) < 0.008f &&
                        Motion(clothes, -avatar.transform.right) > 0.004f, "Independent garment response failed");
                    SetField("windOn", false);
                    break;
                default:
                    Check(Motion(clothes, -avatar.transform.right) < 0.008f, "Stop did not settle the garment");
                    InvokeWindow("SwitchAvatarMode", 0);
                    Check(components.Select(b => b.isAnimated).SequenceEqual(originalFlags),
                        "Releasing preview did not restore Is Animated flags");
                    Check(avatar.GetComponent<Animator>().runtimeAnimatorController == originalController,
                        "Preview replaced the Avatar controller");
                    Debug.Log("STUDIO_WIND_PASS");
                    Finish(0);
                    return;
            }
            time = now + 3.5;
        }
        catch (Exception e) { Debug.LogException(e); Finish(1); }
    }

    static List<Transform> Nodes(string area)
    {
        var list = new List<Transform>();
        foreach (DictionaryEntry entry in (IDictionary)Field("assignment"))
        {
            if (entry.Value.ToString() != area) continue;
            var bone = (VRCPhysBone)entry.Key;
            var root = bone.rootTransform != null ? bone.rootTransform : bone.transform;
            list.AddRange(root.GetComponentsInChildren<Transform>().Skip(1));
        }
        return list.Distinct().ToList();
    }

    static float Motion(List<Transform> bones, Vector3 axis)
    {
        var distances = bones.Select(b => Vector3.Dot(b.position - baseline[b], axis)).OrderBy(d => d).ToArray();
        return distances[(int)((distances.Length - 1) * 0.9f)];
    }

    static void Finish(int code)
    {
        SessionState.EraseBool(Key);
        EditorApplication.update -= Tick;
        if (window != null) Object.DestroyImmediate(window);
        EditorApplication.Exit(code);
    }
}
