using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;
using UnityEngine.SceneManagement;

namespace Hazyshore.VrcLibrary.Editor
{
    [InitializeOnLoad]
    internal static class WorkspaceAppearance
    {
        internal sealed class FolderInfo { public string icon = ""; public string[] contents = Array.Empty<string>(); public bool empty; }
        sealed class Gesture { internal int id; internal Vector2 down; internal UnityEngine.Object[] objects; internal bool dragging; }
        static readonly Dictionary<string, FolderInfo> folderCache = new Dictionary<string, FolderInfo>();
        static readonly Queue<string> pending = new Queue<string>();
        static readonly HashSet<string> queued = new HashSet<string>();
        static readonly Dictionary<int, Component[]> components = new Dictionary<int, Component[]>();
        static readonly Dictionary<int, WorkspaceMark> objectMarks = new Dictionary<int, WorkspaceMark>();
        static readonly Dictionary<string, WorkspaceMark> folderMarks = new Dictionary<string, WorkspaceMark>();
        static readonly Dictionary<int, Gesture> gestures = new Dictionary<int, Gesture>();
        static readonly Dictionary<Color, Texture2D> gradients = new Dictionary<Color, Texture2D>();
        static double nextWork, nextDetection;
        static bool originalFolders, originalHierarchy;
        static GUIStyle hierarchyPrefabArrow;
        // 每画一行都要取 ID：只查资源数据库，LoadMainAssetAtPath 会把看到的 FBX、贴图整个读进内存。
        static readonly Func<string,int> mainAssetId = MainAssetIdLookup();
        static Func<string,int> MainAssetIdLookup()
        {
            var method = typeof(AssetDatabase).GetMethod("GetMainAssetInstanceID",System.Reflection.BindingFlags.Static | System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.NonPublic,null,new[] { typeof(string) },null);
            var lookup = method == null ? null : Delegate.CreateDelegate(typeof(Func<string,int>),method,false) as Func<string,int>;
            return lookup ?? (path => { var asset = AssetDatabase.LoadMainAssetAtPath(path); return asset ? asset.GetInstanceID() : 0; });
        }
        // Unity 2022.3 的回调无条件扣去 Prefab 按钮列，完整行仍延伸到滚动条前。
        static float HierarchyCallbackInset()
        {
            if (hierarchyPrefabArrow == null)
            {
                var styles = typeof(EditorWindow).Assembly.GetType("UnityEditor.GameObjectTreeViewGUI+GameObjectStyles");
                hierarchyPrefabArrow = styles?.GetField("rightArrow",System.Reflection.BindingFlags.Static | System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.NonPublic)?.GetValue(null) as GUIStyle;
            }
            return hierarchyPrefabArrow != null ? hierarchyPrefabArrow.fixedWidth+hierarchyPrefabArrow.margin.horizontal : 16;
        }
        internal static bool FoldersEnabled => WorkspaceAppearanceData.instance.folders && !originalFolders;
        internal static bool HierarchyEnabled => WorkspaceAppearanceData.instance.hierarchy && !originalHierarchy;
        static WorkspaceAppearance()
        {
            EditorApplication.projectWindowItemOnGUI += ProjectRow; CleanupMarks.DrawAfterDecorations();
            EditorApplication.hierarchyWindowItemOnGUI += HierarchyRow;
            EditorApplication.projectChanged += Clear; EditorApplication.hierarchyChanged += ClearObjects;
            EditorApplication.hierarchyChanged += WorkspaceHierarchyInsight.HierarchyChanged;
            ObjectChangeEvents.changesPublished += ObjectsChanged; Undo.undoRedoPerformed += OnUndo; EditorApplication.update += Update;
            EditorApplication.update += WorkspaceHierarchyInsight.Tick;
            EditorApplication.playModeStateChanged += _ => WorkspaceHierarchyInsight.Clear();
            UnityEditor.SceneManagement.EditorSceneManager.sceneClosed += WorkspaceHierarchyInsight.SceneClosed;
            AssemblyReloadEvents.beforeAssemblyReload += () => { foreach (var t in gradients.Values) if (t) UnityEngine.Object.DestroyImmediate(t); };
            Refresh();
        }
        internal static void ClearDisplayCaches()
        {
            WorkspaceHierarchyInsight.Clear();
            Refresh();
        }
        internal static void Refresh()
        {
            originalFolders = WorkspaceAppearanceStore.OriginalActive(false); originalHierarchy = WorkspaceAppearanceStore.OriginalActive(true);
            var options = WorkspaceAppearanceData.instance.Options(true);
            if (!HierarchyEnabled || (!options.problems && !options.meshStats)) WorkspaceHierarchyInsight.Clear();
            folderMarks.Clear(); ClearObjects(); EditorApplication.RepaintProjectWindow(); EditorApplication.RepaintHierarchyWindow(); WorkspaceNavigator.RepaintAll();
        }
        static void OnUndo() { WorkspaceTeamStorage.RestoreUndo(); WorkspaceAppearanceData.instance.Persist(); }
        static void Clear() { folderCache.Clear(); pending.Clear(); queued.Clear(); WorkspaceFolderSizes.MarkDirty(); WorkspaceSources.Forget(); Refresh(); }
        static void ClearObjects() { components.Clear(); objectMarks.Clear(); WorkspaceHierarchyGuides.Clear(); }
        static void ObjectsChanged(ref ObjectChangeEventStream stream)
        {
            WorkspaceHierarchyInsight.Changes(ref stream);
            for (int i = 0; i < stream.length; i++)
                if (stream.GetEventType(i) == ObjectChangeKind.ChangeGameObjectStructure || stream.GetEventType(i) == ObjectChangeKind.ChangeGameObjectParent || stream.GetEventType(i) == ObjectChangeKind.UpdatePrefabInstances) { ClearObjects(); break; }
        }
        static void Update()
        {
            if (EditorApplication.timeSinceStartup < nextWork || EditorApplication.isCompiling || EditorApplication.isUpdating) return;
            nextWork = EditorApplication.timeSinceStartup + .1;
            if (WorkspaceAppearanceData.instance.Options(false).folderSize) WorkspaceFolderSizes.Tick();
            if (EditorApplication.timeSinceStartup >= nextDetection)
            { nextDetection = EditorApplication.timeSinceStartup + 1; WorkspaceSources.Tick(); if (originalFolders != WorkspaceAppearanceStore.OriginalActive(false) || originalHierarchy != WorkspaceAppearanceStore.OriginalActive(true)) Refresh(); }
            double stop = EditorApplication.timeSinceStartup + .02;
            while (pending.Count > 0 && EditorApplication.timeSinceStartup < stop)
            {
                var path = pending.Dequeue(); queued.Remove(path);
                try { folderCache[path] = InspectFolder(path); }
                catch (IOException) { folderCache[path] = new FolderInfo(); }
                catch (UnauthorizedAccessException) { folderCache[path] = new FolderInfo(); }
                EditorApplication.RepaintProjectWindow();
            }
        }
        internal static string IconForPath(string path)
        {
            switch (Path.GetExtension(path).ToLowerInvariant())
            {
                case ".prefab": return "Prefab Icon";
                case ".mat": return "Material Icon";
                case ".png": case ".jpg": case ".jpeg": case ".tga": case ".psd": case ".psb": case ".exr": case ".dds": case ".tif": case ".tiff": case ".bmp": return "Texture Icon";
                case ".fbx": case ".obj": case ".blend": return "Mesh Icon";
                case ".anim": return "AnimationClip Icon";
                case ".controller": case ".overridecontroller": return "AnimatorController Icon";
                case ".wav": case ".mp3": case ".ogg": case ".aiff": return "AudioClip Icon";
                case ".unity": return "SceneAsset Icon";
                case ".cs": return "cs Script Icon";
                case ".asmdef": case ".asmref": return "AssemblyDefinitionAsset Icon";
                case ".shader": return "Shader Icon";
                case ".cginc": case ".hlsl": return "ShaderInclude Icon";
                case ".compute": return "ComputeShader Icon";
                case ".asset": return "ScriptableObject Icon";
                case ".txt": case ".json": case ".md": return "TextAsset Icon";
                default: return "DefaultAsset Icon";
            }
        }
        internal static FolderInfo InspectFolder(string path)
        {
            var keys = new HashSet<string>(); var families = new List<string>(); bool empty = true;
            string physical = path;
            if (path.StartsWith("Packages/",StringComparison.Ordinal))
            {
                var package = UnityEditor.PackageManager.PackageInfo.FindForAssetPath(path);
                if (package != null) physical = Path.Combine(package.resolvedPath,path.Substring(package.assetPath.Length).TrimStart('/'));
            }
            if (Directory.Exists(physical))
                foreach (var file in Directory.EnumerateFileSystemEntries(physical))
                {
                    if (file.EndsWith(".meta",StringComparison.OrdinalIgnoreCase)) continue;
                    empty = false; if (Directory.Exists(file)) continue;
                    var assetPath = path.TrimEnd('/') + "/" + Path.GetFileName(file); var type = AssetDatabase.GetMainAssetTypeAtPath(assetPath);
                    string icon = IconForPath(file);
                    var cached = AssetDatabase.GetCachedIcon(assetPath);
                    if (cached && type != typeof(DefaultAsset))
                    {
                        var name = cached.name.StartsWith("d_") ? cached.name.Substring(2) : cached.name;
                        var custom = AssetDatabase.GetAssetPath(cached);
                        if (!string.IsNullOrEmpty(custom)) icon = AssetDatabase.AssetPathToGUID(custom);
                        else if (WorkspaceIcons.Get(name)) icon = name;
                    }
                    if (type != null && typeof(Texture).IsAssignableFrom(type)) icon = "Texture Icon";
                    if (type != null && typeof(ScriptableObject).IsAssignableFrom(type)) families.Add("ScriptableObject Icon");
                    else if (type == typeof(GameObject)) families.Add("Prefab Icon");
                    else families.Add(icon == "AssemblyDefinitionAsset Icon" ? "cs Script Icon" : icon);
                    if (icon != "DefaultAsset Icon" && icon != "TextAsset Icon") keys.Add(icon);
                }
            if (keys.Contains("cs Script Icon")) keys.Remove("AssemblyDefinitionAsset Icon");
            if (keys.Contains("Shader Icon")) keys.Remove("ShaderInclude Icon");
            var priority = new[] { "SceneAsset Icon","Prefab Icon","Mesh Icon","Material Icon","Texture Icon","cs Script Icon","Shader Icon","ComputeShader Icon","ShaderInclude Icon","ScriptableObject Icon" };
            var sorted = keys.OrderBy(k => Array.IndexOf(priority,k) < 0 ? 100 : Array.IndexOf(priority,k)).ThenBy(k => k,StringComparer.Ordinal).ToArray();
            string auto = families.Count > 0 && families.Distinct().Count() == 1 ? families[0] : "";
            if (!new[] { "SceneAsset Icon","Prefab Icon","Material Icon","Texture Icon","TerrainData Icon","AudioClip Icon","Shader Icon","ComputeShader Icon","cs Script Icon","ScriptableObject Icon" }.Contains(auto)) auto = "";
            return new FolderInfo { icon = auto, contents = sorted, empty = empty };
        }
        static FolderInfo Info(string path)
        {
            if (folderCache.TryGetValue(path,out var info)) return info;
            if (queued.Add(path)) pending.Enqueue(path); return null;
        }
        internal static void FolderBookmarkIcon(Rect rect, string path, float opacity)
        {
            if (string.IsNullOrEmpty(path)) { WorkspaceIcons.Draw(rect,"FolderEmpty Icon",new Color(1,1,1,opacity)); return; }
            var mark = WorkspaceAppearanceStore.Folder(path); var info = Info(path); var options = WorkspaceAppearanceData.instance.Options(false);
            var color = mark?.color ?? Color.white; if (color.a == 0) color = Color.white; color.a = opacity;
            WorkspaceIcons.Draw(rect,info?.empty == true ? (mark?.color.a > 0 ? "FolderEmpty On Icon" : "FolderEmpty Icon") : (mark?.color.a > 0 ? "Folder On Icon" : "Folder Icon"),color);
            string icon = !string.IsNullOrEmpty(mark?.icon) ? mark.icon : options.automaticIcons ? info?.icon : null;
            if (!string.IsNullOrEmpty(icon)) WorkspaceIcons.Draw(new Rect(rect.xMax-8,rect.yMax-10,10,10),icon,new Color(1,1,1,opacity));
        }
        internal static Color Background => EditorGUIUtility.isProSkin ? new Color(.2196f,.2196f,.2196f) : new Color(.76f,.76f,.76f);
        static Color RowBackground(bool selected, EditorWindow window) => selected ? (window && window.hasFocus ? new Color(.172f,.365f,.529f) : EditorGUIUtility.isProSkin ? new Color(.285f,.285f,.285f) : new Color(.68f,.68f,.68f)) : Background;
        static void RestoreHierarchyRowBackground(Rect rect, int id, bool selected, EditorWindow window)
        {
            EditorGUI.DrawRect(rect,RowBackground(selected,window));
            if (selected) return;
            var tree = WorkspaceTreeCommands.Tree(window,true);
            var hovered = WorkspaceTreeCommands.Member(tree,"hoveredItem");
            if (!(WorkspaceTreeCommands.Member(hovered,"id") is int hoveredId) || hoveredId != id) return;
            if (WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(tree,"gui"),"isDragging") is bool dragging && dragging) return;
            // Use the same native hover layer as the rest of this row, instead of a flat name plate.
            var styles = typeof(EditorWindow).Assembly.GetType("UnityEditor.GameObjectTreeViewGUI+GameObjectStyles");
            var flags = System.Reflection.BindingFlags.Static | System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.NonPublic;
            var style = styles?.GetField("hoveredItemBackgroundStyle",flags)?.GetValue(null) as GUIStyle;
            if (style != null && styles.GetField("hoveredBackgroundColor",flags)?.GetValue(null) is Color color)
            {
                var previous = GUI.backgroundColor;
                try { GUI.backgroundColor = color; GUI.Label(rect,GUIContent.none,style); }
                finally { GUI.backgroundColor = previous; }
            }
        }
        static void Underlay(Rect rect, WorkspaceMark mark, WorkspaceFeatureOptions options, bool selected, EditorWindow window, bool hierarchy, bool force = false)
        {
            if (Event.current.type != EventType.Repaint || rect.height > 22 || !options.backgrounds && !force || mark == null || mark.color.a <= 0) return;
            bool dark = EditorGUIUtility.isProSkin, hovered = new Rect(0,rect.y,rect.xMax,rect.height).Contains(Event.current.mousePosition);
            var color = hierarchy ? mark.color : Color.Lerp(mark.color,dark ? new Color(.05f,.05f,.05f) : new Color(.8f,.8f,.8f),dark ? .42f : .5f);
            if (hovered) color *= dark ? 1.1f : .92f; if (selected) color *= dark ? 1.2f : .8f;
            bool gradient = WorkspaceAppearanceData.instance.Palette(hierarchy).gradients && !(hierarchy && mark.colorIndex == 1);
            if (!gradient) color = Color.Lerp(color,new Color(.2f,.2f,.2f),dark ? .25f : .03f);
            if (mark.colorInherited) color = Color.Lerp(color,dark ? new Color(hierarchy ? .25f : .24f,hierarchy ? .25f : .24f,hierarchy ? .25f : .24f) : new Color(.8f,.8f,.8f),hierarchy ? .5f : .45f);
            color.a = 1;
            float start = rect.x - (hierarchy ? 28 : 30) - (mark.colorInherited ? mark.colorDepth * 14 : 0);
            float end = rect.xMax+(hierarchy ? 0 : 16); var paint = new Rect(start,rect.y,end-start,rect.height);
            if (!selected && !mark.colorInherited) { paint.y += .5f; paint.height -= 1; }
            if (!gradient) { EditorGUI.DrawRect(paint,color); return; }
            float left = start > (hierarchy ? 32 : 4) ? 22 : 0;
            float fade = Math.Min((end-(hierarchy ? 32 : 0))*.77f,paint.width-left);
            if (left > 0) DrawFade(new Rect(start,paint.y,left,paint.height),color,true);
            if (paint.width > left + fade) EditorGUI.DrawRect(new Rect(start+left,paint.y,paint.width-left-fade,paint.height),color);
            DrawFade(new Rect(end-fade,paint.y,fade,paint.height),color,false);
        }
        static void DrawFade(Rect rect, Color color, bool left)
        {
            var key = color; key.a = left ? .9f : 1;
            if (!gradients.TryGetValue(key,out var texture))
            {
                texture = new Texture2D(128,1,TextureFormat.RGBA32,false) { hideFlags = HideFlags.HideAndDontSave, wrapMode = TextureWrapMode.Clamp };
                texture.SetPixels(Enumerable.Range(0,128).Select(i => new Color(color.r,color.g,color.b,left ? i/127f : 1-.9f*i/127f)).ToArray()); texture.Apply(); gradients[key] = texture;
            }
            GUI.DrawTexture(rect,texture,ScaleMode.StretchToFill);
        }
        static void ClearName(Rect rect, string name, bool selected, EditorWindow window)
        {
            if (Event.current.type == EventType.Repaint && !(EditorGUIUtility.editingTextField && selected)) EditorGUI.DrawRect(new Rect(rect.x,rect.y,Math.Min(rect.width,EditorStyles.label.CalcSize(new GUIContent(name)).x+22),rect.height),RowBackground(selected,window));
        }
        static void Zebra(Rect rect, WorkspaceFeatureOptions options, bool selected)
        {
            if (Event.current.type == EventType.Repaint && options.zebra && !selected && ((int)(rect.y/Math.Max(1,rect.height))&1)==0) EditorGUI.DrawRect(new Rect(0,rect.y,rect.xMax,rect.height),new Color(1,1,1,EditorGUIUtility.isProSkin ? .033f : .05f));
        }
        static bool Selected(EditorWindow window, int id, bool listArea)
        {
            if (!window) return Selection.Contains(id);
            object ids;
            if (!listArea) ids = WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Tree(window,false),"m_CachedSelection"),"m_List") ?? WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Tree(window,false),"state"),"selectedIDs");
            else
            {
                var state = WorkspaceTreeCommands.Member(window,"m_ListAreaState"); ids = WorkspaceTreeCommands.Member(state,"m_SelectedInstanceIDs") ?? WorkspaceTreeCommands.Member(state,"selectedInstanceIDs");
            }
            if (ids is IEnumerable<int> collection) return collection.Contains(id); return Selection.Contains(id);
        }
        static void Foldout(Rect rect, int id, bool children, EditorWindow window, bool hierarchy)
        {
            if (children && Event.current.type == EventType.Repaint) WorkspaceIcons.Draw(new Rect(rect.x-15.5f,rect.y,16,rect.height),WorkspaceTreeCommands.Expanded(window,hierarchy).Contains(id) ? "IN_foldout_on" : "IN_foldout",Color.white);
        }
        static void ProjectLines(Rect rect, int id, EditorWindow window)
        {
            if (Event.current.type != EventType.Repaint || rect.height > 22) return;
            var tree = WorkspaceTreeCommands.Tree(window,false); var item = WorkspaceTreeCommands.Call(tree,"FindItem",id) ?? WorkspaceTreeCommands.Call(WorkspaceTreeCommands.Member(tree,"data"),"FindItem",id);
            var parent = WorkspaceTreeCommands.Member(item,"parent"); int level = 0;
            var line = new Color(.5f,.5f,.5f,.3f);
            for (var child = item; parent != null && level < 32; child = parent,parent = WorkspaceTreeCommands.Member(parent,"parent"),level++)
            {
                var children = WorkspaceTreeCommands.Member(parent,"children") as System.Collections.IList;
                bool last = children != null && children.Count > 0 && ReferenceEquals(children[children.Count - 1],child);
                float x = rect.x - 21 - level * 14;
                if (level == 0 || !last) EditorGUI.DrawRect(new Rect(x,rect.y,1,level == 0 && last ? rect.height * .5f : rect.height),line);
                if (level == 0) EditorGUI.DrawRect(new Rect(x,rect.center.y,Math.Max(1,rect.x - 5 - x),1),line);
            }
        }
        static void NameAndIcon(Rect rect, int id, string name, string defaultIcon, WorkspaceMark mark, bool minimal, bool selected, EditorWindow window, bool active, bool prefab, bool painted, bool bold, bool clipName)
        {
            if (Event.current.type != EventType.Repaint || EditorGUIUtility.editingTextField && selected) return;
            bool hasIcon = !string.IsNullOrEmpty(mark?.icon);
            bool redrawIcon = minimal || hasIcon || painted || bold;
            if (!redrawIcon && !clipName) return;
            var fill = new Rect(rect.x,rect.y,Math.Min(rect.width,EditorStyles.label.CalcSize(new GUIContent(name)).x + 34),rect.height);
            if (!painted && redrawIcon) RestoreHierarchyRowBackground(fill,id,selected,window);
            float x = rect.x;
            if (hasIcon || !minimal)
            {
                if (redrawIcon) WorkspaceIcons.Draw(new Rect(x,rect.y,16,16),hasIcon ? mark.icon : defaultIcon,new Color(1,1,1,active ? 1 : .5f));
                x += 16;
            }
            var style = new GUIStyle(EditorStyles.label) { fontStyle = bold ? FontStyle.Bold : FontStyle.Normal, clipping = TextClipping.Clip }; style.normal.textColor = selected || painted && EditorGUIUtility.isProSkin ? Color.white : prefab ? new Color(.45f,.68f,.94f) : EditorStyles.label.normal.textColor;
            if (!active) { var c = style.normal.textColor; c.a = .5f; style.normal.textColor = c; }
            GUI.Label(new Rect(x,rect.y,Math.Max(0,rect.xMax - x),rect.height),name,style);
        }
        static bool AltGesture(EditorWindow window, int id, Rect rect, UnityEngine.Object[] objects, Action open)
        {
            if (!window) return false; var e = Event.current; int owner = window.GetInstanceID(); gestures.TryGetValue(owner,out var gesture);
            if (e.type == EventType.MouseDown && e.button == 0 && e.alt && rect.Contains(e.mousePosition))
            { gestures[owner] = new Gesture { id = id, down = e.mousePosition, objects = objects }; GUIUtility.hotControl = GUIUtility.GetControlID(FocusType.Passive); e.Use(); return true; }
            if (gesture == null || gesture.id != id) return false;
            if (e.type == EventType.MouseDrag && Vector2.Distance(e.mousePosition,gesture.down) > 4)
            {
                gesture.dragging = true; DragAndDrop.PrepareStartDrag(); DragAndDrop.objectReferences = gesture.objects; DragAndDrop.StartDrag("VRC 素材库"); GUIUtility.hotControl = 0; gestures.Remove(owner); e.Use(); return true;
            }
            if (e.type == EventType.MouseUp && e.button == 0)
            { gestures.Remove(owner); GUIUtility.hotControl = 0; if (!gesture.dragging && rect.Contains(e.mousePosition)) open(); e.Use(); return true; }
            return false;
        }
        static EditorWindow Window(bool h) => WorkspaceNativeWindow.Current ? WorkspaceNativeWindow.Current : WorkspaceTreeCommands.FindWindow(h);
        static void ProjectRow(string guid, Rect rect)
        {
            if (!FoldersEnabled) return;
            var path = AssetDatabase.GUIDToAssetPath(guid); if (string.IsNullOrEmpty(path)) return;
            var window = Window(false); bool folder = AssetDatabase.IsValidFolder(path); bool grid = rect.height > 22; var e = Event.current;
            WorkspaceTreeAnimation.Step(window,false);
            int id = mainAssetId(path);
            if (!grid) WorkspaceTreeCommands.Observe(window,id,rect);
            if (folder)
            {
                var targets = Selection.assetGUIDs.Contains(guid) ? Selection.assetGUIDs.Where(g => AssetDatabase.IsValidFolder(AssetDatabase.GUIDToAssetPath(g))).ToArray() : new[] { guid };
                if (AltGesture(window,id,rect,targets.Select(g => AssetDatabase.LoadMainAssetAtPath(AssetDatabase.GUIDToAssetPath(g))).Where(o => o).ToArray(),() => WorkspacePalette.ShowFolders(rect,targets))) return;
            }
            var data = WorkspaceAppearanceData.instance; var options = data.Options(false);
            if (folder && !grid && options.sources && e.type == EventType.MouseDown && e.button == 0 && !e.alt)
            {
                var sources = WorkspaceSources.Of(guid); float end = rect.xMax-(CleanupMarks.MarkOf(guid).Length>0 ? 61 : 4);
                if (sources != null && SourceChip(end,rect,sources,Path.GetFileName(path),out _).Contains(e.mousePosition)) { WorkspaceSources.Open(sources); e.Use(); return; }
            }
            if (e.type != EventType.Repaint) return;
            bool twoColumns = Convert.ToInt32(WorkspaceTreeCommands.Member(window,"m_ViewMode") ?? 0) == 1;
            bool listArea = grid || twoColumns && (!folder || Math.Abs(rect.x-14)<.1f);
            bool selected = Selected(window,id,listArea);
            WorkspaceMark mark; if (!folderMarks.TryGetValue(guid,out mark)) folderMarks[guid] = mark = WorkspaceAppearanceStore.Folder(path);
            bool painted = !listArea && (options.backgrounds || options.minimal) && mark?.color.a > 0;
            string name = folder ? Path.GetFileName(path) : Path.GetFileNameWithoutExtension(path);
            if (painted || options.minimal && folder && !listArea) ClearName(rect,name,selected,window);
            if (!listArea) Underlay(rect,mark,options,selected,window,false,options.minimal);
            if (!listArea && options.lines) ProjectLines(rect,id,window);
            var info = folder ? Info(path) : null;
            string icon = !string.IsNullOrEmpty(mark?.icon) ? mark.icon : options.automaticIcons ? info?.icon : "";
            bool backgroundMode = !listArea && (options.backgrounds || options.minimal);
            if (folder && backgroundMode && !painted && !options.minimal && !string.IsNullOrEmpty(icon)) EditorGUI.DrawRect(new Rect(rect.x,rect.y,16,16),RowBackground(selected,window));
            if (folder && (!options.minimal || listArea || !string.IsNullOrEmpty(icon)))
            {
                var r = grid ? new Rect(rect.x,rect.y,rect.width,Math.Min(rect.width,rect.height-18)) : new Rect(rect.x,rect.y,16,16);
                if (backgroundMode && !string.IsNullOrEmpty(icon)) WorkspaceIcons.Draw(r,icon,Color.white);
                else if (!backgroundMode || painted)
                {
                    var color = backgroundMode ? Color.white : mark?.color ?? Color.white; if (color.a == 0) color = Color.white;
                    WorkspaceIcons.Draw(r,info?.empty == true ? (!backgroundMode && mark?.color.a > 0 ? "FolderEmpty On Icon" : "FolderEmpty Icon") : (!backgroundMode && mark?.color.a > 0 ? "Folder On Icon" : "Folder Icon"),color);
                    if (!backgroundMode && !string.IsNullOrEmpty(icon))
                    {
                        float size = grid ? Mathf.Lerp(10,24.5f,Mathf.InverseLerp(16,64,r.width)) : 10;
                        WorkspaceIcons.Draw(new Rect(r.xMax-size+(grid ? 0 : 2),r.yMax-size,size,size),icon,Color.white);
                    }
                }
            }
            if (!grid)
            {
                if (painted || options.minimal && folder && !listArea)
                {
                    bool hide = options.minimal && folder && string.IsNullOrEmpty(icon);
                    if (painted && !folder) { var cachedIcon = AssetDatabase.GetCachedIcon(path); if (cachedIcon) GUI.DrawTexture(new Rect(rect.x,rect.y,16,16),cachedIcon,ScaleMode.ScaleToFit); }
                    var style = new GUIStyle(EditorStyles.label); if (painted && EditorGUIUtility.isProSkin || selected) style.normal.textColor = Color.white;
                    GUI.Label(new Rect(rect.x+(hide ? 0 : 18),rect.y,Math.Max(0,rect.width-(hide ? 0 : 18)),rect.height),name,style);
                    var treeItem = WorkspaceTreeCommands.Call(WorkspaceTreeCommands.Tree(window,false),"FindItem",id);
                    if (treeItem == null) treeItem = WorkspaceTreeCommands.Call(WorkspaceTreeCommands.Member(WorkspaceTreeCommands.Tree(window,false),"data"),"FindItem",id);
                    var children = WorkspaceTreeCommands.Member(treeItem,"children") as System.Collections.IList;
                    if (painted) Foldout(rect,id,children?.Count>0,window,false);
                }
                float labelEnd = rect.x+20+EditorStyles.label.CalcSize(new GUIContent(name)).x;
                float right = rect.xMax-(CleanupMarks.MarkOf(guid).Length>0 ? 61 : 4);
                if (folder && options.sources)
                {
                    var sources = WorkspaceSources.Of(guid);
                    if (sources != null)
                    {
                        var chip = SourceChip(right,rect,sources,name,out var text);
                        var tip = string.Join("\n",sources.Select(s => s.title + (string.IsNullOrEmpty(s.booth) ? "" : " · BOOTH " + s.booth)));
                        EditorGUI.DrawRect(chip,new Color(.13f,.5f,.46f));
                        GUI.Label(chip,new GUIContent(text,"来自素材库：\n" + tip + "\n点击打开"),ChipStyle); right = chip.x-4;
                    }
                }
                if (folder && options.folderSize)
                {
                    long size = WorkspaceFolderSizes.Get(path);
                    if (size > 0)
                    {
                        var label = new GUIContent(WorkspaceFolderSizes.Format(size)); float width = EditorStyles.miniLabel.CalcSize(label).x;
                        if (right-width >= labelEnd+6)
                        {
                            var style = size >= 1L << 30 ? LargeSizeStyle : SizeStyle;
                            GUI.Label(new Rect(right-width,rect.y,width,rect.height),label,style); right -= width+4;
                        }
                    }
                }
                if (folder && options.minimap && !listArea && info != null)
                {
                    foreach (var content in info.contents) { if (right-13<labelEnd+8) break; right-=13; WorkspaceIcons.Draw(new Rect(right,rect.y+2,12,12),content,new Color(1,1,1,.55f)); }
                }
                if (!listArea) Zebra(rect,options,selected);
            }
            if (grid && options.twoLineNames) TwoLineName(rect,folder ? Path.GetFileName(path) : Path.GetFileNameWithoutExtension(path),selected,window);
            WorkspaceReveals.Draw(id,rect);
        }
        static GUIStyle chipStyle, sizeStyle, largeSizeStyle, statsStyle;
        static GUIStyle ChipStyle => chipStyle ?? (chipStyle = new GUIStyle(EditorStyles.miniLabel) { alignment = TextAnchor.MiddleCenter, fontSize = 9, padding = new RectOffset(4,4,0,0), normal = { textColor = Color.white } });
        static GUIStyle SizeStyle => sizeStyle ?? (sizeStyle = new GUIStyle(EditorStyles.miniLabel) { alignment = TextAnchor.MiddleRight, normal = { textColor = EditorGUIUtility.isProSkin ? new Color(1,1,1,.45f) : new Color(0,0,0,.5f) } });
        static GUIStyle LargeSizeStyle => largeSizeStyle ?? (largeSizeStyle = new GUIStyle(SizeStyle) { normal = { textColor = new Color(.88f,.59f,.16f) } });
        static GUIStyle StatsStyle => statsStyle ?? (statsStyle = new GUIStyle(SizeStyle));
        // 来源标签：写素材名前几个字；放不下时只写「库」，完整名字在提示里。
        static Rect SourceChip(float right, Rect row, List<WorkspaceSources.Source> sources, string name, out string text)
        {
            var title = sources[0].title ?? ""; text = (title.Length > 10 ? title.Substring(0,10) + "…" : title) + (sources.Count > 1 ? " +" + (sources.Count-1) : "");
            float labelEnd = row.x+20+EditorStyles.label.CalcSize(new GUIContent(name)).x, width = ChipStyle.CalcSize(new GUIContent(text)).x;
            if (right-width < labelEnd+6) { text = "库"; width = ChipStyle.CalcSize(new GUIContent(text)).x; }
            return new Rect(right-width,row.y+(row.height-13)/2,width,13);
        }
        static void TwoLineName(Rect rect, string name, bool selected, EditorWindow window)
        {
            if (selected && EditorGUIUtility.editingTextField) return;
            var style = new GUIStyle(EditorStyles.label) { alignment = TextAnchor.UpperCenter, wordWrap = false, clipping = TextClipping.Clip };
            float width = rect.width; string first = name, second = "";
            if (style.CalcSize(new GUIContent(name)).x > width)
            {
                int split = 1;
                for (int i = 1; i < name.Length; i++) if (style.CalcSize(new GUIContent(name.Substring(0,i))).x <= width) split = i; else break;
                int clean = name.LastIndexOfAny(new[] { ' ','_','-','.' },Math.Min(split,name.Length - 1));
                if (clean > split / 2) split = clean + 1;
                first = name.Substring(0,split).TrimEnd(); second = name.Substring(split).TrimStart();
                while (second.Length > 1 && style.CalcSize(new GUIContent(second + "…")).x > width) second = second.Substring(0,second.Length - 1);
                if (split + second.Length < name.Length) second += "…";
            }
            var label = new Rect(rect.x,rect.yMax - 30,width,32); EditorGUI.DrawRect(label,Background);
            if (selected) { EditorGUI.DrawRect(label,RowBackground(true,window)); style.normal.textColor = Color.white; }
            GUI.Label(label,first + (second.Length > 0 ? "\n" + second : ""),style);
        }
        static void HierarchyRow(int id, Rect rect)
        {
            if (!HierarchyEnabled) return;
            var window = Window(true); var data = WorkspaceAppearanceData.instance; var options = data.Options(true); var e = Event.current;
            WorkspaceTreeAnimation.Step(window,true);
            var go = EditorUtility.InstanceIDToObject(id) as GameObject;
            if (!go)
            {
                WorkspaceTreeCommands.Observe(window,id,new Rect(0,rect.y,rect.xMax,rect.height));
                if (!options.sceneSelector) return;
                var scene = Enumerable.Range(0,SceneManager.sceneCount).Select(SceneManager.GetSceneAt).FirstOrDefault(s => s.handle == id);
                if (!scene.IsValid()) return;
                var button = new Rect(rect.x,rect.y,Math.Max(0,rect.width - 25),rect.height);
                if (e.type == EventType.MouseUp && e.button == 0 && button.Contains(e.mousePosition)) { WorkspaceSceneSelector.Open(rect,scene); e.Use(); }
                if (e.type == EventType.Repaint) GUI.Label(new Rect(rect.xMax - 20,rect.y,18,rect.height),"▾",EditorStyles.miniLabel);
                return;
            }
            float prefabColumn = HierarchyCallbackInset(); rect.xMax += prefabColumn;
            WorkspaceTreeCommands.Observe(window,id,new Rect(0,rect.y,rect.xMax,rect.height));
            if (!objectMarks.TryGetValue(id,out var mark)) objectMarks[id] = mark = WorkspaceAppearanceStore.Object(go);
            bool selected = e.type == EventType.Repaint ? WorkspaceNativeWindow.HierarchyRowSelected(window,id) : Selection.Contains(id);
            bool hovered = new Rect(0,rect.y,rect.xMax,rect.height).Contains(e.mousePosition);
            bool painted = mark?.color.a > 0;
            bool defaultParent = WorkspaceTreeCommands.DefaultParent == go;
            var insight = options.problems || options.meshStats ? WorkspaceHierarchyInsight.Get(go) : null;
            string stats = options.meshStats ? insight?.Stats : null;
            bool flagged = options.problems && insight != null && insight.problem.Length + insight.childProblem.Length > 0;
            float nameEnd = options.activation || options.minimap || stats != null || flagged || defaultParent
                ? rect.x + EditorStyles.label.CalcSize(new GUIContent(go.name)).x + 20 : 0;
            bool prefabButton = PrefabUtility.IsAnyPrefabInstanceRoot(go) && !PrefabUtility.IsPartOfModelPrefab(go);
            float right = rect.xMax-2-(prefabButton ? prefabColumn : 0);
            var labelRect = rect;
            bool clipName = false;
            if (options.activation)
            {
                float size = WorkspaceHierarchyActivation.ToggleSize;
                // Align the eyes just before the prefab arrow slot, even on rows without an arrow.
                var button = new Rect(rect.xMax-prefabColumn-2-size,rect.center.y-size/2,size,size);
                if (button.x >= rect.x && WorkspaceHierarchyActivation.Collect(window,go,button))
                {
                    right = button.x-3;
                    clipName = nameEnd > right;
                    labelRect.xMax = Mathf.Max(rect.x,right-(clipName && flagged ? 14 : 0));
                }
            }
            if (clipName && !painted && e.type == EventType.Repaint && !(EditorGUIUtility.editingTextField && selected))
            {
                // The native tree already drew the name. Clear only its text before redrawing it within the label area.
                float textStart = rect.x+16;
                float textEnd = Mathf.Min(nameEnd+4,rect.xMax-(prefabButton ? prefabColumn : 0));
                if (textEnd > textStart) RestoreHierarchyRowBackground(new Rect(textStart,rect.y,textEnd-textStart,rect.height),id,selected,window);
            }
            if (painted) ClearName(rect,go.name,selected,window);
            Underlay(rect,mark,options,selected,window,true,true);
            if (e.type == EventType.Repaint)
            {
                if (options.lines) WorkspaceHierarchyGuides.Draw(rect,go.transform,window);
                if (clipName || painted || options.minimal || defaultParent || !string.IsNullOrEmpty(mark?.icon))
                {
                    bool prefab = PrefabUtility.IsPartOfPrefabInstance(go);
                    NameAndIcon(labelRect,id,go.name,prefab ? "Prefab Icon" : "GameObject Icon",mark,options.minimal,selected,window,go.activeInHierarchy,prefab,painted,defaultParent,clipName);
                }
            }
            if (painted) Foldout(rect,id,go.transform.childCount>0,window,true);
            if (flagged && e.type == EventType.Repaint)
                ProblemMark(new Rect(clipName ? labelRect.xMax : nameEnd,rect.y+2,12,12),insight);
            if (options.minimap || stats != null)
            {
                float labelEnd = nameEnd + 10 + (flagged ? 14 : 0);
                float statsWidth = stats != null ? EditorStyles.miniLabel.CalcSize(new GUIContent(stats)).x : 0;
                if (options.minimap)
                {
                    if (!components.TryGetValue(id,out var list)) components[id] = list = go.GetComponents<Component>();
                    foreach (var component in list)
                    {
                        if (component is Transform) continue; if (right - 13 < labelEnd + statsWidth) break; right -= 13;
                        ComponentButton(new Rect(right,rect.y + 1,13,14),component,rect);
                    }
                    if (hovered && e.alt) ComponentButton(new Rect(1,rect.y + 1,15,14),go.transform,rect);
                }
                if (stats != null && e.type == EventType.Repaint && right-statsWidth-4 >= labelEnd)
                    GUI.Label(new Rect(right-statsWidth-4,rect.y,statsWidth,rect.height),stats,StatsStyle);
            }
            if (defaultParent && !clipName)
            {
                float x = nameEnd - (options.minimal && string.IsNullOrEmpty(mark?.icon) ? 16 : 0);
                GUI.Label(new Rect(x,rect.y,85,rect.height),"Default parent",EditorStyles.miniLabel);
                if (hovered && GUI.Button(new Rect(x + 78,rect.y,16,rect.height),"×",GUIStyle.none)) EditorUtility.ClearDefaultParentObject();
            }
            if ((e.type == EventType.MouseDown && e.alt && e.button == 0 && rect.Contains(e.mousePosition)) ||
                ((e.type == EventType.MouseDrag || e.type == EventType.MouseUp) && window &&
                    gestures.TryGetValue(window.GetInstanceID(),out var gesture) && gesture.id == id))
            {
                var targets = selected ? Selection.gameObjects : new[] { go };
                AltGesture(window,id,rect,targets,() => WorkspacePalette.ShowObjects(rect,targets));
            }
            Zebra(rect,options,selected);
            WorkspaceReveals.Draw(id,new Rect(0,rect.y,rect.xMax,rect.height));
        }
        static void ProblemMark(Rect rect, WorkspaceHierarchyInsight.Row insight)
        {
            if (insight.problem.Length > 0)
            {
                WorkspaceIcons.Draw(rect,"console.erroricon.sml",Color.white);
                GUI.Label(rect,new GUIContent("",insight.problem + (insight.childProblem.Length > 0 ? "\n子物体：\n" + insight.childProblem : "")));
                return;
            }
            var dot = new Rect(rect.x+3,rect.y+3,6,6); EditorGUI.DrawRect(dot,new Color(.9f,.3f,.27f));
            GUI.Label(rect,new GUIContent("","子物体有问题：\n" + insight.childProblem));
        }
        static void ComponentButton(Rect rect, Component component, Rect row)
        {
            var e = Event.current;
            if (!component) { GUI.Label(rect,new GUIContent("!","丢失脚本"),EditorStyles.boldLabel); return; }
            var texture = EditorGUIUtility.ObjectContent(component,component.GetType()).image;
            var color = GUI.color; GUI.color = new Color(1,1,1,e.alt && rect.Contains(e.mousePosition) || WorkspaceComponentPopup.IsFloating(component) ? 1 : EditorGUIUtility.isProSkin ? .47f : .7f);
            if (e.type == EventType.Repaint && texture) GUI.DrawTexture(new Rect(rect.x + 1,rect.y + 1,12,12),texture,ScaleMode.ScaleToFit); GUI.color = color;
            GUI.Label(rect,new GUIContent("",component.GetType().Name + " · Alt + 单击检查"));
            if (!e.alt || !rect.Contains(e.mousePosition)) return;
            if (e.type == EventType.MouseDown) { e.Use(); return; }
            if (e.type == EventType.MouseUp)
            { WorkspaceComponentPopup.Show(new Rect(row.xMax + 25,row.y,1,1),component); e.Use(); }
        }
        internal static void SetActive(IEnumerable<GameObject> objects, bool active)
        {
            var targets = objects.Where(go => go && !EditorUtility.IsPersistent(go) && (go.hideFlags & HideFlags.NotEditable) == 0).ToArray();
            Undo.RecordObjects(targets,active ? "启用物体" : "停用物体"); foreach (var go in targets) { go.SetActive(active); PrefabUtility.RecordPrefabInstancePropertyModifications(go); }
        }
    }
}
