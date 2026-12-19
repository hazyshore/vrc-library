using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3.Dynamics.Contact.Components;
using VRC.SDK3.Dynamics.Constraint.Components;
using VRC.SDK3.Dynamics.PhysBone.Components;
using nadena.dev.ndmf;
using Object = UnityEngine.Object;

public static class PhysBoneContactWindProbe
{
    const string Key = "VrcLib.PhysBoneContactWindProbe.Pending";
    static double next, deadline;
    static int phase;
    static Animator animator;
    static Transform avatar, hair, skirt, origin;
    static VRCParentConstraint pin;
    static string on, power, angle, place, range;
    static Vector3 hairRest, skirtRest, pinned;
    static float lowHair, lowSkirt, strongHairOffset;
    static Type Kind(string name) =>
        Type.GetType("Hazyshore.VrcLibrary.Editor." + name + ", Hazyshore.VrcLibrary.Editor", true);
    static object Call(string type, string method, params object[] args) =>
        Kind(type).GetMethod(method, BindingFlags.NonPublic | BindingFlags.Static).Invoke(null, args);
    static void Check(bool condition, string reason) { if (!condition) throw new Exception(reason); }

    static VRCPhysBone Chain(Transform root, string name, float y)
    {
        var chain = new GameObject(name).transform;
        chain.SetParent(root, false);
        chain.localPosition = Vector3.up * y;
        var current = chain;
        for (int i = 0; i < 3; i++)
        {
            var child = new GameObject("Segment " + i).transform;
            child.SetParent(current, false);
            child.localPosition = Vector3.down * 0.09f;
            current = child;
        }
        var bone = chain.gameObject.AddComponent<VRCPhysBone>();
        bone.radius = 0.02f;
        bone.pull = 0.44f;
        return bone;
    }

    static IDictionary Assignment(VRCPhysBone hair, VRCPhysBone skirt)
    {
        var area = Kind("PhysBoneWind+Area");
        var result = (IDictionary)Activator.CreateInstance(typeof(Dictionary<,>).MakeGenericType(typeof(Component), area));
        result.Add(hair, Enum.Parse(area, "Hair"));
        result.Add(skirt, Enum.Parse(area, "Clothes"));
        return result;
    }

    public static void Run()
    {
        var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
        var fixture = new GameObject("Avatar Natural Wind Fixture");
        fixture.AddComponent<Animator>();
        var descriptor = fixture.AddComponent<VRCAvatarDescriptor>();
        var hair = Chain(fixture.transform, "Hair", 1.5f);
        var skirt = Chain(fixture.transform, "Skirt", 0.8f);
        skirt.isAnimated = true;
        var tuning = Activator.CreateInstance(Kind("PhysBoneWindSettings+Tuning"));
        var assignment = Assignment(hair, skirt);
        Check(Call("PhysBoneContactWind", "DependencyError") == null, "missing Contact SDK");
        Call("PhysBoneContactWind", "Apply", descriptor, Vector3.up * 1.15f, tuning, assignment);
        Check(hair.isAnimated && skirt.isAnimated, "animation enable not persisted");
        var installed = Call("PhysBoneWind", "Find", descriptor);
        Call("PhysBoneWind", "Remove", descriptor, installed);
        Check(!hair.isAnimated && skirt.isAnimated, "prior PhysBone Is Animated values were not restored");
        Undo.PerformUndo();
        Check(hair.isAnimated, "Undo did not restore natural wind");
        var built = AvatarProcessor.ManualProcessAvatar(fixture);
        var resolved = built.GetComponent<VRCAvatarDescriptor>();
        var menu = resolved.expressionsMenu.controls.Single(c => c.name == "拍照自然风").subMenu;
        Check(menu.controls.Count == 6, "menu missing");
        var windParameters = resolved.expressionParameters.parameters.Where(p => p.name.Contains("NaturalWind")).ToArray();
        Check(windParameters.Length == 6 && windParameters.All(p => !p.networkSynced),
            "Natural wind must provide six local-only menu controls by default");
        var radial = menu.controls.Single(c => c.name == "风力");
        Check(radial.type.ToString() == "RadialPuppet", "Wind power must be adjustable with a radial control");
        var power = radial.subParameters.Single().name;
        var powerParameter = windParameters.Single(p => p.name == power);
        Check(Mathf.Approximately(powerParameter.defaultValue, 0.52f), "Wind should start at moderate power");
        tuning.GetType().GetField("syncAvatarParameters").SetValue(tuning, true);
        Call("PhysBoneContactWind", "Apply", descriptor, Vector3.up * 1.15f, tuning, assignment);
        int localCost = resolved.expressionParameters.CalcTotalCost();
        fixture.name += " Synced";
        var synced = AvatarProcessor.ManualProcessAvatar(fixture);
        var syncedExpressions = synced.GetComponent<VRCAvatarDescriptor>().expressionParameters;
        var syncedParams = syncedExpressions.parameters
            .Where(p => p.name.Contains("NaturalWind") && p.networkSynced).ToArray();
        Check(syncedParams.Length == windParameters.Length && syncedExpressions.CalcTotalCost() - localCost == 20,
            "Opting into sync should restore the 20-bit natural wind controls");
        Object.DestroyImmediate(synced);
        var receiver = built.GetComponentInChildren<VRCContactReceiver>();
        Check(receiver.receiverType.ToString() == "Proximity" && receiver.allowSelf && !receiver.allowOthers &&
            receiver.advancedParameters.ToString().Contains("SenderLocalPosition"), "advanced receiver not configured");
        var fx = resolved.baseAnimationLayers.Single(l => l.type == VRCAvatarDescriptor.AnimLayerType.FX).animatorController;
        Check(fx.animationClips.Any(c => AnimationUtility.GetCurveBindings(c).Any(b => b.path.Contains("Hair/Segment"))),
            "bone animation binding lost during avatar processing");
        built.GetComponent<Animator>().runtimeAnimatorController = fx;
        Object.DestroyImmediate(fixture);
        built.name = "Contact Wind Play";
        built.transform.position = Vector3.zero;
        EditorSceneManager.SaveScene(scene, "Assets/NaturalContactProbe.unity");
        Debug.Log("CONTACT_ASSETS_PASS");
        SessionState.SetString(Key + ".Power", power);
        SessionState.SetBool(Key, true);
        EditorApplication.EnterPlaymode();
    }

