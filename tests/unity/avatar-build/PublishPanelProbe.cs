using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using System.Threading.Tasks;
using Hazyshore.AvatarBuilder;
using UnityEditor;
using UnityEditor.SceneManagement;
using UnityEngine;
using UnityEngine.UIElements;
using VRC.SDK3.Avatars.Components;
using VRC.SDK3A.Editor;
using VRC.SDKBase;
using VRC.SDKBase.Editor;

// Offline integration check. Mount the SDK's actual build/action widget in a fixture.
// Exercise preparation and the SDK build-boundary events; never invoke the publish button.
public static class PublishPanelProbe
{
    const string Menu = "VRC 素材库/Avatar 测试与上传/上传到 VRChat...";
    const string Publish = "Build & Publish Your Avatar Online";
    const BindingFlags Instance = BindingFlags.Instance | BindingFlags.NonPublic;
    public static async void Run()
    {
        var exit = 1;
        var previousBuildType = VRC_SdkBuilder.ActiveBuildType;
        VRCSdkControlPanel panel = null;
        PopupField<string> dropdown = null;
        string initialChoice = null;
        try
        {
            var path = AssetDatabase.FindAssets("t:Scene", new[] { "Packages/com.vrchat.avatars/Samples" })
                .Select(AssetDatabase.GUIDToAssetPath).Single(s => s.EndsWith("Robot Avatar PC.unity"));
            EditorSceneManager.OpenScene(path);
            var avatar = UnityEngine.Object.FindObjectOfType<VRCAvatarDescriptor>();
            Selection.activeGameObject = avatar.transform.GetChild(0).gameObject;
            var menuType = typeof(LocalAvatarBuild).Assembly.GetType("Hazyshore.AvatarBuilder.AvatarBuildMenu", true);
            var check = menuType.GetMethod("CheckTarget", BindingFlags.Static | BindingFlags.NonPublic);
            var missing = (string)check.Invoke(null, new object[] { null, false, null });
            if (missing == null || !missing.Contains("Hierarchy")) throw new Exception("Missing selection has no recovery hint");
            avatar.gameObject.SetActive(false);
            var inactive = (string)check.Invoke(null, new object[] { avatar.gameObject, false, null });
            avatar.gameObject.SetActive(true);
            if (inactive == null || !inactive.Contains("启用它")) throw new Exception("Inactive avatar has no recovery hint");
            Selection.activeGameObject = avatar.transform.GetChild(0).gameObject;
            var selected = new object[] { Selection.activeGameObject, false, null };
            if (check.Invoke(null, selected) != null || !ReferenceEquals(selected[2], avatar))
                throw new Exception("Child selection did not resolve to the avatar");
            panel = EditorWindow.GetWindow<VRCSdkControlPanel>();
            await Task.Delay(500);
            if (!VRCSdkControlPanel.TryGetBuilder<IVRCSdkAvatarBuilderApi>(out var sdk)) throw new Exception("No SDK builder");
            var root = new VisualElement();
            panel.rootVisualElement.Insert(0, root);
            var tab = new Button { name = "tab-builder" };
            root.Add(tab);
            tab.clicked += () => tab.AddToClassList("active");
            sdk.CreateBuildGUI(root);
            dropdown = root.Q<PopupField<string>>("build-type-dropdown");
            initialChoice = dropdown.value;
            dropdown.value = "Build & Test Your Avatar";
            var sdkType = typeof(VRCSdkControlPanelAvatarBuilder);
            var selectorField = sdkType.GetField("_avatarSelector", Instance);
            var selector = Activator.CreateInstance(selectorField.FieldType);
            selector.GetType().GetField("_popupField", Instance).SetValue(selector,
                new PopupField<VRC_AvatarDescriptor>(new List<VRC_AvatarDescriptor> { avatar }, 0));
            selectorField.SetValue(sdk, selector);
            var starts = 0;
            sdk.OnSdkUploadStart += (_, __) => starts++;
            if (!EditorApplication.ExecuteMenuItem(Menu)) throw new Exception("Missing publish menu");
            var end = EditorApplication.timeSinceStartup + 10;
            while (dropdown.value != Publish && EditorApplication.timeSinceStartup < end) await Task.Delay(50);
            if (dropdown.value != Publish || sdk.SelectedAvatar != avatar.gameObject ||
                !root.Q<Button>("main-action-button").text.Contains("Build & Publish"))
                throw new Exception("SDK confirmation form was not configured");
            var adapter = typeof(LocalAvatarBuild).Assembly.GetType("Hazyshore.AvatarBuilder.PublishAvatarBuild", true);
            var scope = adapter.GetField("optimization", BindingFlags.Static | BindingFlags.NonPublic);
            var buildStart = (EventHandler<object>)sdkType.GetField("OnSdkBuildStart", Instance).GetValue(sdk);
            VRC_SdkBuilder.ActiveBuildType = VRC_SdkBuilder.BuildType.Publish;
            buildStart(sdk, avatar.gameObject);
            if (scope.GetValue(null) == null) throw new Exception("Publish build optimization missing");
            var finish = (EventHandler<string>)sdkType.GetField("OnSdkBuildFinish", Instance).GetValue(sdk);
            finish(sdk, "fixture");
            if (scope.GetValue(null) != null || starts != 0) throw new Exception("Unexpected scope or upload");
            var listening = adapter.GetField("builder", BindingFlags.Static | BindingFlags.NonPublic);
            var failure = (EventHandler<string>)sdkType.GetField("OnSdkUploadError", Instance).GetValue(sdk);
            failure(sdk, "fixture cancellation");
            if (listening.GetValue(null) != null) throw new Exception("Upload cancellation left a listener");
            dropdown.value = "Build & Test Your Avatar";
            if (!EditorApplication.ExecuteMenuItem(Menu)) throw new Exception("Publish retry disabled");
            end = EditorApplication.timeSinceStartup + 10;
            while (dropdown.value != Publish && EditorApplication.timeSinceStartup < end) await Task.Delay(50);
            if (listening.GetValue(null) == null) throw new Exception("Retry did not arm publish");
            VRC_SdkBuilder.ActiveBuildType = VRC_SdkBuilder.BuildType.Test;
            buildStart = (EventHandler<object>)sdkType.GetField("OnSdkBuildStart", Instance).GetValue(sdk);
            buildStart(sdk, avatar.gameObject);
            if (scope.GetValue(null) != null || listening.GetValue(null) != null || starts != 0)
                throw new Exception("Unrelated test build consumed a publish scope");
            dropdown.value = "Build & Test Your Avatar";
            if (!EditorApplication.ExecuteMenuItem(Menu)) throw new Exception("Missing publish menu on final retry");
            end = EditorApplication.timeSinceStartup + 10;
            while (dropdown.value != Publish && EditorApplication.timeSinceStartup < end) await Task.Delay(50);
            VRC_SdkBuilder.ActiveBuildType = VRC_SdkBuilder.BuildType.Publish;
            ((EventHandler<object>)sdkType.GetField("OnSdkBuildStart", Instance).GetValue(sdk))(sdk, avatar.gameObject);
            var success = (EventHandler<string>)sdkType.GetField("OnSdkUploadSuccess", Instance).GetValue(sdk);
            var notifications = 0;
            void OnLog(string message, string stack, LogType type)
            {
                if (message.StartsWith("[Avatar 构建] SDK 已确认上传成功：")) notifications++;
            }
            Application.logMessageReceived += OnLog;
            try
            {
                ((EventHandler<string>)sdkType.GetField("OnSdkBuildFinish", Instance).GetValue(sdk))(sdk, "fixture");
                if (notifications != 0) throw new Exception("Build completion triggered an upload notification");
                success(sdk, "fixture-success");
                success(sdk, "fixture-success");
                if (notifications != 1 || listening.GetValue(null) != null || starts != 0)
                    throw new Exception("Expected one notification for a completed upload");
            }
            finally { Application.logMessageReceived -= OnLog; }
            Debug.Log("PUBLISH PASS: cancellation, retry and single success notification verified; upload starts=0");
            exit = 0;
        }
        catch (Exception ex) { Debug.LogException(ex); }
        finally
        {
            if (dropdown != null && initialChoice != null) dropdown.value = initialChoice;
            VRC_SdkBuilder.ActiveBuildType = previousBuildType;
            if (panel) panel.Close();
            EditorApplication.Exit(exit);
        }
    }
}
