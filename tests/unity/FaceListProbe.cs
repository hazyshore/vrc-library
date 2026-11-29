using System;
using System.Linq;
using MCPForUnity.Editor.Helpers;
using MCPForUnity.Editor.Tools;
using Newtonsoft.Json.Linq;
using UnityEngine;
using VRC.SDK3.Avatars.Components;

public static class FaceListProbe
{
    public static JObject Read(JObject args)
    {
        var result = VrcFace.HandleCommand(args);
        if (result is ErrorResponse error) throw new Exception(error.Error);
        return JObject.FromObject(((SuccessResponse)result).Data);
    }

    public static void Run()
    {
        var avatar = new GameObject("FaceListFixture");
        avatar.AddComponent<VRCAvatarDescriptor>();
        var body = new GameObject("Body");
        body.transform.SetParent(avatar.transform);
        var renderer = body.AddComponent<SkinnedMeshRenderer>();
        var mesh = new Mesh { vertices = new[] { Vector3.zero, Vector3.up, Vector3.right } };
        mesh.triangles = new[] { 0, 1, 2 };
        var delta = Enumerable.Repeat(Vector3.up, 3).ToArray();
        for (int i = 0; i < 603; i++)
            mesh.AddBlendShapeFrame(i == 0 ? "vrc.filtered" : i == 601 ? "FACE_CUSTOM" : i == 602 ? "まばたき" : "eye_" + i, 100, delta, null, null);
        renderer.sharedMesh = mesh;
        renderer.SetBlendShapeWeight(602, 37.25f);
        JObject List(params JProperty[] options) => Read(new JObject(options) { ["target"] = avatar.name, ["action"] = "list" });
        var all = new System.Collections.Generic.List<string>();
        int offset = 0;
        do
        {
            var page = List(new JProperty("names_only", true), new JProperty("offset", offset));
            if ((int)page["total"] != 603 || (int)page["adjustable"] != 602 || (int)page["returned"] != page["blendShapes"].Count()) throw new Exception("counts");
            all.AddRange(page["blendShapes"].Values<string>());
            offset += (int)page["returned"];
            if (!(bool)page["hasMore"]) break;
            if ((int)page["nextOffset"] != offset || (int)page["returned"] == 0) throw new Exception("cursor");
        } while (offset < 1000);
        if (!all.SequenceEqual(Enumerable.Range(1, 602).Select(mesh.GetBlendShapeName))) throw new Exception("missing keys");
        var match = List(new JProperty("query", "face_custom"));
        if ((int)match["matched"] != 1 || (string)match["blendShapes"][0]["name"] != "FACE_CUSTOM" ||
            string.IsNullOrEmpty((string)match["blendShapes"][0]["hint"])) throw new Exception("late hint");
        var snapshot = List(new JProperty("all_weights", true));
        if ((int)snapshot["returned"] != 602 || (float)snapshot["blendShapes"][601]["weight"] != 37.25f ||
            renderer.GetBlendShapeWeight(602) != 37.25f) throw new Exception("snapshot");
        var noop = Read(new JObject { ["target"] = avatar.name, ["action"] = "set", ["weights"] = new JObject { ["まばたき"] = 37.25f } });
        if ((int)noop["applied"] != 0) throw new Exception("unchanged weight counted as an edit");
        Debug.Log("FACE_LIST_PROBE PASS");
        UnityEngine.Object.DestroyImmediate(avatar);
        UnityEngine.Object.DestroyImmediate(mesh);
    }
}
