// Compiled only into a disposable fixture DLL, never included in the shipped package.
using System;
using System.IO;
using System.Linq;
using System.Reflection;
using UnityEditor;
using UnityEditor.Animations;
using UnityEngine;
using UnityEngine.UIElements;
using ReorderableList = UnityEditorInternal.ReorderableList;

namespace Hazyshore.VrcLibrary.Editor
{
    public sealed class VRCAvatarParameterDriver : StateMachineBehaviour { public float value; }
    public static class AnimatorInfoProbe
    {
        const string Root = "Assets/AnimatorInfoFixture";
        static int checks, ticks, phase;
        static bool originalOverlay;
        static Animator runtimeAnimator;
        static double deadline;
        static EditorWindow tool;
        static AnimatorController controller;
        static AnimationClip clip, replacement;
        static AnimatorState idle, walk, empty;
        static string hash;
        static void Check(bool condition, string label) { if (!condition) throw new Exception(label); checks++; Debug.Log("ANIMATOR_CHECK "+label); }
        static void Guard()
        {
            if (!File.Exists("animator-info-disposable.fixture") || File.ReadAllText("animator-info-disposable.fixture") != "VRC animator info test only") throw new Exception("Not a disposable fixture");
        }
        public static void Run()
        {
            try { Guard(); originalOverlay=WorkspaceAnimatorOverlay.Enabled; Build(); StaticChecks(); OpenGraph(); EditorApplication.update+=Tick; }
            catch (Exception error) { Finish(error); }
        }
        static void Build()
        {
            Directory.CreateDirectory(Root); AssetDatabase.Refresh();
            controller=AnimatorController.CreateAnimatorControllerAtPath(Root+"/Controller.controller");
            controller.AddParameter("Speed",AnimatorControllerParameterType.Float); controller.AddParameter("Time",AnimatorControllerParameterType.Float);
            clip=new AnimationClip { name="Loop Clip", frameRate=60 }; clip.SetCurve("Mesh",typeof(Transform),"m_LocalPosition.x",AnimationCurve.Linear(0,0,1,1));
            var settings=AnimationUtility.GetAnimationClipSettings(clip); settings.loopTime=true; AnimationUtility.SetAnimationClipSettings(clip,settings); AssetDatabase.CreateAsset(clip,Root+"/Loop Clip.anim");
            replacement=new AnimationClip { name="Override Clip" }; replacement.SetCurve("Mesh",typeof(Transform),"m_LocalPosition.x",AnimationCurve.Linear(0,0,2,1)); AssetDatabase.CreateAsset(replacement,Root+"/Override Clip.anim");
            var machine=controller.layers[0].stateMachine;
            idle=machine.AddState("Idle",new Vector3(240,100)); idle.motion=clip; idle.writeDefaultValues=true; machine.defaultState=idle; idle.AddStateMachineBehaviour<VRCAvatarParameterDriver>();
            var tree=new BlendTree { name="Walk Blend", blendParameter="Speed" }; tree.AddChild(clip,0); tree.AddChild(replacement,1); AssetDatabase.AddObjectToAsset(tree,controller);
            walk=machine.AddState("Walk",new Vector3(560,100)); walk.motion=tree; walk.writeDefaultValues=false; walk.timeParameterActive=true; walk.timeParameter="Time"; walk.speedParameterActive=true; walk.speedParameter="Speed";
            idle.AddTransition(walk).AddCondition(AnimatorConditionMode.Greater,.5f,"Speed");
            empty=machine.AddState("Empty",new Vector3(560,300)); empty.writeDefaultValues=false;
            var sub=machine.AddStateMachine("Sub",new Vector3(240,300)); var rest=sub.AddState("Rest"); rest.motion=clip; rest.writeDefaultValues=true; sub.defaultState=rest;
            controller.AddLayer("Synced"); var layers=controller.layers; layers[1].syncedLayerIndex=0; layers[1].SetOverrideMotion(walk,replacement); controller.layers=layers;
            controller.AddLayer("Empty Layer"); AssetDatabase.SaveAssets(); hash=AssetDatabase.GetAssetDependencyHash(Root+"/Controller.controller").ToString();
        }
        static void StaticChecks()
        {
            var info=WorkspaceAnimatorRatsDisplay.Describe(idle,clip,idle.behaviours);
            Check(info.motionName=="Loop Clip","motion name contains no duration or clutter");
            Check(info.wd && info.behaviour && info.loop,"RATS WD B loop flags");
            Check(!info.speed && !info.time,"inactive S M remain distinguishable");
            Check(info.tooltip.Contains("60 FPS") && info.tooltip.Contains("VRCAvatarParameterDriver"),"extra details are in the tooltip");
            var blend=WorkspaceAnimatorRatsDisplay.Describe(walk,walk.motion,walk.behaviours);
            Check(blend.blend && blend.speed && blend.time && !blend.wd,"blend tree and active S M flags");
            var noMotion=WorkspaceAnimatorRatsDisplay.Describe(empty,null,empty.behaviours);
            Check(noMotion.emptyMotion && noMotion.motionName=="[none]","empty-state warning and compact name");
            var blank=new AnimationClip(); var blankInfo=WorkspaceAnimatorRatsDisplay.Describe(idle,blank,idle.behaviours);
            Check(blankInfo.emptyClip,"empty animation warning"); UnityEngine.Object.DestroyImmediate(blank);
            var rectangle=WorkspaceAnimatorRatsDisplay.MotionRect(200,40);
            Check(rectangle.xMin>=0 && rectangle.yMin>=0 && rectangle.xMax<=200 && rectangle.yMax<=40,"motion label stays inside the node");
            var wd=WorkspaceAnimatorRatsDisplay.LayerStatus(controller.layers[0].stateMachine);
            Check(wd.on==2 && wd.off==2,"layer WD summary includes nested states");
            Check(WorkspaceAnimatorRatsDisplay.LayerStatus(controller.layers[2].stateMachine)==(0,0),"empty-layer summary");
            Check(WorkspaceAnimatorData.EffectiveMachine(controller,1)==controller.layers[0].stateMachine,"synced layer resolves source state machine");
            Check(WorkspaceAnimatorData.EffectiveMotion(controller,walk,1,controller)==replacement,"synced layer uses its actual motion");
            var overrides=new AnimatorOverrideController(controller); overrides[clip]=replacement;
            Check(WorkspaceAnimatorData.Resolve(overrides)==controller,"override controller resolution");
            Check(WorkspaceAnimatorData.EffectiveMotion(controller,idle,0,overrides)==replacement,"node displays effective override clip");
            UnityEngine.Object.DestroyImmediate(overrides);
            var methods=typeof(WorkspaceAnimatorWindow).GetMethods(BindingFlags.Public|BindingFlags.NonPublic|BindingFlags.Instance|BindingFlags.Static);
            Check(!methods.Any(m=>m.GetCustomAttributes(typeof(MenuItem),false).Length>0),"retired report has no menu entry");
            Check(AssetDatabase.GetAssetDependencyHash(Root+"/Controller.controller").ToString()==hash,"display data leaves controller unchanged");
        }
        static void OpenGraph()
        {
            AssetDatabase.OpenAsset(controller); tool=EditorWindow.GetWindow(Type.GetType("UnityEditor.Graphs.AnimatorControllerTool,UnityEditor.Graphs")); tool.Show(); tool.Focus();
            WorkspaceTreeCommands.Set(tool,"animatorController",controller); WorkspaceAnimatorOverlay.Enabled=true;
        }
        static void Tick()
        {
            try
            {
                if (++ticks<40) return;
                if (phase==1)
                {
                    if (EditorApplication.timeSinceStartup>deadline) throw new Exception("Runtime initialization timed out");
                    if (!EditorApplication.isPlaying || !runtimeAnimator || !runtimeAnimator.isInitialized) return;
                    Check(runtimeAnimator.GetCurrentAnimatorStateInfo(0).normalizedTime>0,"native Animator still runs");
                    Check(Resources.FindObjectsOfTypeAll<WorkspaceAnimatorWindow>().Length==0,"old report window closes on upgrade");
                    Check(tool.rootVisualElement.Q("vrclib-animator-info")==null,"no report button in Play mode");
                    Check(AssetDatabase.GetAssetDependencyHash(Root+"/Controller.controller").ToString()==hash,"render and Play do not alter inspected controller");
                    phase=2; ticks=0; return;
                }
                if (phase==2) { Finish(null); return; }
                WorkspaceAnimatorOverlay.Sync();
                if (File.Exists("rats-display-reference.fixture"))
                {
                    Check(WorkspaceAnimatorOverlay.OriginalNodes,"actual RATS node patch detected and yielded to");
                    Check(WorkspaceAnimatorOverlay.OriginalLayers,"actual RATS layer patch detected and yielded to");
                    Check(WorkspaceAnimatorOverlay.OriginalParameters,"actual RATS parameter patch detected and yielded to");
                }
                Check(WorkspaceAnimatorOverlay.IsBound(tool),"native display attached");
                Check(tool.rootVisualElement.Q("vrclib-animator-info")==null,"no information button on canvas");
                var layerView=WorkspaceTreeCommands.Member(tool,"m_LayerEditor");
                var list=WorkspaceTreeCommands.Member(layerView,"m_LayerList") as ReorderableList;
                Check(list!=null,"native layer list remains available");
                var callback=list.drawElementCallback;
                WorkspaceAnimatorOverlay.Enabled=false;
                Check(!WorkspaceAnimatorOverlay.IsBound(tool),"disable detaches native overlay");
                if (!WorkspaceAnimatorOverlay.OriginalLayers) Check(list.drawElementCallback!=callback,"disable restores native layer callback");
                WorkspaceAnimatorOverlay.Enabled=true;
                Check(WorkspaceAnimatorOverlay.IsBound(tool),"display can be enabled again");
                var retired=ScriptableObject.CreateInstance<WorkspaceAnimatorWindow>(); retired.Show();
                var runtime=AnimatorController.CreateAnimatorControllerAtPath(Root+"/Runtime.controller"); runtime.layers[0].stateMachine.AddState("Playing").motion=replacement;
                runtimeAnimator=new GameObject("Runtime Animator Fixture").AddComponent<Animator>(); new GameObject("Mesh").transform.SetParent(runtimeAnimator.transform); runtimeAnimator.runtimeAnimatorController=runtime; runtimeAnimator.cullingMode=AnimatorCullingMode.AlwaysAnimate;
                WorkspaceTreeCommands.Set(tool,"animatorController",runtime); tool.Repaint();
                EditorSettings.enterPlayModeOptionsEnabled=true; EditorSettings.enterPlayModeOptions=EnterPlayModeOptions.DisableDomainReload|EnterPlayModeOptions.DisableSceneReload;
                phase=1; ticks=0; deadline=EditorApplication.timeSinceStartup+30; EditorApplication.isPlaying=true;
            }
            catch (Exception error) { Finish(error); }
        }
        static void Finish(Exception error)
        {
            EditorApplication.update-=Tick; WorkspaceAnimatorOverlay.Enabled=originalOverlay;
            File.WriteAllText("animator-info-result.json","{\"checks\":"+checks+",\"error\":"+(error==null ? "null" : "\""+error.ToString().Replace("\\","\\\\").Replace("\"","\\\"").Replace("\r","").Replace("\n","\\n")+"\"")+"}");
            if (error!=null) Debug.LogException(error); EditorApplication.Exit(error==null ? 0 : 1);
        }
        public static void Show()
        {
            Guard(); controller=AssetDatabase.LoadAssetAtPath<AnimatorController>(Root+"/Controller.controller"); OpenGraph(); tool.maximized=true; EditorApplication.delayCall+=()=>WorkspaceTreeCommands.Call(tool,"FrameAll");
        }
        public static void ShowDense()
        {
            Guard();
            string path = Root+"/Dense.controller";
            controller = AssetDatabase.LoadAssetAtPath<AnimatorController>(path);
            if (!controller)
            {
                controller = AnimatorController.CreateAnimatorControllerAtPath(path);
                controller.AddParameter("GestureLeft",AnimatorControllerParameterType.Int);
                controller.AddParameter("GestureLock",AnimatorControllerParameterType.Bool);
                controller.AddParameter("GestureLeftWeight",AnimatorControllerParameterType.Float);
                var machine = controller.layers[0].stateMachine; machine.anyStatePosition = new Vector3(320,360); machine.entryPosition = new Vector3(320,60);
                var idle = machine.AddState("Idle",new Vector3(550,60)); idle.writeDefaultValues = true; machine.defaultState = idle;
                var names = new[] { "Fist","Open","Point","Peace","RockNRoll","Gun","Thumbs up" };
                for (int i = 0; i < names.Length; i++)
                {
                    var state = machine.AddState(names[i],new Vector3(760,180+i*80)); state.writeDefaultValues = true;
                    state.motion = AssetDatabase.LoadAssetAtPath<AnimationClip>(Root+"/Loop Clip.anim"); state.timeParameterActive = i > 0; state.timeParameter = "GestureLeftWeight";
                    state.AddStateMachineBehaviour<VRCAvatarParameterDriver>();
                    var transition = machine.AddAnyStateTransition(state); transition.AddCondition(AnimatorConditionMode.Equals,i+1,"GestureLeft"); transition.AddCondition(AnimatorConditionMode.IfNot,0,"GestureLock");
                    if (i > 0)
                    {
                        var opposite = machine.AddState(names[i]+"_another",new Vector3(10,260+i*80)); opposite.motion = state.motion; opposite.writeDefaultValues = true;
                        opposite.AddStateMachineBehaviour<VRCAvatarParameterDriver>(); machine.AddAnyStateTransition(opposite).AddCondition(AnimatorConditionMode.Equals,i+1,"GestureLeft");
                    }
                }
                controller.AddLayer("Empty Layer"); controller.AddLayer("Mixed WD"); var extra = controller.layers[2].stateMachine; extra.AddState("On").writeDefaultValues = true; extra.AddState("Off").writeDefaultValues = false;
                AssetDatabase.SaveAssets();
            }
            OpenGraph(); tool.maximized = true; EditorApplication.delayCall += () => WorkspaceTreeCommands.Call(tool,"FrameAll");
        }
    }
}