    [InitializeOnLoadMethod]
    static void Resume()
    {
        if (!SessionState.GetBool(Key, false)) return;
        deadline = EditorApplication.timeSinceStartup + 45;
        EditorApplication.update += Tick;
    }

    static string Parameter(string suffix) =>
        animator.parameters.Select(p => p.name).Single(p => p.Contains("NaturalWind") && p.EndsWith("/" + suffix));

    static Transform End(string name)
    {
        return avatar.Find(name + "/Segment 0/Segment 1/Segment 2");
    }

    static void Tick()
    {
        try
        {
            if (EditorApplication.timeSinceStartup > deadline) throw new Exception("test timed out");
            if (!EditorApplication.isPlaying || EditorApplication.timeSinceStartup < next) return;
            switch (phase++)
            {
                case 0:
                    avatar = GameObject.Find("Contact Wind Play").transform;
                    animator = avatar.GetComponent<Animator>();
                    pin = avatar.GetComponentInChildren<VRCParentConstraint>();
                    origin = avatar.GetComponentInChildren<VRCContactSender>().transform;
                    hair = End("Hair");
                    skirt = End("Skirt");
                    on = Parameter("On"); power = SessionState.GetString(Key + ".Power", ""); angle = Parameter("Angle");
                    place = Parameter("Fixed"); range = Parameter("Range");
                    break;
                case 1:
                    hairRest = hair.localToWorldMatrix.MultiplyPoint(Vector3.zero);
                    skirtRest = skirt.position;
                    Check(animator.GetFloat(range) > 0.15f, "self proximity has no signal");
                    Check(animator.GetFloat(range + "_SenderLocalPositionZ") > 0.30f, "front placement did not publish Z");
                    Check(Mathf.Approximately(animator.GetFloat(power), 0.52f), "Local radial should start near its middle");
                    animator.SetFloat(power, 0.25f);
                    animator.SetBool(on, true);
                    break;
                case 2:
                    lowHair = hairRest.z - hair.position.z;
                    lowSkirt = skirtRest.z - skirt.position.z;
                    Debug.Log($"CONTACT_WHEEL 25%: hair={lowHair:F4}, skirt={lowSkirt:F4}");
                    Check(lowHair > 0.005f && lowSkirt > 0.003f, "The low wheel setting must still move both chains");
                    animator.SetFloat(power, 1f);
                    break;
                case 3:
                    float fullHair = hairRest.z - hair.position.z;
                    float fullSkirt = skirtRest.z - skirt.position.z;
                    Debug.Log($"CONTACT_WHEEL 25% to 100%: hair={lowHair:F4} -> {fullHair:F4}, skirt={lowSkirt:F4} -> {fullSkirt:F4}");
                    Check(fullHair > lowHair * 1.65f && fullSkirt > lowSkirt * 1.65f,
                        "The high wheel setting must give visibly stronger motion to both chains");
                    animator.SetFloat(angle, 0.95f);
                    break;
                case 4:
                    Debug.Log($"CONTACT_ANGLE x={animator.GetFloat(range+"_SenderLocalPositionX")}");
                    Check(Mathf.Abs(animator.GetFloat(range + "_SenderLocalPositionX")) > 0.13f, "direction radial did not move sender");
                    animator.SetBool(place, true);
                    break;
                case 5:
                    Check(pin.FreezeToWorld, "placement did not freeze");
                    pinned = origin.position;
                    avatar.position += Vector3.right * 0.40f;
                    break;
                case 6:
                    Check(Vector3.Distance(pinned, origin.position) < 0.02f, "fixed origin drifted when avatar moved");
                    Check(animator.GetFloat(range) > 0.05f, "wind should still reach the moved avatar");
                    strongHairOffset = Vector3.Distance(hair.position - avatar.position, hairRest);
                    animator.SetFloat(power, 0.3f);
                    break;
                case 7:
                    float reduced = Vector3.Distance(hair.position - avatar.position, hairRest);
                    Debug.Log($"CONTACT_POWER {strongHairOffset:F4} -> {reduced:F4}");
                    Check(strongHairOffset > 0.005f && reduced < strongHairOffset * 0.8f,
                        "power adjustment must reduce hair motion at the same placed source");
                    animator.SetBool(on, false);
                    break;
                default:
                    Check(Vector3.Distance(hair.position - avatar.position, hairRest) < 0.006f &&
                        Vector3.Distance(skirt.position - avatar.position, skirtRest) < 0.006f, "stop did not restore both chains");
                    Debug.Log("CONTACT_WIND_PASS");
                    Finish(0);
                    return;
            }
            next = EditorApplication.timeSinceStartup + (phase == 2 || phase == 3 ? 3.2 : phase == 8 ? 4.2 : 1.2);
        }
        catch (Exception error) { Debug.LogException(error); Finish(1); }
    }

    static void Finish(int status)
    {
        SessionState.EraseBool(Key);
        SessionState.EraseString(Key + ".Power");
        EditorApplication.update -= Tick;
        EditorApplication.Exit(status);
    }
}
