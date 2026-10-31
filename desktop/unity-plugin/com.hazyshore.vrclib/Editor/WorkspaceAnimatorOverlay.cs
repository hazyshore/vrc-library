using System;
using System.Collections;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.Animations;
using ReorderableList = UnityEditorInternal.ReorderableList;
using UnityEngine;
using UnityEngine.UIElements;

namespace Hazyshore.VrcLibrary.Editor
{
    [InitializeOnLoad] internal static class WorkspaceAnimatorOverlay
    {
        const string Prefix = "vrclib.animator.info.";
        const string SettingsPath = "Preferences/VRC素材库/Animator 信息";
        sealed class ListBinding
        {
            internal ReorderableList list;
            internal ReorderableList.ElementCallbackDelegate original, wrapper;
        }
        sealed class Binding
        {
            internal EditorWindow window;
            internal IMGUIContainer overlay;
            internal Action draw;
            internal ListBinding layers, parameters;
        }
        static readonly Dictionary<int,Binding> bindings = new Dictionary<int,Binding>();
        static double nextSync;
        internal static bool OriginalNodes { get; private set; }
        internal static bool OriginalLayers { get; private set; }
        internal static bool OriginalParameters { get; private set; }
        internal static bool Enabled { get => EditorPrefs.GetBool(Prefix+"enabled",true); set { EditorPrefs.SetBool(Prefix+"enabled",value); Sync(); } }
        // 每个节点每次重绘都要读，EditorPrefs 在 Windows 上是注册表；Sync 时重新读。
        static readonly Dictionary<string,bool> options = new Dictionary<string,bool>();
        internal static bool Option(string name)
        {
            if (!options.TryGetValue(name,out var value)) options[name] = value = EditorPrefs.GetBool(Prefix+name,true);
            return value;
        }
        static WorkspaceAnimatorOverlay()
        {
            EditorApplication.update += Update;
            AssemblyReloadEvents.beforeAssemblyReload += RestoreAll;
        }
        [MenuItem("VRC 素材库/Animator 信息/原生图显示信息",priority = 120)]
        static void Toggle() => Enabled = !Enabled;
        [MenuItem("VRC 素材库/Animator 信息/原生图显示信息",true)]
        static bool ToggleCheck() { Menu.SetChecked("VRC 素材库/Animator 信息/原生图显示信息",Enabled); return true; }
        [MenuItem("VRC 素材库/Animator 信息/显示设置",priority = 121)]
        static void Settings() => SettingsService.OpenUserPreferences(SettingsPath);
        [SettingsProvider] static SettingsProvider Provider() => new SettingsProvider(SettingsPath,SettingsScope.User) { label = "Animator 信息", guiHandler = _ => SettingsGUI() };
        static void Update()
        {
            if (EditorApplication.timeSinceStartup < nextSync || EditorApplication.isCompiling) return;
            nextSync = EditorApplication.timeSinceStartup+.3; Sync();
        }
        internal static bool IsBound(EditorWindow window) => window && bindings.ContainsKey(window.GetInstanceID());
        internal static void Sync()
        {
            options.Clear();
            var windows = Enabled ? Resources.FindObjectsOfTypeAll<EditorWindow>().Where(w => w.GetType().FullName == "UnityEditor.Graphs.AnimatorControllerTool").ToArray() : Array.Empty<EditorWindow>();
            if (windows.Length == 0 && bindings.Count == 0) return; // 这里每 0.3 秒跑一次，没开 Animator 就别查 Harmony 补丁
            OriginalNodes = HasRatsPatch("UnityEditor.Graphs.AnimationStateMachine.StateNode","NodeUI");
            OriginalLayers = HasRatsPatch("UnityEditor.Graphs.LayerControllerView","OnDrawLayer");
            OriginalParameters = HasRatsPatch("UnityEditor.Graphs.ParameterControllerView+Element","OnGUI");
            foreach (var pair in bindings.ToArray())
            {
                var b = pair.Value;
                if (!Enabled || !b.window || !ReferenceEquals(WorkspaceTreeCommands.Member(b.window,"m_GraphOverlayUI"),b.overlay) || b.overlay.panel == null)
                { Restore(b); bindings.Remove(pair.Key); }
            }
            foreach (var window in windows)
            {
                if (!bindings.TryGetValue(window.GetInstanceID(),out var b))
                {
                    var overlay = WorkspaceTreeCommands.Member(window,"m_GraphOverlayUI") as IMGUIContainer;
                    if (overlay == null || overlay.panel == null) continue;
                    b = new Binding { window = window, overlay = overlay };
                    var captured = b; b.draw = () => Draw(captured); overlay.onGUIHandler += b.draw;
                    bindings.Add(window.GetInstanceID(),b); window.Repaint();
                }
                BindList(b,true); BindList(b,false);
            }
        }
        static bool HasRatsPatch(string typeName, string methodName)
        {
            var harmony = AppDomain.CurrentDomain.GetAssemblies().Select(a => a.GetType("HarmonyLib.Harmony")).FirstOrDefault(t => t != null);
            var type = Type.GetType(typeName+",UnityEditor.Graphs");
            if (harmony == null || type == null) return false;
            var target = type.GetMethods(BindingFlags.Instance|BindingFlags.NonPublic|BindingFlags.Public).FirstOrDefault(m => m.Name == methodName);
            var getPatchInfo = harmony.GetMethod("GetPatchInfo",BindingFlags.Static|BindingFlags.Public,null,new[] { typeof(MethodBase) },null);
            if (target == null || getPatchInfo == null) return false;
            var info = getPatchInfo.Invoke(null,new object[] { target });
            return WorkspaceTreeCommands.Member(info,"Owners") is IEnumerable owners && owners.Cast<object>().Any(o => Convert.ToString(o) == "Razgriz.RATS");
        }
        static void BindList(Binding b, bool layers)
        {
            var editor = WorkspaceTreeCommands.Member(b.window,layers ? "m_LayerEditor" : "m_ParameterEditor");
            var list = WorkspaceTreeCommands.Member(editor,layers ? "m_LayerList" : "m_ParameterList") as ReorderableList;
            var old = layers ? b.layers : b.parameters;
            bool enabled = layers ? !OriginalLayers && Option("layerLabels") : !OriginalParameters && Option("parameterLabels");
            if (old != null && (!enabled || old.list != list || old.list.drawElementCallback != old.wrapper))
            { RestoreList(old); if (layers) b.layers = null; else b.parameters = null; old = null; }
            if (!enabled || old != null || list == null || list.drawElementCallback == null) return;
            var binding = new ListBinding { list = list, original = list.drawElementCallback };
            binding.wrapper = (rect,index,selected,focused) =>
            {
                binding.original(rect,index,selected,focused);
                if (Event.current.type != EventType.Repaint) return;
                var controller = WorkspaceTreeCommands.Member(b.window,"animatorController") as AnimatorController;
                if (!controller) return;
                if (layers && !OriginalLayers) WorkspaceAnimatorRatsDisplay.Layer(rect,controller,index);
                if (!layers && !OriginalParameters && index >= 0 && index < list.list.Count)
                {
                    var entry = list.list[index];
                    var parameter = entry as AnimatorControllerParameter ?? WorkspaceTreeCommands.Member(entry,"m_Parameter") as AnimatorControllerParameter;
                    if (parameter != null) WorkspaceAnimatorRatsDisplay.Parameter(rect,parameter);
                }
            };
            list.drawElementCallback = binding.wrapper;
            if (layers) b.layers = binding; else b.parameters = binding;
        }
        static void RestoreList(ListBinding binding)
        { if (binding?.list != null && binding.list.drawElementCallback == binding.wrapper) binding.list.drawElementCallback = binding.original; }
        static void Restore(Binding b)
        {
            if (b.overlay != null) b.overlay.onGUIHandler -= b.draw;
            RestoreList(b.layers); RestoreList(b.parameters); if (b.window) b.window.Repaint();
        }
        static void RestoreAll() { foreach (var b in bindings.Values) Restore(b); bindings.Clear(); }
        static void Draw(Binding b)
        {
            if (Event.current.type != EventType.Repaint || OriginalNodes) return;
            var controller = WorkspaceTreeCommands.Member(b.window,"animatorController") as AnimatorController;
            if (!controller) return;
            var gui = WorkspaceTreeCommands.Member(b.window,"activeGraphGUI"); var graph = WorkspaceTreeCommands.Member(gui,"graph");
            if (!(WorkspaceTreeCommands.Member(graph,"nodes") is IEnumerable nodes)) return;
            var graphElement = WorkspaceTreeCommands.Member(b.window,"m_GraphUI") as VisualElement;
            if (graphElement == null) return;
            int layer = WorkspaceTreeCommands.Member(b.window,"selectedLayerIndex") is int value ? value : 0;
            if (layer < 0 || layer >= controller.layers.Length) return;
            RuntimeAnimatorController source = controller;
            var animator = WorkspaceTreeCommands.Member(b.window,"previewAnimator") as Animator;
            if (animator && WorkspaceAnimatorData.Resolve(animator.runtimeAnimatorController) == controller) source = animator.runtimeAnimatorController;
            foreach (var node in nodes)
            {
                if (!(WorkspaceTreeCommands.Member(node,"position") is Rect position)) continue;
                var rect = graphElement.ChangeCoordinatesTo(b.overlay,position);
                if (rect.width < 70 || !b.overlay.contentRect.Overlaps(rect)) continue;
                if (WorkspaceTreeCommands.Member(node,"state") is AnimatorState state)
                    WorkspaceAnimatorRatsDisplay.Node(rect,state,controller,source,layer);
                else if (node.GetType().Name == "StateMachineNode" && WorkspaceTreeCommands.Member(node,"stateMachine") is AnimatorStateMachine machine)
                    WorkspaceAnimatorRatsDisplay.Machine(rect,machine);
            }
        }
        internal static void SettingsGUI()
        {
            GUILayout.Label("Animator 节点内信息 · RATS 显示逻辑",EditorStyles.boldLabel);
            bool enabled = EditorGUILayout.Toggle("启用信息显示",Enabled); if (enabled != Enabled) Enabled = enabled;
            foreach (var option in new[] { ("motion","节点内动画名"),("flags","WD / B / S / M 标记"),("icons","循环与空动画提示"),("layerLabels","图层 WD / 混用 / 空层"),("parameterLabels","参数类型") })
            {
                bool old = Option(option.Item1), value = EditorGUILayout.Toggle(option.Item2,old);
                if (old != value) { EditorPrefs.SetBool(Prefix+option.Item1,value); Sync(); foreach (var b in bindings.Values) b.window.Repaint(); }
            }
            GUILayout.Space(8);
            GUILayout.Label("WD：Write Defaults　B：状态行为　S：速度参数　M：时间参数",EditorStyles.wordWrappedLabel);
            GUILayout.Label("亮色表示启用，淡色表示未启用；悬停查看动画、行为和参数详情。按住 Alt 查看全部标记。",EditorStyles.wordWrappedLabel);
            GUILayout.Space(8); GUILayout.Label("显示代码改编自 RATS · Copyright (c) 2023 Razgriz · MIT",EditorStyles.wordWrappedMiniLabel);
            if (OriginalNodes) EditorGUILayout.HelpBox("已检测到原版 RATS 的节点绘制，当前由原版显示；素材库不叠加第二套标签。",MessageType.Info);
        }
    }
}
