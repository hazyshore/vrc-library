using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.Animations;
using UnityEditor.SceneManagement;
using UnityEngine;
using VRC.Dynamics;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3.Dynamics.PhysBone.Components;
using VRC.SDK3.Dynamics.Constraint.Components;
using nadena.dev.ndmf;
using Object = UnityEngine.Object;

public static class PhysBoneWindProbe
{
    const string Key = "VrcLib.PhotoWind.Probe";
    static Animator animator;
    static Transform hair, skirt, fixedSource, avatarRoot, bearing, guide;
    static VRCParentConstraint pin;
    static Vector3 hairRest, skirtRest, fixedPosition;
    static string on, power, direction, gust, place, show, near, angle;
    static int phase;
    static double next, deadline;

    static Type TypeFor(string suffix) => Type.GetType("Hazyshore.VrcLibrary.Editor." + suffix + ", Hazyshore.VrcLibrary.Editor", true);
    static object Invoke(string type, string method, params object[] args) => TypeFor(type)
        .GetMethod(method, BindingFlags.NonPublic | BindingFlags.Static).Invoke(null, args);
    static T Field<T>(object value, string name) => (T)value.GetType().GetField(name).GetValue(value);
    static void Check(bool condition, string message) { if (!condition) throw new Exception(message); }

    static GameObject Child(GameObject root, string name, Vector3 position)
    {
        var obj = new GameObject(name);
        obj.transform.SetParent(root.transform, false);
        obj.transform.localPosition = position;
        return obj;
    }

    static VRCPhysBone Chain(GameObject root, string name, Vector3 origin)
    {
        var obj = Child(root, name, origin);
        Child(obj, "Tip", Vector3.down * 0.24f);
        var bone = obj.AddComponent<VRCPhysBone>();
        bone.radius = 0.035f;
        bone.pull = 0.45f;
        return bone;
    }

    static object Tuning() => Activator.CreateInstance(TypeFor("PhysBoneWindSettings+Tuning"));

    public static void Run()
    {
        var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene, NewSceneMode.Single);
        var avatar = new GameObject("WindFixture");
        avatar.AddComponent<Animator>();
        var descriptor = avatar.AddComponent<VRCAvatarDescriptor>();
        var hair = Chain(avatar, "Hair", new Vector3(0f, 1.60f, 0f));
        var skirt = Chain(avatar, "Skirt", new Vector3(0.20f, 0.85f, 0f));
        var hidden = Chain(avatar, "HiddenHair", new Vector3(0.20f, 1.60f, 0f));
        hidden.gameObject.SetActive(false);
        var existing = Child(avatar, "Body", Vector3.one).AddComponent<VRCPhysBoneCollider>();
        hair.colliders.Add(existing);
        EditorSceneManager.SaveScene(scene, "Assets/PhotoWindFixture.unity");
        var scanned = ((IEnumerable)Invoke("PhysBoneWind", "Scan", descriptor)).Cast<object>().ToArray();
        Check(scanned.Length == 3, "Scan must include inactive hair");
        Check(scanned.Count(row => Field<object>(row, "suggested").ToString() == "Hair") == 2, "Hair classification");
        Check(scanned.Count(row => Field<object>(row, "suggested").ToString() == "Clothes") == 1, "Clothes classification");

