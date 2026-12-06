using System;
using System.Collections.Generic;
using System.IO;
using System.Text;
using UnityEngine;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    internal sealed class VmdMotion
    {
        internal sealed class Key
        {
            internal uint frame;
            internal Vector3 position, angles;
            internal Quaternion rotation;
            internal float value, fov;
            internal bool orthographic;
            internal byte[] curve;
        }

        internal readonly Dictionary<string, List<Key>> bones = new Dictionary<string, List<Key>>();
        internal readonly Dictionary<string, List<Key>> expressions = new Dictionary<string, List<Key>>();
        internal readonly List<Key> camera = new List<Key>();
        internal float danceSeconds, cameraSeconds;
        readonly Dictionary<string, List<Key>> ik = new Dictionary<string, List<Key>>();

        internal bool IkEnabled(string name, float frame)
        {
            if (!ik.TryGetValue(name, out var keys) || keys[0].frame > frame) return true;
            Segment(keys, frame, out var key, out _);
            return key.value != 0;
        }

        static string ReadText(BinaryReader r, int length, Encoding encoding)
        {
            byte[] bytes = r.ReadBytes(length);
            if (bytes.Length != length) throw new EndOfStreamException();
            int end = Array.IndexOf(bytes, (byte)0);
            return encoding.GetString(bytes, 0, end < 0 ? length : end).Normalize(NormalizationForm.FormKC);
        }

        static uint Count(BinaryReader r, int stride)
        {
            uint count = r.ReadUInt32();
            if (count > (r.BaseStream.Length - r.BaseStream.Position) / stride || count > 2000000)
                throw new InvalidDataException("VMD 关键帧数量异常或文件不完整。");
            return count;
        }

        static float Number(BinaryReader r)
        {
            float n = r.ReadSingle();
            if (float.IsInfinity(n) || float.IsNaN(n)) throw new InvalidDataException("VMD 含有无效数值。");
            return n;
        }

        static Vector3 Vector(BinaryReader r) => new Vector3(Number(r), Number(r), Number(r));

        static void Add(Dictionary<string, List<Key>> tracks, string name, Key key)
        {
            if (!tracks.TryGetValue(name, out var keys)) tracks[name] = keys = new List<Key>();
            keys.Add(key);
        }

        internal static VmdMotion Read(string path)
        {
            using var r = new BinaryReader(File.OpenRead(path));
            string header = ReadText(r, 30, Encoding.ASCII);
            bool legacy = header == "Vocaloid Motion Data file";
            if (!legacy && header != "Vocaloid Motion Data 0002") throw new InvalidDataException("请选择 VMD 动作或镜头文件。");
            var japanese = Encoding.GetEncoding(932);
            ReadText(r, legacy ? 10 : 20, japanese);
            var motion = new VmdMotion();
            uint count = Count(r, 111);
            for (int i = 0; i < count; ++i)
            {
                string name = ReadText(r, 15, japanese);
                var key = new Key { frame = r.ReadUInt32(), position = Vector(r) };
                key.rotation = new Quaternion(Number(r), Number(r), Number(r), Number(r)).normalized;
                key.curve = r.ReadBytes(64);
                Add(motion.bones, name, key);
                motion.danceSeconds = Mathf.Max(motion.danceSeconds, key.frame / 30f);
            }
            count = Count(r, 23);
            for (int i = 0; i < count; ++i)
            {
                string name = ReadText(r, 15, japanese);
                var key = new Key { frame = r.ReadUInt32(), value = Number(r) };
                Add(motion.expressions, name, key);
                motion.danceSeconds = Mathf.Max(motion.danceSeconds, key.frame / 30f);
            }
            count = r.BaseStream.Position == r.BaseStream.Length ? 0 : Count(r, 61);
            for (int i = 0; i < count; ++i)
            {
                var key = new Key { frame = r.ReadUInt32(), value = Number(r), position = Vector(r),
                    angles = Vector(r), curve = r.ReadBytes(24), fov = r.ReadUInt32(), orthographic = r.ReadByte() != 0 };
                motion.camera.Add(key);
                motion.cameraSeconds = Mathf.Max(motion.cameraSeconds, key.frame / 30f);
            }
            // Light and self-shadow sections precede optional IK enable switches.
            if (r.BaseStream.Position < r.BaseStream.Length)
            {
                uint lights = Count(r, 28);
                r.BaseStream.Seek(lights * 28L, SeekOrigin.Current);
            }
            if (r.BaseStream.Position < r.BaseStream.Length)
            {
                uint shadows = Count(r, 9);
                r.BaseStream.Seek(shadows * 9L, SeekOrigin.Current);
            }
            if (r.BaseStream.Position < r.BaseStream.Length)
            {
                uint frames = Count(r, 9);
                for (int i = 0; i < frames; ++i)
                {
                    uint frame = r.ReadUInt32();
                    r.ReadByte(); // Model visibility
                    uint switches = Count(r, 21);
                    for (int j = 0; j < switches; ++j)
                        Add(motion.ik, ReadText(r, 20, japanese), new Key { frame = frame, value = r.ReadByte() });
                }
            }
            foreach (var track in motion.ik.Values) Sort(track);
            foreach (var track in motion.bones.Values) Sort(track);
            foreach (var track in motion.expressions.Values) Sort(track);
            Sort(motion.camera);
            return motion;
        }

        static void Sort(List<Key> track) => track.Sort((a, b) => a.frame.CompareTo(b.frame));

        internal static float Segment(List<Key> keys, float frame, out Key a, out Key b)
        {
            int low = 0, high = keys.Count;
            while (low < high)
            {
                int mid = low + (high - low) / 2;
                if (keys[mid].frame <= frame) low = mid + 1;
                else high = mid;
            }
            a = keys[Math.Max(0, low - 1)];
            b = keys[Math.Min(low, keys.Count - 1)];
            return a == b ? 0 : Mathf.InverseLerp(a.frame, b.frame, frame);
        }

        static float Cubic(float t, float a, float b)
        {
            float s = 1 - t;
            return 3 * s * t * (s * a + t * b) + t * t * t;
        }

        static float Ease(byte[] curve, int channel, bool camera, float t)
        {
            if (t <= 0 || t >= 1) return t;
            int i = camera ? channel * 4 : channel;
            float x1 = curve[i] / 127f, x2 = curve[i + (camera ? 1 : 8)] / 127f;
            float y1 = curve[i + (camera ? 2 : 4)] / 127f, y2 = curve[i + (camera ? 3 : 12)] / 127f;
            if (x1 == y1 && x2 == y2) return t;
            float low = 0, high = 1;
            for (int j = 0; j < 12; ++j)
            {
                float mid = (low + high) * .5f;
                if (Cubic(mid, x1, x2) < t) low = mid;
                else high = mid;
            }
            return Cubic((low + high) * .5f, y1, y2);
        }

        static Vector3 Position(Key a, Key b, bool camera, float t)
        {
            Vector3 p = a.position;
            for (int i = 0; i < 3; i++) p[i] = Mathf.Lerp(p[i], b.position[i], Ease(b.curve, i, camera, t));
            // Standard MMD models face -Z, Unity humanoids face +Z.
            return new Vector3(-p.x, p.y, -p.z);
        }

        internal static Pose Bone(List<Key> keys, float frame)
        {
            if (keys == null) return Pose.identity;
            float t = Segment(keys, frame, out var a, out var b);
            Quaternion q = Quaternion.Slerp(a.rotation, b.rotation, Ease(b.curve, 3, false, t));
            return new Pose(Position(a, b, false, t), new Quaternion(-q.x, q.y, -q.z, q.w));
        }

        internal void SetCamera(Camera view, float frame, float unit)
        {
            float t = Segment(camera, frame, out var a, out var b);
            if (b.frame - a.frame == 1) t = 0; // Adjacent camera keys are a cut.
            Vector3 target = Position(a, b, true, t) * unit;
            Vector3 angles = Vector3.Lerp(a.angles, b.angles, Ease(b.curve, 3, true, t));
            Quaternion orientation = Quaternion.Euler(0, 180, 0) * Quaternion.Euler(-Mathf.Rad2Deg * angles);
            float distance = Mathf.Lerp(a.value, b.value, Ease(b.curve, 4, true, t)) * unit;
            view.transform.SetPositionAndRotation(target + orientation * Vector3.forward * distance, orientation);
            view.fieldOfView = Mathf.Clamp(Mathf.Lerp(a.fov, b.fov, Ease(b.curve, 5, true, t)), 1, 179);
            view.orthographic = a.orthographic;
            view.orthographicSize = Mathf.Max(.01f, Mathf.Abs(distance) * Mathf.Tan(view.fieldOfView * Mathf.Deg2Rad * .5f));
        }
    }
}
