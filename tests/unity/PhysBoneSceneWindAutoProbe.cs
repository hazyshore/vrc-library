using System;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3.Dynamics.PhysBone.Components;
using Object = UnityEngine.Object;

public static class PhysBoneSceneWindAutoProbe
{
    const string Key = "VrcLib.SceneWindAutoProbe.Pending";
    static readonly BindingFlags Static = BindingFlags.Static | BindingFlags.NonPublic;
    static readonly BindingFlags Instance = BindingFlags.Instance | BindingFlags.NonPublic;
    static EditorWindow window;
    static GameObject source;
    static Component[] original;
    static object committedSettings;
    static float oldPush;
    static float expectedPush;
    static float expectedYaw;
    static Vector3 edited;
    static Quaternion originalRotation;
    static double next, deadline;
    static int step;

    static Type Tool(string name) =>
        Type.GetType("Hazyshore.VrcLibrary.Editor." + name + ", Hazyshore.VrcLibrary.Editor", true);
    static object Call(string method, params object[] args) =>
        Tool("PhysBoneSceneWind").GetMethod(method, Static).Invoke(null, args);
    static object Window(string method, params object[] args) =>
        window.GetType().GetMethod(method, Instance).Invoke(window, args);
    static object Field(string name) => window.GetType().GetField(name, Instance).GetValue(window);
    static void Field(string name, object value) => window.GetType().GetField(name, Instance).SetValue(window, value);
    static object Tuning(object settings) => settings.GetType().GetField("tuning").GetValue(settings);
    static float Push(object tuning) => (float)tuning.GetType().GetField("push").GetValue(tuning);
    static Array Guides(object settings) => (Array)settings.GetType().GetField("sceneGuides").GetValue(settings);
    static void Require(bool check, string description) { if (!check) throw new Exception(description); }

    public static void Run()
    {
        var handles = Tool("PhysBoneSceneWindHandles");
        var arrow = handles.GetMethod("ArrowLength", Static);
        var strength = handles.GetMethod("StrengthFromLength", Static);
        var tip = (float)arrow.Invoke(null, new object[] { 0.035f });
        Require(Mathf.Approximately((float)strength.Invoke(null, new object[] { tip, 0.065f }), 0.035f),
            "Dragging to the displayed arrow tip should preserve its amplitude");
        Require((float)arrow.Invoke(null, new object[] { 0.065f }) > tip,
            "The main arrow must lengthen when wind amplitude increases");
        Require(Mathf.Approximately((float)strength.Invoke(null, new object[] { 1f, 0.045f }), 0.045f),
            "The arrow tip must clamp the maximum World strength");
        var yaw = handles.GetMethod("YawOf", Static);
        Require(Mathf.Abs((float)yaw.Invoke(null, new object[] { Quaternion.Euler(0f, -30f, 0f), 0f }) - 330f) < 0.01f,
            "Direction handle should keep yaw on a full horizontal circle");
        bool whiteLily = Environment.GetCommandLineArgs().Contains("-useWhiteLily");
        if (whiteLily) EditorSceneManager.OpenScene("Assets/White Lily - Portrait Wind.unity");
        else EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
        var avatar = Object.FindObjectsOfType<VRCAvatarDescriptor>().FirstOrDefault();
        if (avatar == null)
        {
            var model = new GameObject("Photograph Fixture");
            avatar = model.AddComponent<VRCAvatarDescriptor>();
            AddChain(model.transform, "Hair", 1.45f);
            AddChain(model.transform, "Skirt", 0.8f);
        }
        source = GameObject.Find("VrcLib Scene Wind");
        if (source == null)
        {
            var settings = Activator.CreateInstance(Tool("PhysBoneWindSettings+Tuning"));
            settings.GetType().GetField("scenePortrait").SetValue(settings, true);
            source = (GameObject)Call("Apply", null, Vector3.up, Quaternion.identity, settings, avatar);
        }

        SessionState.SetBool(Key, true);
        SessionState.SetString(Key + "Source", source.name);
        window = MakeWindow();
        deadline = EditorApplication.timeSinceStartup + 35;
        EditorApplication.update += EditTick;
    }

    static EditorWindow MakeWindow()
    {
        var result = (EditorWindow)ScriptableObject.CreateInstance(Tool("PhysBoneWindWindow"));
        window = result;
        Field("tab", 1);
        Window("SelectSceneSource", source);
        return result;
    }

    static void AddChain(Transform root, string name, float height)
    {
        var segment = new GameObject(name).transform;
        segment.SetParent(root, false);
        segment.localPosition = Vector3.up * height;
        var tip = new GameObject("Tip").transform;
        tip.SetParent(segment, false);
        tip.localPosition = Vector3.down * 0.24f;
        var bone = segment.gameObject.AddComponent<VRCPhysBone>();
        bone.radius = 0.04f;
    }