        var area = TypeFor("PhysBoneWind+Area");
        var map = (IDictionary)Activator.CreateInstance(typeof(Dictionary<,>).MakeGenericType(typeof(Component), area));
        map.Add(hair, Enum.Parse(area, "Hair"));
        map.Add(skirt, Enum.Parse(area, "Clothes"));
        var tuning = Tuning();
        tuning.GetType().GetField("push").SetValue(tuning, 0.16f);
        var point = new Vector3(0f, 1.15f, 0f);
        object Install() => Invoke("PhysBonePhotoRig", "Apply", descriptor, point, tuning, map);
        var config = Install();
        var source = Field<GameObject>(config, "source");
        Check(hair.colliders.Count == 2 && hair.colliders.Contains(existing), "Body collider lost");
        Check(skirt.colliders.Count == 1 && skirt.colliders[0] != hair.colliders.Last(), "Separate height zones expected");
        Check(hidden.colliders.Count == 0, "Unassigned chain received collider");
        Check(hair.colliders.Last().shapeType == VRCPhysBoneColliderBase.ShapeType.Plane, "Avatar wind requires a directional plane");
        var controller = Field<AnimatorController>(config, "controller");
        EditorSceneManager.SaveScene(scene);
        var updated = Install();
        Check(Field<GameObject>(updated, "source") == source && Field<AnimatorController>(updated, "controller") == controller,
            "Repeat update duplicated the installed rig");
        var study = (GameObject)Invoke("PhysBoneWindMotion", "CreatePhotoCopy", descriptor, map, tuning, Vector3.back, 0.7f, true);
        var copiedHair = study.transform.Find("Hair").GetComponent<VRCPhysBone>();
        var copiedSkirt = study.transform.Find("Skirt").GetComponent<VRCPhysBone>();
        Check(copiedHair.isAnimated && copiedSkirt.isAnimated && !hair.isAnimated && !skirt.isAnimated,
            "Natural wind must enable animated PhysBones only on the study copy");
        Check(study.GetComponentsInChildren<VRCParentConstraint>().Length == 0 &&
            hair.colliders.Count == 2 && copiedHair.colliders.Count == 1, "Study must replace copied wind colliders only");
        var studyClips = study.GetComponent<Animator>().runtimeAnimatorController.animationClips;
        Check(studyClips.Any(clip => AnimationUtility.GetCurveBindings(clip).Any(b => b.path == "Hair")) &&
            studyClips.Any(clip => AnimationUtility.GetCurveBindings(clip).Any(b => b.path == "Skirt")),
            "The natural wind clip must animate both selected chains");
        Object.DestroyImmediate(study);
        Invoke("PhysBoneWind", "Remove", descriptor, updated);
        Check(hair.colliders.SequenceEqual(new[] { existing }) && skirt.colliders.Count == 0, "Removal damaged references");
        Undo.PerformUndo();
        Check(Invoke("PhysBoneWind", "Find", descriptor) != null && hair.colliders.Count == 2, "Remove undo lost the rig");

        var worldAvatar = new GameObject("WorldFixture");
        worldAvatar.transform.position = Vector3.right * 6f;
        worldAvatar.AddComponent<Animator>();
        var worldDescriptor = worldAvatar.AddComponent<VRCAvatarDescriptor>();
        var worldHair = Chain(worldAvatar, "World Hair", new Vector3(0f, 1.60f, 0f));
        var worldSkirt = Chain(worldAvatar, "World Skirt", new Vector3(0f, 0.8f, 0f));
        foreach (var chain in new[] { worldHair, worldSkirt })
        {
            var mid = chain.transform.Find("Tip");
            mid.localPosition = Vector3.down * 0.12f;
            Child(mid.gameObject, "End", Vector3.down * 0.12f);
            chain.allowCollision = VRCPhysBoneBase.AdvancedBool.True;
        }
        var sceneTuning = Tuning();
        object[] fit = { worldDescriptor, true, Vector3.zero, Quaternion.identity, sceneTuning };
        Invoke("PhysBoneSceneWind", "FitForAvatar", fit);
        var worldPoint = (Vector3)fit[2];
        var worldRotation = (Quaternion)fit[3];
        sceneTuning.GetType().GetField("scenePortrait").SetValue(sceneTuning, true);
        var portrait = (GameObject)Invoke("PhysBoneSceneWind", "Apply", null, worldPoint, worldRotation, sceneTuning, worldDescriptor);
        var planes = portrait.GetComponentsInChildren<VRCPhysBoneCollider>();
        Check(planes.Length == 2 && planes.All(p => p.shapeType == VRCPhysBoneColliderBase.ShapeType.Plane &&
            p.globalCollision == VRCPhysBoneBase.AdvancedBool.False), "Portrait source must use explicit planes");
        Check(worldHair.colliders.Count == 1 && worldSkirt.colliders.Count == 1 &&
            worldHair.colliders[0] != worldSkirt.colliders[0], "Portrait must link only the selected hair and clothes");
        Check((GameObject)Invoke("PhysBoneSceneWind", "PortraitSubject", portrait) == worldAvatar,
            "Reopening the portrait source lost its subject");
        Invoke("PhysBoneSceneWind", "Remove", portrait);
        Check(worldHair.colliders.Count == 0 && worldSkirt.colliders.Count == 0, "Removing portrait source left bone references");
        sceneTuning.GetType().GetField("scenePortrait").SetValue(sceneTuning, false);
        var world = (GameObject)Invoke("PhysBoneSceneWind", "Apply", null, worldPoint, worldRotation, sceneTuning, null);
        var capsules = world.GetComponentsInChildren<VRCPhysBoneCollider>();
        Check(capsules.Length == 6 && capsules.All(c => c.globalCollision == VRCPhysBoneBase.AdvancedBool.True &&
            c.shapeType == VRCPhysBoneColliderBase.ShapeType.Capsule), "World wind needs global capsules");
        Check(world.GetComponent<Animator>().runtimeAnimatorController.animationClips.Length == 1, "World animation not assigned");
        EditorSceneManager.SaveScene(scene);
        var worldController = world.GetComponent<Animator>().runtimeAnimatorController;
        Invoke("PhysBoneSceneWind", "Apply", world, worldPoint, worldRotation, sceneTuning, null);
        Check(world.GetComponent<Animator>().runtimeAnimatorController == worldController, "World update duplicated the controller");

