using System;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class WorkspacePopupGeometry
    {
        internal static Vector2 Fit(Vector2 point, Vector2 size)
        {
            var method = typeof(UnityEditorInternal.InternalEditorUtility).GetMethod("GetBoundsOfDesktopAtPoint",BindingFlags.Static | BindingFlags.Public | BindingFlags.NonPublic,null,new[] { typeof(Vector2) },null);
            var bounds = method?.Invoke(null,new object[] { point }) is Rect rect ? rect : EditorGUIUtility.GetMainWindowPosition();
            return new Vector2(Mathf.Clamp(point.x,bounds.xMin,Math.Max(bounds.xMin,bounds.xMax-size.x)),Mathf.Clamp(point.y,bounds.yMin,Math.Max(bounds.yMin,bounds.yMax-size.y)));
        }
        internal static bool IsChildPicker(EditorWindow window)
        {
            if (!window) return false; string name = window.GetType().Name;
            return name == "ColorPicker" || name == "ObjectSelector" || name.Contains("Dropdown") || name.Contains("PopupWindow") || name == "SearchWindow";
        }
    }
}
