// 直接用 VRChat SDK 自己的性能统计（AvatarPerformance.CalculatePerformanceStats，SDK 上传面板和 AAO 的优化结果用的就是它），
// 这样面数、骨骼、PhysBone 影响的骨骼等和 SDK / AAO 一模一样。按类型名反射调用，不引用 SDK 程序集：
// 没装 SDK、或 SDK 改了接口时返回 null，各项退回我们自己的算法（PerformanceStats）。
using System;
using System.Collections.Generic;
using System.Linq;
using System.Reflection;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal static class SdkPerf
    {
        static bool looked;
        static Type statsType;
        static MethodInfo calc;
        static bool warned;

        static void Find()
        {
            if (looked) return;
            looked = true;
            foreach (var asm in AppDomain.CurrentDomain.GetAssemblies())
            {
                statsType = statsType ?? asm.GetType("VRC.SDKBase.Validation.Performance.Stats.AvatarPerformanceStats");
                var perf = asm.GetType("VRC.SDKBase.Validation.Performance.AvatarPerformance");
                if (perf != null && calc == null)
                    calc = perf.GetMethods(BindingFlags.Static | BindingFlags.Public)
                        .FirstOrDefault(m => m.Name == "CalculatePerformanceStats" && m.GetParameters().Length == 4);
            }
        }

        // 统计结果：字段名 → 值（int? / float? / bool? / Bounds? 拆箱后的值；没有就不在字典里）。
        // physBone 是个子结构，展开成「physBone.componentCount」这样的键。
        public static Dictionary<string, object> Capture(GameObject root)
        {
            Find();
            if (statsType == null || calc == null || root == null) return null;
            try
            {
                var stats = Activator.CreateInstance(statsType, new object[] { false }); // false：PC，不是 Quest
                calc.Invoke(null, new object[] { root.name, root, stats, false });
                var d = new Dictionary<string, object>();
                Read(stats, "", d);
                return d;
            }
            catch (Exception e)
            {
                if (!warned) { warned = true; Debug.LogWarning("[VRC 素材库] 调用 VRChat SDK 的性能统计失败，改用插件自己的算法：" + (e.InnerException ?? e).Message); }
                return null;
            }
        }

        static void Read(object o, string prefix, Dictionary<string, object> d)
        {
            const BindingFlags flags = BindingFlags.Public | BindingFlags.Instance;
            foreach (var f in o.GetType().GetFields(flags)) Put(f.Name, f.FieldType, f.GetValue(o), prefix, d);
            foreach (var p in o.GetType().GetProperties(flags))
            {
                if (p.GetIndexParameters().Length > 0 || !p.CanRead) continue;
                object v;
                try { v = p.GetValue(o); } catch { continue; }
                Put(p.Name, p.PropertyType, v, prefix, d);
            }
        }

        static void Put(string name, Type type, object v, string prefix, Dictionary<string, object> d)
        {
            if (v == null) return;
            if (prefix == "" && name == "physBone") { Read(v, "physBone.", d); return; } // PhysBone 的几项在子结构里
            if (v is int || v is float || v is bool || v is Bounds || v is long || v is double) d[prefix + name] = v;
        }

        public static double? Num(Dictionary<string, object> d, string key)
        {
            if (d == null || !d.TryGetValue(key, out var v)) return null;
            if (v is bool b) return b ? 1 : 0;
            try { return Convert.ToDouble(v); } catch { return null; }
        }

        public static Vector3? Size(Dictionary<string, object> d, string key) =>
            d != null && d.TryGetValue(key, out var v) && v is Bounds b ? b.size : (Vector3?)null;
    }
}
