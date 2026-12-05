using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class PhysBoneSceneWindHandles
    {
        internal const float MinimumStrength = 0.005f;
        const float ArrowBaseLength = 0.10f;
        const float ArrowLengthPerMeter = 7f;
        static readonly Color DirectionColor = new Color(0.24f, 0.87f, 0.94f, 0.95f);

        internal static float MaximumStrength(bool portrait) => portrait ? 0.065f : 0.045f;

        internal static float ArrowLength(float strength) => ArrowBaseLength + ArrowLengthPerMeter * strength;

        internal static float StrengthFromLength(float length, float maximum) =>
            Mathf.Clamp((length - ArrowBaseLength) / ArrowLengthPerMeter, MinimumStrength, maximum);

        internal static float YawOf(Quaternion rotation, float fallback)
        {
            var forward = rotation * Vector3.forward;
            return forward.x * forward.x + forward.z * forward.z > 0.001f
                ? Mathf.Repeat(Mathf.Atan2(forward.x, forward.z) * Mathf.Rad2Deg, 360f)
                : Mathf.Repeat(fallback, 360f);
        }

        internal static bool Draw(Vector3 origin, ref float yaw, ref float strength, bool portrait)
        {
            if (HandleUtility.WorldToGUIPointWithDepth(origin).z <= 0f) return false;

            float maximum = MaximumStrength(portrait);
            float size = Mathf.Clamp(HandleUtility.GetHandleSize(origin), 0.16f, 1.7f);
            var bearing = Quaternion.Euler(0f, yaw, 0f);
            using var scope = new Handles.DrawingScope(DirectionColor);
            EditorGUI.BeginChangeCheck();
            var turned = Handles.Disc(bearing, origin, Vector3.up, size * 0.50f, false, 0f);
            float nextYaw = YawOf(turned, yaw);
            var forward = Quaternion.Euler(0f, nextYaw, 0f) * Vector3.forward;
            var tip = origin + forward * ArrowLength(strength);
            var dragged = Handles.Slider(tip, forward, TipSize(size), Handles.ConeHandleCap, 0f);
            float nextStrength = dragged == tip ? strength : StrengthFromLength(Vector3.Dot(forward, dragged - origin), maximum);
            if (Event.current.type == EventType.Repaint) DrawShaft(origin, forward, nextStrength);
            if (!EditorGUI.EndChangeCheck()) return false;
            yaw = nextYaw;
            strength = nextStrength;
            return true;
        }

        internal static void DrawArrow(Vector3 origin, Quaternion bearing, float strength)
        {
            if (Event.current.type != EventType.Repaint) return;
            using var scope = new Handles.DrawingScope(DirectionColor);
            var forward = bearing * Vector3.forward;
            DrawShaft(origin, forward, strength);
            float size = Mathf.Clamp(HandleUtility.GetHandleSize(origin), 0.16f, 1.7f);
            Handles.ConeHandleCap(0, origin + forward * ArrowLength(strength), bearing, TipSize(size), EventType.Repaint);
        }

        static float TipSize(float size) => Mathf.Clamp(size * 0.13f, 0.035f, 0.10f);

        static void DrawShaft(Vector3 origin, Vector3 forward, float strength)
        {
            Handles.DrawAAPolyLine(2.5f, origin, origin + forward * ArrowLength(strength));
        }
    }
}
