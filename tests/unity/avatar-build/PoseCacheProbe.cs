using System;
using System.IO;
using System.Reflection;
using Hazyshore.AvatarBuilder;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using Object = UnityEngine.Object;

// Run with -executeMethod PoseCacheProbe.Run in a disposable project with the builder installed.
public static class PoseCacheProbe
{
    static readonly Type Cache = typeof(LocalAvatarBuild).Assembly.GetType("Hazyshore.AvatarBuilder.PoseThumbnailCache", true);
    static object Call(string method, params object[] args) =>
        Cache.GetMethod(method, BindingFlags.NonPublic | BindingFlags.Static).Invoke(null, args);

    [Serializable] class CameraOptions { public float distance = 1; }

    public static void Run()
    {
        int exit = 1;
        try
        {
            string folder = "Assets/PoseProbe-" + Guid.NewGuid().ToString("N");
            AssetDatabase.CreateFolder("Assets", Path.GetFileName(folder));
            var clip = new AnimationClip();
            var other = new AnimationClip();
            AssetDatabase.CreateAsset(clip, folder + "/Pose.anim");
            AssetDatabase.CreateAsset(other, folder + "/Other.anim");
            var scene = EditorSceneManager.NewScene(NewSceneSetup.EmptyScene);
            var avatar = new GameObject("Avatar");
            EditorSceneManager.SaveScene(scene, folder + "/Scene.unity");
            var rt = new RenderTexture(2, 2, 0);
            var camera = new CameraOptions();
            var expected = new Color32(29, 88, 180, 255);
            void Capture(AnimationClip pose, bool shouldRender)
            {
                object[] args = { pose, camera, rt, null, null };
                bool render = (bool)Call("Read", args);
                if (render != shouldRender) throw new Exception("Unexpected capture decision for " + pose.name);
                var texture = (Texture2D)args[3];
                if (render)
                {
                    texture = new Texture2D(2, 2, TextureFormat.RGBA32, false);
                    texture.SetPixels32(new[] { expected, expected, expected, expected });
                    texture.Apply();
                }
                else if (!texture.GetPixels32()[0].Equals(expected)) throw new Exception("Cached pixels differ");
                Call("Store", args[4], texture);
                Object.DestroyImmediate(texture);
            }
            void Finish() { Call("Commit", avatar); Call("End"); }

            Call("Begin", avatar, true);
            Capture(clip, true); Capture(other, true); Finish();
            AnimationUtility.SetEditorCurve(clip, EditorCurveBinding.FloatCurve("", typeof(Transform), "m_LocalPosition.x"),
                AnimationCurve.Constant(0, 1, 3));
            Call("Begin", avatar, true);
            Capture(clip, true); Capture(other, false);
            camera.distance = 2;
            Capture(other, true); Finish();
            Call("Imported", (object)new[] { scene.path });
            Call("Begin", avatar, true);
            Capture(other, true); Finish();
            Call("Begin", avatar, false); Call("End");
            Call("Begin", avatar, true);
            Capture(other, true); Call("Discard"); Call("End");
            Call("Begin", avatar, true);
            Capture(other, true); Call("End");
            Object.DestroyImmediate(rt);
            Debug.Log("POSE CACHE PASS");
            exit = 0;
        }
        catch (Exception e) { Debug.LogException(e); }
        finally { EditorApplication.Exit(exit); }
    }
}
