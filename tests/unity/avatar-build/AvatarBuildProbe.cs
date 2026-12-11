using System;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Threading.Tasks;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.UIElements;
using VRC.SDK3.Avatars.ScriptableObjects;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3A.Editor;
using VRC.SDKBase.Editor;
using VRC.SDKBase.Editor.BuildPipeline;
using Debug = UnityEngine.Debug;

// This probe runs only in the disposable Windows Avatar project created by the benchmark.
public sealed class AvatarBuildProbe : IVRCSDKBuildRequestedCallback, IVRCSDKPreprocessAvatarCallback
{
    const BindingFlags Instance = BindingFlags.Instance | BindingFlags.NonPublic;
    const string SceneName = "Avatar Dynamics Robot Avatar PC";
    const string BundlePreference = "currentBuildingAssetBundlePath";
    const string ShaderPreference = "VRC.SDKBase_StripAllShaders";
    const string ModularParameter = "VrcLibraryBuildProbe";
    static Stopwatch clock;
    static bool blockBuild;
    static int requests;
    static int preprocesses;
    static string run;

    public int callbackOrder => int.MinValue;

    public bool OnBuildRequested(VRCSDKRequestedBuildType type)
    {
        if (type != VRCSDKRequestedBuildType.Avatar || clock == null) return true;
        requests++;
        Mark("build requested");
        return !blockBuild;
    }

    public bool OnPreprocessAvatar(GameObject avatar)
    {
        if (clock == null) return true;
        preprocesses++;
        Mark("preprocess started");
        return true;
    }

    static void Mark(string message)
    {
        if (clock != null)
            Debug.Log(string.Format(CultureInfo.InvariantCulture,
                "AVATAR_BENCH {0} {1:F1} {2}", run, clock.Elapsed.TotalMilliseconds, message));
    }

