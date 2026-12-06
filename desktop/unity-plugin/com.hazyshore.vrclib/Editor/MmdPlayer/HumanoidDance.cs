using System;
using System.Collections.Generic;
using System.Text;
using UnityEngine;
using static UnityEngine.HumanBodyBones;

namespace Hazyshore.VrcLibrary.MmdPlayer
{
    internal sealed class HumanoidDance
    {
        sealed class Joint
        {
            internal Transform bone;
            internal Quaternion local, world;
            internal List<VmdMotion.Key> keys;
            internal void Rotate(Quaternion delta)
            {
                bone.localRotation = local * Quaternion.Inverse(world) * delta * world;
            }
        }

        sealed class Foot
        {
            internal Transform thigh, knee, ankle;
            internal Vector3 start, localBend;
            internal Quaternion rotation;
            internal List<VmdMotion.Key> keys;
            internal string name;

            internal void Apply(Pose root, float frame, float scale)
            {
                var goal = VmdMotion.Bone(keys, frame);
                Vector3 target = root.position + root.rotation * (start + goal.position * scale);
                Vector3 hip = thigh.position, shin = knee.position, foot = ankle.position;
                float upper = Vector3.Distance(hip, shin), lower = Vector3.Distance(shin, foot);
                Vector3 axis = (target - hip).normalized;
                if (axis.sqrMagnitude < .5f || Mathf.Min(upper, lower) < .0001f) return;
                float reach = Mathf.Clamp(Vector3.Distance(hip, target), Mathf.Abs(upper - lower) + .00001f, upper + lower);
                float along = (upper * upper + reach * reach - lower * lower) / (2 * reach);
                // Carry the anatomical knee direction with the animated thigh. Projecting a nearly
                // straight FK leg onto the target plane makes tiny goal changes flip the IK knee.
                Quaternion aim = Quaternion.FromToRotation(shin - hip, axis);
                Vector3 bend = aim * (thigh.rotation * localBend);
                Vector3 newKnee = hip + along * axis + Mathf.Sqrt(Mathf.Max(0, upper * upper - along * along)) * bend;
                thigh.rotation = Quaternion.FromToRotation(shin - hip, newKnee - hip) * thigh.rotation;
                Vector3 reachableAnkle = hip + reach * axis;
                knee.rotation = Quaternion.FromToRotation(ankle.position - knee.position, reachableAnkle - knee.position) * knee.rotation;
                ankle.rotation = root.rotation * goal.rotation * rotation;
            }
        }

        readonly VmdMotion motion;
        readonly Animator avatar;
        readonly List<Joint> joints = new List<Joint>();
        readonly List<Foot> feet = new List<Foot>();
        readonly List<(SkinnedMeshRenderer mesh, int index, List<VmdMotion.Key> keys)> shapes =
            new List<(SkinnedMeshRenderer, int, List<VmdMotion.Key>)>();
        readonly Joint hips, spine;
        readonly Vector3 hipStart;
        readonly List<VmdMotion.Key> master, center, groove, lower, upper2;
        readonly bool mergeUpper;
        internal readonly float unit;

        List<VmdMotion.Key> Track(string name)
        {
            motion.bones.TryGetValue(name, out var keys);
            return keys;
        }

        Joint Bind(HumanBodyBones id, string name)
        {
            var bone = avatar.GetBoneTransform(id);
            if (!bone) return null;
            var joint = new Joint { bone = bone, world = Quaternion.Inverse(avatar.transform.rotation) * bone.rotation,
                local = bone.localRotation, keys = Track(name) };
            joints.Add(joint);
            return joint;
        }

