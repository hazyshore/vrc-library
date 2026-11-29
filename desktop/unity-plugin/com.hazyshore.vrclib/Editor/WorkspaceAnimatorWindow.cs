using UnityEditor;

namespace Hazyshore.VrcLibrary.Editor
{
    // Upgrade migration: close the removed 0.19.0 report window restored from a saved layout.
    // No menus or UI remain; keep the type so Unity does not restore a Missing EditorWindow.
    internal sealed class WorkspaceAnimatorWindow : EditorWindow
    {
        void OnEnable() { EditorApplication.delayCall += CloseRetiredWindow; }
        void OnDisable() { EditorApplication.delayCall -= CloseRetiredWindow; }
        void CloseRetiredWindow() { if (this) Close(); }
    }
}