    public static async void Run()
    {
        var exitCode = 1;
        VRCSdkControlPanel panel = null;
        var localLow = typeof(VRC.Tools).GetField("_cachedLocalLowPath", BindingFlags.Static | BindingFlags.NonPublic);
        var originalLocalLow = localLow.GetValue(null);
        var library = Path.GetFullPath("Library/AvatarBuildProbe");
        var avatars = Path.Combine(library, "VRChat", "VRChat", "Avatars");
        var hadBundlePreference = EditorPrefs.HasKey(BundlePreference);
        var originalBundlePreference = EditorPrefs.GetString(BundlePreference);
        var hadShaderPreference = EditorPrefs.HasKey(ShaderPreference);
        var originalShaderPreference = EditorPrefs.GetBool(ShaderPreference);
        try
        {
            // Keep the SDK's normal copy behavior inside the fixture project and protect any
            // open project's last bundle from the SDK's background cleanup.
            Directory.CreateDirectory(avatars);
            localLow.SetValue(null, library);
            EditorPrefs.DeleteKey(BundlePreference);
            // Plain timestamp markers avoid logging a managed stack trace on every progress event.
            Application.SetStackTraceLogType(LogType.Log, StackTraceLogType.None);
            var scenePath = AssetDatabase.FindAssets("t:Scene", new[] { "Packages/com.vrchat.avatars/Samples", "Assets" })
                .Select(AssetDatabase.GUIDToAssetPath)
                .Single(path => Path.GetFileNameWithoutExtension(path) == SceneName);
            EditorSceneManager.OpenScene(scenePath, OpenSceneMode.Single);
            var descriptor = UnityEngine.Object.FindObjectsOfType<VRCAvatarDescriptor>().Single();
            var avatar = descriptor.gameObject;
            avatar.name = "VrcLibraryAvatarBuildProbe-" + Path.GetFileName(Directory.GetCurrentDirectory());
            var withNdmf = File.Exists("with-ndmf.txt");
            if (withNdmf) AddNdmfComponents(avatar);
            panel = EditorWindow.GetWindow<VRCSdkControlPanel>();
            await Task.Delay(500);
            if (!VRCSdkControlPanel.TryGetBuilder<IVRCSdkAvatarBuilderApi>(out var sdk))
                throw new InvalidOperationException("SDK Avatar builder was not registered");

            var panelEnabled = PreparePanelAction(panel, sdk, descriptor);
            string bundle = null;
            string buildError = null;
            sdk.OnSdkBuildStart += (_, __) => Mark("SDK start");
            sdk.OnSdkBuildProgress += (_, message) => Mark("progress " + message);
            sdk.OnSdkBuildSuccess += (_, path) => { bundle = path; Mark("SDK success"); };
            sdk.OnSdkBuildError += (_, error) => { buildError = error; Mark("SDK error " + error); };
            sdk.OnSdkBuildFinish += (_, __) => Mark("SDK finish");
            sdk.OnSdkUploadStart += (_, __) => throw new InvalidOperationException("Unexpected upload");

            var modes = new[] { true, false, false, true, false, true, true, false };
            string contents = null;
            for (var i = 0; i < modes.Length; i++)
            {
                var fromPanel = modes[i];
                run = $"{i + 1}-{(fromPanel ? "panel" : "api")}";
                requests = preprocesses = 0;
                bundle = buildError = null;
                clock = Stopwatch.StartNew();
                Mark("start");
                if (fromPanel)
                {
                    var action = typeof(VRCSdkControlPanelAvatarBuilder).GetMethod("OnBuildAndTestAction", Instance);
                    action.Invoke(sdk, null);
                    while (!panelEnabled() && buildError == null && clock.Elapsed < TimeSpan.FromMinutes(3))
                        await Task.Delay(15);
                    if (buildError == null && !panelEnabled())
                        throw new TimeoutException("SDK panel controls did not return to idle");
                    Mark("panel controls restored");
                }
                else
                {
                    await sdk.BuildAndTest(avatar);
                    Mark("API task returned");
                }

                if (buildError != null || bundle == null || requests != 1 || preprocesses != 1)
                    throw new InvalidOperationException($"Build did not complete through the SDK: {buildError}; callbacks {requests}/{preprocesses}");

                var info = new FileInfo(bundle);
                if (info.DirectoryName != avatars || !info.Exists || info.Length == 0)
                    throw new IOException("SDK did not write a local test bundle in the fixture: " + bundle);
                Mark($"bundle {info.Length} bytes {bundle}");
                clock = null;
                var currentContents = ReadContents(bundle, withNdmf);
                if (contents != null && currentContents != contents)
                    throw new InvalidOperationException("Bundle contents differ across runs: " + currentContents);
                contents = currentContents;
                await Task.Delay(700);
            }

            Debug.Log("AVATAR_BENCH bundle contents " + contents);
            if (!withNdmf)
            {
                run = "invalid-api";
                requests = preprocesses = 0;
                bundle = buildError = null;
                avatar.name += "-invalid";
                descriptor.customExpressions = true;
                var parameters = ScriptableObject.CreateInstance<VRCExpressionParameters>();
                parameters.parameters = Array.Empty<VRCExpressionParameters.Parameter>();
                AssetDatabase.CreateAsset(parameters, "Assets/InvalidBuildParameters.asset");
                descriptor.expressionParameters = parameters;
                descriptor.expressionsMenu = null;
                clock = Stopwatch.StartNew();
                try
                {
                    await sdk.BuildAndTest(avatar);
                    throw new InvalidOperationException("SDK accepted an Avatar with an invalid expression menu");
                }
                catch (BuilderException) when (requests == 1 && preprocesses == 1 && bundle == null &&
                                               buildError != null && buildError.Contains("validation"))
                {
                    Mark("invalid expressions rejected");
                }
                clock = null;
            }

            run = "blocked-api";
            requests = preprocesses = 0;
            bundle = buildError = null;
            blockBuild = true;
            clock = Stopwatch.StartNew();
            try
            {
                await sdk.BuildAndTest(avatar);
                throw new InvalidOperationException("SDK did not honor the build request callback");
            }
            catch (BuildBlockedException) when (requests == 1 && preprocesses == 0 && bundle == null && buildError != null)
            {
                Mark("callback blocked build");
            }
            clock = null;
            Debug.Log("AVATAR_BENCH PASS");
            exitCode = 0;
        }
        catch (Exception ex)
        {
            Debug.LogException(ex);
        }
        finally
        {
            if (panel != null) panel.Close();
            localLow.SetValue(null, originalLocalLow);
            if (hadBundlePreference) EditorPrefs.SetString(BundlePreference, originalBundlePreference);
            else EditorPrefs.DeleteKey(BundlePreference);
            if (hadShaderPreference) EditorPrefs.SetBool(ShaderPreference, originalShaderPreference);
            else EditorPrefs.DeleteKey(ShaderPreference);
            EditorApplication.Exit(exitCode);
        }
    }