    static void EditTick()
    {
        try
        {
            double now = EditorApplication.timeSinceStartup;
            if (now > deadline) throw new Exception("Edit-time automatic wind update timed out");
            if (now < next) return;
            switch (step++)
            {
                case 0:
                    var settings = Call("Read", source);
                    if (Guides(settings)?.Length > 0)
                    {
                        original = source.GetComponentsInChildren<VRCPhysBoneCollider>().Cast<Component>().ToArray();
                        oldPush = Push(Tuning(settings));
                        expectedPush = Mathf.Min(0.063f, oldPush + 0.014f);
                        expectedYaw = Mathf.Repeat(source.transform.eulerAngles.y + 22f, 360f);
                        edited = source.transform.position + Vector3.right * 0.045f;
                        Field("scenePosition", edited);
                        Window("ApplySceneHandleSettings", expectedYaw, expectedPush);
                        Require(Mathf.Approximately(Push(Tuning(Call("Read", source))), oldPush),
                            "Field changes should wait for the editor quiet period");
                    }
                    else { step--; next = now + 0.3; return; }
                    break;
                case 1:
                    committedSettings = Call("Read", source);
                    Require(Mathf.Abs(Push(Tuning(committedSettings)) - expectedPush) < 0.0001f,
                        "Scene strength was not automatically committed");
                    Require(Vector3.Distance(edited, source.transform.position) < 0.001f,
                        "Scene position was not automatically committed");
                    Require(Mathf.Abs(Mathf.DeltaAngle(expectedYaw, source.transform.eulerAngles.y)) < 0.01f,
                        "Scene direction control was not automatically committed");
                    Require(original.SequenceEqual(source.GetComponentsInChildren<VRCPhysBoneCollider>().Cast<Component>()),
                        "A small edit replaced portrait colliders");
                    Require(Guides(committedSettings).Cast<object>().Select(g => (bool)g.GetType().GetField("clothes").GetValue(g))
                        .Distinct().Count() == 2, "Hair and clothes must have separate guide colors");
                    Undo.PerformUndo();
                    Require(Mathf.Approximately(Push(Tuning(Call("Read", source))), oldPush), "Undo did not restore the previous curve settings");
                    break;
                case 2:
                    Require(Mathf.Approximately(Push(Tuning(Call("Read", source))), oldPush), "A stale auto-update reapplied the undone value");
                    originalRotation = source.transform.rotation;
                    Undo.RecordObject(source.transform, "Rotate Wind In Inspector");
                    source.transform.rotation = Quaternion.Euler(0f, source.transform.eulerAngles.y + 18f, 0f);
                    break;
                default:
                    Require(Mathf.Abs(Quaternion.Dot(source.transform.rotation, originalRotation)) < 0.999f,
                        "Native transform edits were overwritten");
                    Require(Mathf.Abs(Mathf.DeltaAngle(((Vector3)Field("sceneAngles")).y, source.transform.eulerAngles.y)) < 0.01f,
                        "Inspector rotation did not synchronize back to the window");
                    Debug.Log("SCENE_WIND_EDIT_PASS");
                    EditorSceneManager.SaveScene(source.scene, "Assets/Wind Auto-Update Review.unity");
                    EditorApplication.update -= EditTick;
                    Object.DestroyImmediate(window);
                    EditorApplication.EnterPlaymode();
                    return;
            }
            next = now + 0.7;
        }
        catch (Exception e) { Debug.LogException(e); Finish(1); }
    }

    [InitializeOnLoadMethod]
    static void Resume()
    {
        if (!SessionState.GetBool(Key, false)) return;
        deadline = EditorApplication.timeSinceStartup + 40;
        EditorApplication.update += PlayTick;
    }

    static void PlayTick()
    {
        try
        {
            double now = EditorApplication.timeSinceStartup;
            if (now > deadline) throw new Exception("Play-time live wind update timed out");
            if (!EditorApplication.isPlaying || now < next) return;
            switch (step++)
            {
                case 0:
                    source = GameObject.Find(SessionState.GetString(Key + "Source", ""));
                    window = MakeWindow();
                    committedSettings = Call("Read", source);
                    oldPush = Push(Tuning(committedSettings));
                    edited = source.transform.position;
                    originalRotation = source.transform.rotation;
                    Field("scenePosition", edited + Vector3.right * 0.1f);
                    expectedYaw = source.transform.eulerAngles.y + 15f;
                    Window("ApplySceneHandleSettings", expectedYaw, 0.06f);
                    break;
                case 1:
                    Require(!source.GetComponent<Animator>().enabled, "The live preview did not drive the scene rig");
                    Require(Vector3.Distance(source.transform.position, edited + Vector3.right * 0.1f) < 0.001f,
                        "Play-time source position did not update");
                    Require(Mathf.Abs(Mathf.DeltaAngle(expectedYaw, source.transform.eulerAngles.y)) < 0.01f,
                        "Play-time direction handle did not rotate the emitter");
                    Require(Mathf.Approximately(Push(Tuning(committedSettings)), oldPush), "Live preview wrote to the stored asset");
                    Window("RestoreScenePreview");
                    Require(source.GetComponent<Animator>().enabled && Vector3.Distance(source.transform.position, edited) < 0.001f &&
                        Quaternion.Angle(source.transform.rotation, originalRotation) < 0.01f,
                        "Ending the live preview did not restore original animation and transform");
                    Debug.Log("SCENE_WIND_PLAY_PASS");
                    Finish(0);
                    return;
            }
            next = now + 0.85;
        }
        catch (Exception e) { Debug.LogException(e); Finish(1); }
    }

    static void Finish(int status)
    {
        SessionState.EraseBool(Key);
        EditorApplication.update -= EditTick;
        EditorApplication.update -= PlayTick;
        if (window != null) Object.DestroyImmediate(window);
        EditorApplication.Exit(status);
    }
}
