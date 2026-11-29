// Adapted from RATS 1.3.2, RATSPatchesAnimatorWindow.cs:
// PatchAnimatorLabels, PatchLayerWriteDefaultsIndicator, PatchAnimatorParameterVisuals.
// Upstream: https://github.com/rrazgriz/RATS/tree/384b3f3bc1d5b8389ed8c27fb3268b19593a5c9d
// Copyright (c) 2023 Razgriz. SPDX-License-Identifier: MIT.
// Upstream also credits AnimatorExtensions by Dj Lukis.LT (MIT).
// See ../ThirdParty-RATS-LICENSE.txt for the full license.
// Changes: native canvas/list callbacks instead of Harmony; bounded node clipping,
// effective layer/override motions, Chinese tooltips and no independent report window.
using System;
using System.Collections.Generic;
using System.Linq;
using UnityEditor;
using UnityEditor.Animations;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspaceAnimatorRatsDisplay
    {
        internal sealed class NodeInfo
        {
            internal string motionName, tooltip;
            internal bool wd, behaviour, speed, time, loop, emptyMotion, emptyClip, blend;
        }
        internal static NodeInfo Describe(AnimatorState state, Motion motion, StateMachineBehaviour[] scripts)
        {
            var clip = motion as AnimationClip;
            var value = new NodeInfo { motionName = motion ? motion.name : "[none]", wd = state.writeDefaultValues, behaviour = scripts.Length > 0, speed = state.speedParameterActive, time = state.timeParameterActive, loop = clip && clip.isLooping, emptyClip = clip && clip.empty, emptyMotion = !motion, blend = motion is BlendTree };
            value.tooltip = state.name + "\n" + value.motionName + "\nWrite Defaults: " + (value.wd ? "On" : "Off");
            if (motion) value.tooltip += "\n" + AssetDatabase.GetAssetPath(motion);
            if (clip) value.tooltip += "\n" + WorkspaceAnimatorData.Number(clip.length) + "s · " + clip.frameRate + " FPS" + (value.loop ? " · 循环" : "");
            if (motion is BlendTree tree) value.tooltip += "\n"+tree.blendType+" · "+tree.children.Length+" 子项\n参数："+tree.blendParameter+" / "+tree.blendParameterY;
            if (value.speed) value.tooltip += "\n速度参数：" + state.speedParameter;
            if (value.time) value.tooltip += "\n时间参数：" + state.timeParameter;
            if (scripts.Length > 0) value.tooltip += "\n行为：\n" + string.Join("\n",scripts.Select(s => s ? s.GetType().Name : "丢失脚本"));
            if (value.emptyMotion) value.tooltip += "\n未指定 Motion";
            if (value.emptyClip) value.tooltip += "\n动画不含关键帧";
            return value;
        }
        // 节点多的控制器每次重绘要画几百次，样式按字号缓存。
        static readonly Dictionary<int,GUIStyle> activeStyles = new Dictionary<int,GUIStyle>(), inactiveStyles = new Dictionary<int,GUIStyle>(), motionStyles = new Dictionary<int,GUIStyle>();
        static GUIStyle FlagStyle(int size, bool active)
        {
            var cache = active ? activeStyles : inactiveStyles;
            if (!cache.TryGetValue(size,out var style)) cache[size] = style = new GUIStyle(EditorStyles.label) { alignment = TextAnchor.UpperRight, fontStyle = FontStyle.Bold, fontSize = size };
            var color = EditorGUIUtility.isProSkin ? new Color(1,1,1,.8f) : new Color(.12f,.12f,.12f,.85f);
            if (!active) color.a = .07f;
            style.normal.textColor = color; return style;
        }
        static GUIStyle MotionStyle(int size)
        {
            if (!motionStyles.TryGetValue(size,out var style)) motionStyles[size] = style = new GUIStyle(EditorStyles.miniBoldLabel) { fontSize = size, alignment = TextAnchor.LowerCenter, clipping = TextClipping.Clip };
            style.normal.textColor = EditorGUIUtility.isProSkin ? new Color(.9f,.9f,.9f) : new Color(.15f,.15f,.15f);
            return style;
        }
        internal static Rect MotionRect(float width, float height) => new Rect(19,Math.Max(0,height-14),Math.Max(0,width-38),14);
        internal static void Node(Rect rect, AnimatorState state, AnimatorController controller, RuntimeAnimatorController source, int layer)
        {
            var motion = WorkspaceAnimatorData.EffectiveMotion(controller,state,layer,source);
            var info = Describe(state,motion,controller.GetStateEffectiveBehaviours(state,layer) ?? Array.Empty<StateMachineBehaviour>());
            float scale = rect.width/200f;
            if (scale <= 0) return;
            GUI.BeginGroup(rect);
            try { DrawNode(info,rect.width,rect.height,scale); }
            finally { GUI.EndGroup(); }
        }
        // RATS' active/inactive corner labels and lower-center motion/icon layout.
        static void DrawNode(NodeInfo info, float width, float height, float scale)
        {
            bool all = Event.current.alt;
            int flagSize = Math.Max(5,Mathf.RoundToInt(12*scale)); GUIStyle active = FlagStyle(flagSize,true), inactive = FlagStyle(flagSize,false);
            if (all || WorkspaceAnimatorOverlay.Option("flags"))
            {
                GUI.Label(new Rect(width-43*scale,0,28*scale,14*scale),new GUIContent("WD",info.tooltip),info.wd ? active : inactive);
                GUI.Label(new Rect(width-15*scale,0,13*scale,14*scale),new GUIContent("B",info.tooltip),info.behaviour ? active : inactive);
                GUI.Label(new Rect(width-29*scale,14*scale,13*scale,14*scale),new GUIContent("S",info.tooltip),info.speed ? active : inactive);
                GUI.Label(new Rect(width-15*scale,14*scale,13*scale,14*scale),new GUIContent("M",info.tooltip),info.time ? active : inactive);
            }
            if (all || WorkspaceAnimatorOverlay.Option("icons"))
            {
                float offset = scale;
                if (info.loop) { Icon(new Rect(offset,scale,14*scale,14*scale),"preAudioLoopOff","动画循环\n"+info.tooltip); offset+=14*scale; }
                if (info.emptyMotion || info.emptyClip) Icon(new Rect(offset,scale,14*scale,14*scale),info.emptyMotion ? "console.erroricon.sml" : "console.warnicon.sml",info.tooltip);
            }
            if (all || WorkspaceAnimatorOverlay.Option("motion"))
            {
                var style = MotionStyle(Math.Max(5,Mathf.RoundToInt(9*scale)));
                var logical = MotionRect(width/scale,height/scale);
                var available = new Rect(logical.x*scale,logical.y*scale,logical.width*scale,logical.height*scale);
                string text = info.motionName;
                while (text.Length > 1 && style.CalcSize(new GUIContent(text)).x > available.width-15*scale) text = text.Substring(0,text.Length-1);
                if (text != info.motionName) text = text.TrimEnd() + "…";
                float textWidth = Math.Min(available.width-15*scale,style.CalcSize(new GUIContent(text)).x);
                float start = (width-textWidth-14*scale)/2;
                Icon(new Rect(start,available.y,14*scale,14*scale),info.blend ? "BlendTree Icon" : "AnimationClip On Icon",info.tooltip);
                GUI.Label(new Rect(start+14*scale,available.y,textWidth,available.height),new GUIContent(text,info.tooltip),style);
            }
        }
        static void Icon(Rect rect, string key, string tooltip)
        {
            var image = WorkspaceIcons.Get(key);
            if (image) GUI.Label(rect,new GUIContent(image,tooltip),GUIStyle.none);
        }
        internal static void Machine(Rect rect, AnimatorStateMachine machine)
        {
            if (!WorkspaceAnimatorOverlay.Option("flags") && !Event.current.alt) return;
            var style = new GUIStyle(EditorStyles.boldLabel) { alignment = TextAnchor.UpperRight, fontSize = Math.Max(6,Mathf.RoundToInt(12*rect.width/200)) };
            style.normal.textColor = new Color(1,1,1,machine.behaviours.Length > 0 ? .8f : .07f);
            GUI.Label(new Rect(rect.xMax-20*rect.width/200,rect.y+2,16*rect.width/200,16*rect.width/200),new GUIContent("B",machine.name+"\n"+machine.states.Length+" 状态 · "+machine.stateMachines.Length+" 子状态机"),style);
        }
        internal static (int on, int off) LayerStatus(AnimatorStateMachine machine)
        {
            int on = 0, off = 0; var visited = new HashSet<int>();
            void Walk(AnimatorStateMachine value)
            {
                if (!value || !visited.Add(value.GetInstanceID())) return;
                foreach (var state in value.states) if (state.state) { if (state.state.writeDefaultValues) on++; else off++; }
                foreach (var child in value.stateMachines) Walk(child.stateMachine);
            }
            Walk(machine); return (on,off);
        }
        // controller.layers 每次都整份复制，图层多时一次重绘要算几十遍；统计结果留半秒。
        static readonly Dictionary<(int controller,int index),(int on,int off,string name)> layerCache = new Dictionary<(int,int),(int,int,string)>();
        static double layerCacheExpires;
        internal static void Layer(Rect rect, AnimatorController controller, int index)
        {
            if (EditorApplication.isPlaying) return; // Same as RATS: native Play rows reserve space for weight controls.
            if (EditorApplication.timeSinceStartup >= layerCacheExpires) { layerCache.Clear(); layerCacheExpires = EditorApplication.timeSinceStartup+.5; }
            var key = (controller.GetInstanceID(),index);
            if (!layerCache.TryGetValue(key,out var value))
            {
                var layers = controller.layers; if (index < 0 || index >= layers.Length) return;
                var machine = WorkspaceAnimatorData.EffectiveMachine(controller,index); if (!machine) return;
                var status = LayerStatus(machine); layerCache[key] = value = (status.on,status.off,layers[index].name);
            }
            var label = new Rect(rect.x-19,rect.y+15,18,18);
            var style = new GUIStyle(EditorStyles.boldLabel) { fontSize = 9 };
            style.normal.textColor = EditorGUIUtility.isProSkin ? Color.white : new Color(.15f,.15f,.15f);
            string tooltip = value.name+"\nWD On: "+value.on+" / Off: "+value.off;
            if (value.on == 0 && value.off == 0) { style.normal.textColor = new Color(1,.5f,0); GUI.Label(label,new GUIContent("  E","空图层"),style); }
            else if (value.on > 0 && value.off > 0) Icon(new Rect(label.x+2,label.y,14,14),"console.warnicon.sml","图层混用 Write Defaults\n"+tooltip);
            else if (value.on > 0) GUI.Label(label,new GUIContent("WD",tooltip),style);
        }
        internal static void Parameter(Rect rect, AnimatorControllerParameter parameter)
        {
            var style = new GUIStyle(EditorStyles.miniLabel) { alignment = TextAnchor.MiddleRight, fontStyle = FontStyle.Bold };
            var color = style.normal.textColor; color.a = .4f; style.normal.textColor = color;
            GUI.Label(new Rect(rect.xMax-132,rect.y,60,rect.height),new GUIContent(parameter.type.ToString(),parameter.name+" · "+parameter.type),style);
        }
    }
}