        internal HumanoidDance(Animator avatar, VmdMotion motion)
        {
            this.avatar = avatar;
            this.motion = motion;
            // Scene instances may already be posing. Start the mapped joints from their avatar rest rotations.
            var rest = new Dictionary<string, Quaternion>();
            foreach (var bone in avatar.avatar.humanDescription.skeleton)
                rest[bone.name] = bone.rotation;
            for (int i = 0; i < (int)LastBone; ++i)
            {
                Transform bone = avatar.GetBoneTransform((HumanBodyBones)i);
                if (bone && rest.TryGetValue(bone.name, out var rotation)) bone.localRotation = rotation;
            }
            // Match the resting A-pose used by common MMD rigs before applying their deltas.
            foreach (bool left in new[] { true, false })
            {
                var arm = avatar.GetBoneTransform(left ? LeftUpperArm : RightUpperArm);
                var elbow = avatar.GetBoneTransform(left ? LeftLowerArm : RightLowerArm);
                Vector3 direction = new Vector3(left ? -1 : 1, -.65f, 0);
                arm.rotation = Quaternion.FromToRotation(elbow.position - arm.position, avatar.transform.rotation * direction) * arm.rotation;
            }

            hips = Bind(Hips, "下半身");
            var origin = avatar.transform;
            var toAvatar = Quaternion.Inverse(origin.rotation);
            hipStart = toAvatar * (hips.bone.position - origin.position);
            unit = Mathf.Max(.001f, Vector3.Dot(avatar.GetBoneTransform(Head).position - origin.position, origin.up) / 16f);
            master = Track("全ての親");
            center = Track("センター");
            groove = Track("グルーブ");
            lower = hips.keys;
            spine = Bind(Spine, "上半身");
            upper2 = Track("上半身2");
            mergeUpper = Bind(Chest, "上半身2") == null;
            Bind(UpperChest, "上半身3");
            Bind(Neck, "首");
            Bind(Head, "頭");
            foreach (bool left in new[] { true, false })
            {
                string s = left ? "左" : "右";
                Bind(left ? LeftEye : RightEye, s + "目");
                Bind(left ? LeftShoulder : RightShoulder, s + "肩");
                Bind(left ? LeftUpperArm : RightUpperArm, s + "腕");
                Bind(left ? LeftLowerArm : RightLowerArm, s + "ひじ");
                Bind(left ? LeftHand : RightHand, s + "手首");
                var thigh = Bind(left ? LeftUpperLeg : RightUpperLeg, s + "足");
                var knee = Bind(left ? LeftLowerLeg : RightLowerLeg, s + "ひざ");
                var ankle = Bind(left ? LeftFoot : RightFoot, s + "足首");
                Bind(left ? LeftToes : RightToes, s + "つま先");
                string ik = s + "足IK";
                var keys = Track(ik);
                if (keys != null)
                {
                    Vector3 legAxis = toAvatar * (knee.bone.position - thigh.bone.position).normalized;
                    Vector3 bend = Vector3.ProjectOnPlane(Vector3.forward, legAxis);
                    if (bend.sqrMagnitude < .0001f) bend = Vector3.ProjectOnPlane(Vector3.up, legAxis);
                    feet.Add(new Foot { keys = keys, name = ik, thigh = thigh.bone, knee = knee.bone, ankle = ankle.bone,
                        localBend = Quaternion.Inverse(thigh.world) * bend.normalized,
                        start = toAvatar * (ankle.bone.position - origin.position), rotation = ankle.world });
                }
                string[] fingers = { "親指", "人指", "中指", "薬指", "小指" };
                int first = (int)(left ? LeftThumbProximal : RightThumbProximal);
                for (int f = 0; f < fingers.Length; ++f)
                    for (int j = 0; j < 3; ++j)
                        Bind((HumanBodyBones)(first + f * 3 + j), s + fingers[f] + (j + (f == 0 ? 0 : 1)));
            }

            foreach (var mesh in avatar.GetComponentsInChildren<SkinnedMeshRenderer>(true))
            {
                if (!mesh.sharedMesh) continue;
                for (int i = 0; i < mesh.sharedMesh.blendShapeCount; ++i)
                {
                    string name = mesh.sharedMesh.GetBlendShapeName(i).Normalize(NormalizationForm.FormKC);
                    if (motion.expressions.TryGetValue(name, out var keys)) shapes.Add((mesh, i, keys));
                }
            }
            if (master == null && center == null && groove == null && !joints.Exists(j => j.keys != null)
                && feet.Count == 0 && shapes.Count == 0 && !(mergeUpper && upper2 != null))
                throw new ArgumentException("此 VMD 中没有与角色匹配的标准 MMD 骨骼或同名表情。");
        }

        internal void Sample(float frame)
        {
            Pose root = VmdMotion.Bone(master, frame);
            Pose middle = VmdMotion.Bone(center, frame).GetTransformedBy(root);
            middle = VmdMotion.Bone(groove, frame).GetTransformedBy(middle);
            Quaternion pelvis = VmdMotion.Bone(lower, frame).rotation;
            var origin = avatar.transform;
            hips.bone.position = origin.position + origin.rotation * (root.rotation * hipStart + middle.position * unit);
            hips.Rotate(middle.rotation * pelvis);
            foreach (var joint in joints)
            {
                if (joint == hips) continue;
                Quaternion rotation = VmdMotion.Bone(joint.keys, frame).rotation;
                if (joint == spine)
                {
                    // Upper and lower body are siblings in MMD, but spine is a child of hips in Mecanim.
                    rotation = Quaternion.Inverse(pelvis) * rotation;
                    if (mergeUpper) rotation *= VmdMotion.Bone(upper2, frame).rotation;
                }
                joint.Rotate(rotation);
            }
            var worldRoot = new Pose(origin.position + origin.rotation * (root.position * unit), origin.rotation * root.rotation);
            foreach (var foot in feet)
                if (motion.IkEnabled(foot.name, frame)) foot.Apply(worldRoot, frame, unit);
            foreach (var shape in shapes)
            {
                float t = VmdMotion.Segment(shape.keys, frame, out var a, out var b);
                shape.mesh.SetBlendShapeWeight(shape.index, 100 * Mathf.Lerp(a.value, b.value, t));
            }
        }
    }
}
