using System.Collections.Generic;
using System.Globalization;
using UnityEditor.Animations;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // Only resolve native motions for the in-node display. No report generation or asset writes.
    internal static class WorkspaceAnimatorData
    {
        internal static string Number(float value) => value.ToString("G7",CultureInfo.InvariantCulture);
        internal static AnimatorStateMachine EffectiveMachine(AnimatorController controller, int layer)
        {
            var layers = controller.layers; var visited = new HashSet<int>();
            while (layer >= 0 && layer < layers.Length && visited.Add(layer))
            { var value = layers[layer]; if (value.syncedLayerIndex < 0) return value.stateMachine; layer = value.syncedLayerIndex; }
            return null;
        }
        internal static AnimatorController Resolve(RuntimeAnimatorController source)
        {
            var visited = new HashSet<int>();
            while (source && visited.Add(source.GetInstanceID()))
            {
                if (source is AnimatorController controller) return controller;
                source = (source as AnimatorOverrideController)?.runtimeAnimatorController;
            }
            return null;
        }
        internal static Motion EffectiveMotion(AnimatorController controller, AnimatorState state, int layer, RuntimeAnimatorController source)
        {
            return OverrideMotion(controller.GetStateEffectiveMotion(state,layer),source);
        }
        internal static Motion OverrideMotion(Motion motion, RuntimeAnimatorController source)
        {
            if (motion is AnimationClip clip && source is AnimatorOverrideController overrides)
            {
                var pairs = new List<KeyValuePair<AnimationClip,AnimationClip>>(); overrides.GetOverrides(pairs);
                foreach (var pair in pairs) if (pair.Key == clip && pair.Value) return pair.Value;
            }
            return motion;
        }
    }
}
