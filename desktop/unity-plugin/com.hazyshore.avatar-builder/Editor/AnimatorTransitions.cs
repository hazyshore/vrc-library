using System.Collections.Generic;
using System.Reflection;
using System.Reflection.Emit;
using HarmonyLib;
using UnityEditor.Animations;

namespace Hazyshore.AvatarBuilder
{
    internal static class AnimatorTransitions
    {
        internal static void Install(Harmony harmony)
        {
            if (!LocalBuildOptimizations.MatchesSource("8294a9e9787a4ed0b2545ac4872aca65",
                "e7589361b6287db6c8a1f88325a15fa38bbefb780573fc86f206b7a8c682d52d")) return;
            var type = AccessTools.TypeByName("Anatawa12.AvatarOptimizer.Processors.AnimatorOptimizer.EntryExitToBlendTree");
            var execute = type.GetMethod("Execute", BindingFlags.Public | BindingFlags.Static | BindingFlags.DeclaredOnly);
            harmony.Patch(execute, transpiler: new HarmonyMethod(typeof(AnimatorTransitions), nameof(ReplaceWrites)));
        }

        static IEnumerable<CodeInstruction> ReplaceWrites(IEnumerable<CodeInstruction> instructions)
        {
            var setters = new Dictionary<MethodInfo, string> {
                { AccessTools.PropertySetter(typeof(AnimatorStateMachine), "entryTransitions"), nameof(Entry) },
                { AccessTools.PropertySetter(typeof(AnimatorStateMachine), "anyStateTransitions"), nameof(Any) },
                { AccessTools.PropertySetter(typeof(AnimatorState), "transitions"), nameof(State) },
                { AccessTools.Method(typeof(AnimatorStateMachine), "SetStateMachineTransitions"), nameof(Child) }
            };
            foreach (var instruction in instructions)
            {
                if (instruction.operand is MethodInfo method && setters.TryGetValue(method, out var replacement))
                {
                    instruction.opcode = OpCodes.Call;
                    instruction.operand = AccessTools.Method(typeof(AnimatorTransitions), replacement);
                }
                yield return instruction;
            }
        }

        // Keep the actual transition objects, including conditions, timing, destinations and order.
        static bool Same<T>(T[] old, T[] next) where T : AnimatorTransitionBase
        {
            if (old.Length != next.Length) return false;
            for (int i = 0; i < old.Length; ++i)
                if (!ReferenceEquals(old[i], next[i])) return false;
            return true;
        }

        static void Entry(AnimatorStateMachine machine, AnimatorTransition[] next)
        {
            if (!Same(machine.entryTransitions, next)) machine.entryTransitions = next;
        }
        static void Any(AnimatorStateMachine machine, AnimatorStateTransition[] next)
        {
            if (!Same(machine.anyStateTransitions, next)) machine.anyStateTransitions = next;
        }
        static void State(AnimatorState state, AnimatorStateTransition[] next)
        {
            if (!Same(state.transitions, next)) state.transitions = next;
        }
        static void Child(AnimatorStateMachine parent, AnimatorStateMachine child, AnimatorTransition[] next)
        {
            if (!Same(parent.GetStateMachineTransitions(child), next)) parent.SetStateMachineTransitions(child, next);
        }
    }
}