        var baked = AvatarProcessor.ManualProcessAvatar(avatar);
        var desc = baked.GetComponent<VRCAvatarDescriptor>();
        var windParameters = desc.expressionParameters.parameters.Where(p => p.name.Contains("PhotoWind")).ToArray();
        Debug.Log("PHOTO_PARAMS " + string.Join(", ", windParameters.Select(p => p.name + "=" + p.valueType)));
        Check(windParameters.Length == 7 && windParameters.All(p => !p.networkSynced),
            "Default wind controls must exist as local-only parameters");
        var menu = desc.expressionsMenu.controls.Single(c => c.name == "拍照风源").subMenu;
        Check(menu.controls.Count == 7, "Menu missing controls");
        Check(menu.controls.Any(c => c.name == "从背后吹" && c.type.ToString() == "Toggle"), "Front/back toggle missing");
        var directionParameter = menu.controls.Single(c => c.name == "风向").subParameters.Single().name;
        Check(windParameters.Any(p => p.name == directionParameter), "Direction radial is missing its local parameter");
        tuning.GetType().GetField("syncAvatarParameters").SetValue(tuning, true);
        var optedIn = Install();
        Check(Field<GameObject>(optedIn, "source") == source, "Changing sync should reuse the collider rig");
        int localCost = desc.expressionParameters.CalcTotalCost();
        avatar.name += " Synced";
        var synced = AvatarProcessor.ManualProcessAvatar(avatar);
        var syncedExpressions = synced.GetComponent<VRCAvatarDescriptor>().expressionParameters;
        var syncedParams = syncedExpressions.parameters
            .Where(p => p.name.Contains("PhotoWind") && p.networkSynced).ToArray();
        Check(syncedParams.Length == windParameters.Length && syncedExpressions.CalcTotalCost() - localCost == 21,
            "Opting into sync should restore the 21-bit collider controls");
        Object.DestroyImmediate(synced);
        var fx = desc.baseAnimationLayers.Single(l => l.type == VRCAvatarDescriptor.AnimLayerType.FX).animatorController;
        Check(fx.animationClips.Any(c => AnimationUtility.GetCurveBindings(c).Any(b => b.propertyName == "FreezeToWorld" &&
            b.path.EndsWith("/Placement"))), "Baked world freeze binding is missing");
        baked.GetComponent<Animator>().runtimeAnimatorController = fx;
        Object.DestroyImmediate(avatar);
        baked.name = "PhotoWindPlay";
        baked.transform.position = Vector3.zero;
        EditorSceneManager.SaveScene(scene, "Assets/PhotoWindPlay.unity");
        Debug.Log("PHOTO_ASSETS_PASS");
    }

    public static void RunPlayMode()
    {
        Run();
        SessionState.SetBool(Key, true);
        EditorApplication.EnterPlaymode();
    }

    [InitializeOnLoadMethod]
    static void Resume()
    {
        if (!SessionState.GetBool(Key, false)) return;
        deadline = EditorApplication.timeSinceStartup + 40;
        EditorApplication.update += Tick;
    }

    static string Parameter(string suffix) =>
        animator.parameters.Select(p => p.name).Single(name => name.Contains("PhotoWind") && name.Contains("/" + suffix));

    static void Tick()
    {
        try
        {
            if (EditorApplication.timeSinceStartup > deadline) throw new Exception("Play probe timed out");
            if (!EditorApplication.isPlaying || EditorApplication.timeSinceStartup < next) return;
            switch (phase++)
            {
                case 0:
                    avatarRoot = GameObject.Find("PhotoWindPlay").transform;
                    animator = avatarRoot.GetComponent<Animator>();
                    hair = avatarRoot.Find("Hair/Tip");
                    skirt = avatarRoot.Find("Skirt/Tip");
                    pin = avatarRoot.GetComponentInChildren<VRCParentConstraint>();
                    fixedSource = pin.transform;
                    bearing = fixedSource.Find("Bearing");
                    guide = bearing.Find("Guide");
                    on = Parameter("On"); power = Parameter("Power"); direction = Parameter("Back");
                    gust = Parameter("Gust"); place = Parameter("Fixed"); show = Parameter("Guide"); near = Parameter("Near");
                    angle = Parameter("Angle");
                    Check(Mathf.Abs(animator.GetFloat(angle) - 0.5f) < 0.001f, "Direction must default to straight ahead");
                    break;
                case 1:
                    hairRest = hair.position;
                    skirtRest = skirt.position;
                    animator.SetBool(on, true);
                    animator.SetFloat(power, 0.85f);
                    break;
                case 2:
                    Debug.Log($"PHOTO_PUSH Hair={hair.position - hairRest} Skirt={skirt.position - skirtRest}");
                    Check(hairRest.z - hair.position.z > 0.007f && skirtRest.z - skirt.position.z > 0.004f,
                        "Front wind must push both groups toward the back");
                    Check(skirt.position.y - skirtRest.y < 0.006f, "Front wind lifted the hem");
                    var world = GameObject.Find("WorldFixture").transform;
                    Debug.Log($"PHOTO_WORLD Hair={world.Find("World Hair/Tip/End").position.z} Skirt={world.Find("World Skirt/Tip/End").position.z}");
                    Check(world.Find("World Hair/Tip/End").position.z > 0.005f && world.Find("World Skirt/Tip/End").position.z > 0.005f,
                        "Global World capsules did not push both chains");
                    animator.SetBool(direction, true);
                    animator.SetBool(gust, true);
                    animator.SetBool(show, true);
                    break;
                case 3:
                    Check(Vector3.Dot(bearing.forward, Vector3.forward) > 0.95f && guide.gameObject.activeSelf, "Back direction or marker failed");
                    Debug.Log($"PHOTO_YAW Hair={hair.position - hairRest} Skirt={skirt.position - skirtRest}");
                    Check(hair.position.z - hairRest.z > 0.004f && skirt.position.z - skirtRest.z > 0.002f,
                        "Back wind must push both groups toward the front");
                    animator.SetFloat(angle, 0.92f);
                    animator.SetBool(place, true);
                    break;
                case 4:
                    Check(Mathf.Abs(Vector3.SignedAngle(Vector3.forward, bearing.forward, Vector3.up) - 29.4f) < 1.5f,
                        "Horizontal direction slider did not offset the back wind");
                    Check(pin.FreezeToWorld, "Fixed control did not animate FreezeToWorld");
                    Check(animator.GetBool(near), "Fixed wind should stay active while the avatar is inside the range");
                    fixedPosition = fixedSource.position;
                    avatarRoot.position += Vector3.back * 3f;
                    break;
                case 5:
                    Check(Vector3.Distance(fixedSource.position, fixedPosition) < 0.015f, "Wind source did not stay at the placed point");
                    Check(!animator.GetBool(near), "Range contact stayed active out of range");
                    Check(bearing.Find("Hair/Airflow").localPosition.z < -1.5f, "Wind should park when the avatar leaves its range");
                    animator.SetBool(place, false);
                    animator.SetBool(on, false);
                    break;
                default:
                    Check(!pin.FreezeToWorld && Vector3.Distance(fixedSource.position, fixedPosition) > 2.9f, "Wind source did not return");
                    Check(Vector3.Distance(hair.position - avatarRoot.position, hairRest) < 0.015f &&
                        Vector3.Distance(skirt.position - avatarRoot.position, skirtRest) < 0.015f, "Hair and clothes did not relax after turn-off");
                    Debug.Log("PHOTO_WIND_FULL_PASS");
                    Finish(0);
                    return;
            }
            next = EditorApplication.timeSinceStartup + (phase == 4 ? 2f : 1.3f);
        }
        catch (Exception error)
        {
            Debug.LogException(error);
            Finish(1);
        }
    }

    static void Finish(int code)
    {
        SessionState.EraseBool(Key);
        EditorApplication.update -= Tick;
        EditorApplication.Exit(code);
    }
}