    static void AddNdmfComponents(GameObject avatar)
    {
        var modularAvatar = TypeCache.GetTypesDerivedFrom<MonoBehaviour>()
            .Single(type => type.FullName == "nadena.dev.modular_avatar.core.ModularAvatarParameters");
        var traceAndOptimize = TypeCache.GetTypesDerivedFrom<MonoBehaviour>()
            .Single(type => type.FullName == "Anatawa12.AvatarOptimizer.TraceAndOptimize");
        var parameters = new SerializedObject(avatar.AddComponent(modularAvatar)).FindProperty("parameters");
        parameters.arraySize = 1;
        var parameter = parameters.GetArrayElementAtIndex(0);
        parameter.FindPropertyRelative("nameOrPrefix").stringValue = ModularParameter;
        var syncType = parameter.FindPropertyRelative("syncType");
        syncType.enumValueIndex = Array.IndexOf(syncType.enumNames, "Bool");
        parameters.serializedObject.ApplyModifiedPropertiesWithoutUndo();
        avatar.AddComponent(traceAndOptimize);
    }

    static string ReadContents(string path, bool withNdmf)
    {
        var bundle = AssetBundle.LoadFromFile(path);
        if (bundle == null) throw new IOException("Could not read the local test bundle");
        try
        {
            var root = bundle.LoadAllAssets<GameObject>().Single(obj => obj.GetComponent<VRCAvatarDescriptor>());
            var descriptor = root.GetComponent<VRCAvatarDescriptor>();
            var parameters = descriptor.expressionParameters?.parameters.Select(parameter => parameter.name).ToArray()
                ?? Array.Empty<string>();
            if (withNdmf && !parameters.Contains(ModularParameter))
                throw new InvalidOperationException("Modular Avatar did not apply the fixture parameter");
            return $"renderers={root.GetComponentsInChildren<Renderer>(true).Length}; parameters={string.Join(",", parameters)}";
        }
        finally
        {
            bundle.Unload(true);
        }
    }

    // Mount real SDK controls in a fixture without signing in. The baseline invokes the SDK's
    // Build & Test click handler with its normal callbacks. The comparison uses only public APIs.
    static Func<bool> PreparePanelAction(VRCSdkControlPanel panel, IVRCSdkAvatarBuilderApi sdk, VRCAvatarDescriptor avatar)
    {
        var type = typeof(VRCSdkControlPanelAvatarBuilder);
        type.GetField("_selectedAvatar", BindingFlags.Static | BindingFlags.NonPublic).SetValue(null, avatar);
        type.GetProperty("IsNewAvatar", Instance).SetValue(sdk, true);
        Set("_infoFoldout", new Foldout());
        Set("_saveChangesButton", new Button());
        Set("_discardChangesButton", new Button());
        Set("_thumbnail", Create("_thumbnail"));
        var selector = Create("_avatarSelector");
        selector.GetType().GetField("_popupField", Instance)
            .SetValue(selector, new PopupField<VRC.SDKBase.VRC_AvatarDescriptor>());
        Set("_avatarSelector", selector);
        var progress = (VisualElement)Create("_builderProgress");
        panel.rootVisualElement.Add(progress);
        Set("_builderProgress", progress);
        var enabled = type.GetProperty("UiEnabled", Instance);
        enabled.SetValue(sdk, true);
        return () => (bool)enabled.GetValue(sdk);

        void Set(string name, object value) => type.GetField(name, Instance).SetValue(sdk, value);
        object Create(string name) => Activator.CreateInstance(type.GetField(name, Instance).FieldType);
    }
}
