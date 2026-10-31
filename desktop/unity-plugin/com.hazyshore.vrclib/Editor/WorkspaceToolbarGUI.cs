using System;
using System.Collections.Generic;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal enum WorkspaceToolbarIcon { Back, Forward, Plus, Search, Collapse }
    internal static class WorkspaceToolbarGUI
    {
        static readonly Dictionary<WorkspaceToolbarIcon,Texture2D> images = new Dictionary<WorkspaceToolbarIcon,Texture2D>();
        static WorkspaceToolbarGUI() { AssemblyReloadEvents.beforeAssemblyReload += () => { foreach (var t in images.Values) if (t) UnityEngine.Object.DestroyImmediate(t); images.Clear(); }; }
        internal static bool Button(Rect rect, WorkspaceToolbarIcon icon, string tooltip)
        {
            bool clicked = GUI.Button(rect,new GUIContent("",tooltip),GUIStyle.none);
            if (Event.current.type != EventType.Repaint) return clicked;
            if (!images.TryGetValue(icon,out var image))
            {
                image = new Texture2D(32,32,TextureFormat.RGBA32,false) { name = "VrcLibrary.Toolbar."+icon, hideFlags = HideFlags.HideAndDontSave, filterMode = FilterMode.Bilinear };
                var pixels = new Color[1024];
                for (int y = 0; y < 32; y++) for (int x = 0; x < 32; x++)
                {
                    var p = new Vector2((x-15.5f)*.5f,(y-15.5f)*.5f); float d;
                    if (icon == WorkspaceToolbarIcon.Back || icon == WorkspaceToolbarIcon.Forward)
                    { if (icon == WorkspaceToolbarIcon.Forward) p.x = -p.x; d = Math.Min(Segment(p,new Vector2(2,4),new Vector2(-2,0)),Segment(p,new Vector2(-2,0),new Vector2(2,-4))); }
                    else if (icon == WorkspaceToolbarIcon.Plus) d = Math.Min(Segment(p,new Vector2(-4,0),new Vector2(4,0)),Segment(p,new Vector2(0,-4),new Vector2(0,4)));
                    else if (icon == WorkspaceToolbarIcon.Search) d = Math.Min(Math.Abs((p-new Vector2(-1.5f,1.5f)).magnitude-3.8f),Segment(p,new Vector2(1.3f,-1.3f),new Vector2(5,-5)));
                    else d = Math.Min(Segment(p,new Vector2(-5,4),new Vector2(5,4)),Math.Min(Segment(p,new Vector2(0,-5),new Vector2(0,1)),Math.Min(Segment(p,new Vector2(-2,-1),new Vector2(0,1)),Segment(p,new Vector2(0,1),new Vector2(2,-1)))));
                    pixels[x+y*32] = new Color(1,1,1,Mathf.Clamp01(1.15f-d));
                }
                image.SetPixels(pixels); image.Apply(); images[icon] = image;
            }
            float level = !GUI.enabled ? (EditorGUIUtility.isProSkin ? .53f : .55f) : rect.Contains(Event.current.mousePosition) ? 1 : EditorGUIUtility.isProSkin ? .75f : .3f;
            var old = GUI.color; GUI.color = new Color(level,level,level,1); GUI.DrawTexture(new Rect(rect.center.x-8,rect.center.y-8,16,16),image); GUI.color = old; return clicked;
        }
        static float Segment(Vector2 p, Vector2 a, Vector2 b) { var line = b-a; return Vector2.Distance(p,a+line*Mathf.Clamp01(Vector2.Dot(p-a,line)/line.sqrMagnitude)); }
    }
}
