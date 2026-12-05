using System;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class PhysBoneWindSettings : ScriptableObject
    {
        [Serializable]
        internal struct SceneBand
        {
            public Vector3 center;
            public float width;
            public float height;
            public bool clothes;
        }

        [Serializable]
        internal struct SceneGuide
        {
            public string path;
            public Vector3 center;
            public Vector2 size;
            public float surfaceOffset;
            public float strength;
            public bool clothes;
        }

        [Serializable]
        internal struct AnimatedBone
        {
            public string path;
            public int slot;
            public PhysBoneWind.Area area;
            public bool originallyAnimated;
        }

        [Serializable]
        internal sealed class Tuning
        {
            public float push = 0.035f;
            public float interval = 5f;
            public float range = 1.25f;
            public float hairTrim;
            public float clothesTrim;
            public float directionRange = 35f;
            public float width = 1.25f;
            public float height = 1.65f;
            public int columns = 3;
            public bool gust;
            public SceneBand[] sceneBands;
            public bool scenePortrait;
            public bool contactWind;
            public bool syncAvatarParameters;

            public Tuning Copy() => (Tuning)MemberwiseClone();
        }

        public Tuning tuning = new Tuning();
        public string owner;
        public AnimationClip[] clips;
        public ScriptableObject menu;
        public string parameter;
        public int schema;
        public AnimatedBone[] animatedBones;
        public SceneGuide[] sceneGuides;

        internal static AnimationCurve PhotoAirflow(Tuning tuning, float strength, bool gust, PhysBoneWind.Area area,
            bool portrait = false)
        {
            float limit = portrait ? 0.027f : 0.022f;
            float travel = Mathf.Min(Mathf.Max(tuning.push, 0f), portrait ? 0.065f : 0.045f);
            if (area == PhysBoneWind.Area.Clothes) travel = Mathf.Min(travel * 0.55f, limit);
            float duration = tuning.interval * (gust ? 1f : 0.85f);
            var samples = area == PhysBoneWind.Area.Clothes
                ? gust ? new[] { 0.12f, 0.42f, 0.86f, 0.62f, 0.22f, 0.12f }
                       : new[] { 0.34f, 0.39f, 0.55f, 0.44f, 0.36f, 0.34f }
                : gust ? new[] { 0.15f, 0.65f, 0.95f, 0.5f, 0.2f, 0.15f }
                       : new[] { 0.50f, 0.67f, 0.57f, 0.62f, 0.53f, 0.50f };
            var times = new[] { 0f, 0.18f, 0.39f, 0.58f, 0.82f, 1f };
            var keys = new Keyframe[samples.Length];
            for (int index = 0; index < keys.Length; index++)
                keys[index] = new Keyframe(duration * times[index], travel * strength * samples[index], 0f, 0f);
            return new AnimationCurve(keys) { postWrapMode = WrapMode.Loop };
        }
    }
}
