using System;
using System.Linq;
using MCPForUnity.Editor.Helpers;
using MCPForUnity.Editor.Tools;
using Newtonsoft.Json.Linq;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;

public static class AIAssemblyProbe
{
    static void Require(bool ok, string label)
    {
        if (!ok) throw new Exception(label);
        Debug.Log("AI_ASSEMBLY_PROBE " + label);
    }

    static GameObject Model(string name)
    {
        var model = new GameObject(name);
        model.AddComponent<VRC.SDK3.Avatars.Components.VRCAvatarDescriptor>();
        return model;
    }

    static void MakePrefab(GameObject go, string path)
    {
        PrefabUtility.SaveAsPrefabAsset(go, path);
        UnityEngine.Object.DestroyImmediate(go);
    }

    static JObject Read(JObject args)
    {
        object result = VrcAssembly.HandleCommand(args);
        if (result is ErrorResponse error) throw new Exception(error.Error);
        return JObject.FromObject(((SuccessResponse)result).Data);
    }

    public static void Run()
    {
        EditorSceneManager.NewScene(NewSceneSetup.EmptyScene);
        var target = Model("Avatar");
        var other = Model("Avatar");
        string pin = "Assets/ProbePin.prefab", bag = "Assets/ProbeBag.prefab", full = "Assets/ProbeComplete.prefab";
        MakePrefab(new GameObject("ProbePin"), pin);
        MakePrefab(new GameObject("ProbeBag"), bag);
        MakePrefab(Model("ProbeComplete"), full);
        var args = new JObject
        {
            ["action"] = "catalog",
            ["query"] = "Probe",
        };
        var catalog = Read(args);
        Require(catalog["avatars"].Count() == 2 && catalog["prefabs"].Count() == 3, "catalog returns explicit avatar ids and matching Prefabs");
        args["action"] = "preview";
        args["avatar"] = target.GetInstanceID();
        args["items"] = new JArray(
            new JObject { ["path"] = pin, ["kind"] = "accessory" },
            new JObject { ["path"] = bag, ["kind"] = "accessory" },
            new JObject { ["path"] = full, ["kind"] = "outfit" });
        var plan = Read(args);
        Require(plan["entries"].Count(e => (string)e["status"] == "ready") == 2 && target.transform.childCount == 0,
            "preview is read-only and blocks full avatars");
        args["action"] = "apply";
        args["stamp"] = (string)plan["stamp"];
        target.name = "Moved Avatar";
        Require(VrcAssembly.HandleCommand(args) is ErrorResponse && target.transform.childCount == 0,
            "stale preview cannot modify a changed target");
        target.name = "Avatar";
        args["action"] = "preview";
        args["stamp"] = (string)Read(args)["stamp"];
        args["action"] = "apply";
        Require((int)Read(args)["applied"] == 2 && target.transform.Find("ProbePin") != null &&
            target.transform.Find("ProbeBag") != null && other.transform.childCount == 0,
            "only the selected avatar receives the two eligible assets");
        Require(string.IsNullOrEmpty(target.scene.path), "apply does not save the scene");
        args["action"] = "preview";
        Require(Read(args)["entries"].Count(e => (string)e["status"] == "skipped") == 2,
            "already installed Prefabs are skipped on repeat");
        Undo.PerformUndo();
        Require(target.transform.childCount == 0 && other.transform.childCount == 0,
            "one Undo reverts the complete batch");
        Debug.Log("AI_ASSEMBLY_PROBE PASS");
    }
}
