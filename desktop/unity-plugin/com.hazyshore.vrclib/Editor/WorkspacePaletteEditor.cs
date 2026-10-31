using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    internal sealed class WorkspacePaletteEditor : EditorWindow
    {
        [SerializeField] bool hierarchy;
        Vector2 scroll;
        UnityEditorInternal.ReorderableList rows;
        WorkspacePaletteDefinition boundPalette;
        internal static void Open(bool hierarchy)
        {
            var w = GetWindow<WorkspacePaletteEditor>(hierarchy ? "层级调色板" : "文件夹调色板");
            w.hierarchy = hierarchy; w.minSize = new Vector2(420, 380); w.Show();
        }
        void OnGUI()
        {
            var data = WorkspaceAppearanceData.instance; var p = data.Palette(hierarchy);
            GUILayout.Space(8); GUILayout.Label(hierarchy ? "Hierarchy 调色板" : "Project 调色板", EditorStyles.boldLabel);
            Undo.RecordObject(data, "编辑调色板"); EditorGUI.BeginChangeCheck();
            scroll = EditorGUILayout.BeginScrollView(scroll);
            p.colorsEnabled = EditorGUILayout.Toggle("启用颜色行", p.colorsEnabled);
            p.gradients = EditorGUILayout.Toggle("背景渐变", p.gradients);
            p.saturation = EditorGUILayout.Slider("饱和度", p.saturation, 0, 2);
            p.brightness = EditorGUILayout.Slider("亮度", p.brightness, 0, 2);
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("重置颜色")) { p.colors = WorkspacePaletteDefinition.Defaults(hierarchy).colors; data.Persist(); }
                if (GUILayout.Button("添加颜色")) { p.colors.Add(Color.white); data.Persist(); }
            }
            for (int i = 0; i < p.colors.Count; i++)
            {
                using (new EditorGUILayout.HorizontalScope())
                {
                    GUILayout.Label((i + 1).ToString(), GUILayout.Width(22));
                    p.colors[i] = EditorGUILayout.ColorField(p.colors[i]);
                    if (GUILayout.Button("↑", GUILayout.Width(24)) && i > 0) { var c = p.colors[i]; p.colors[i] = p.colors[i - 1]; p.colors[i - 1] = c; data.Persist(); }
                    if (GUILayout.Button("×", GUILayout.Width(24))) { p.colors.RemoveAt(i); data.Persist(); GUIUtility.ExitGUI(); }
                }
            }
            GUILayout.Space(12); GUILayout.Label("图标行 · 拖动左侧手柄排序；拖贴图到行中添加", EditorStyles.boldLabel);
            DrawRows(p);
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("添加图标行")) { p.rows.Add(new WorkspaceIconRow()); data.Persist(); }
                if (GUILayout.Button("重置图标")) { p.rows = WorkspacePaletteDefinition.Defaults(hierarchy).rows; data.Persist(); }
            }
            EditorGUILayout.EndScrollView();
            if (EditorGUI.EndChangeCheck()) data.Persist();
            using (new EditorGUILayout.HorizontalScope())
            {
                if (GUILayout.Button("导出调色板…")) Export(p);
                if (GUILayout.Button("导入调色板…"))
                {
                    var path = EditorUtility.OpenFilePanel("导入调色板 JSON", "", "json");
                    if (!string.IsNullOrEmpty(path))
                    {
                        try { var imported = JsonUtility.FromJson<WorkspacePaletteDefinition>(File.ReadAllText(path)); Validate(imported); data.Changed("导入调色板"); if (hierarchy) data.hierarchyPalette = imported; else data.folderPalette = imported; data.Persist(); }
                        catch (Exception e) { EditorUtility.DisplayDialog("导入失败", e.Message, "关闭"); }
                    }
                }
                if (GUILayout.Button("导出含自定图标的包…")) ExportPackage(p);
            }
        }
        void DrawRows(WorkspacePaletteDefinition palette)
        {
            var data = WorkspaceAppearanceData.instance;
            if (rows == null || !ReferenceEquals(boundPalette,palette) || !ReferenceEquals(rows.list,palette.rows))
            {
                boundPalette = palette;
                rows = new UnityEditorInternal.ReorderableList(palette.rows,typeof(WorkspaceIconRow),true,false,false,false);
                rows.elementHeightCallback = index =>
                {
                    if (index < 0 || index >= palette.rows.Count) return 40;
                    int columns = Math.Max(1,(int)((position.width-100)/28));
                    return 32 + Math.Max(1,(palette.rows[index].icons.Count+columns-1)/columns)*28;
                };
                rows.drawElementCallback = (rect,index,active,focused) => DrawRow(rect,index,palette);
                rows.onReorderCallback = list => { data.Persist(); Repaint(); };
            }
            rows.DoLayoutList();
        }
        void DrawRow(Rect rect, int index, WorkspacePaletteDefinition palette)
        {
            if (index < 0 || index >= palette.rows.Count) return;
            var data = WorkspaceAppearanceData.instance; var row = palette.rows[index];
            row.enabled = EditorGUI.Toggle(new Rect(rect.x,rect.y+4,18,18),row.enabled);
            GUI.Label(new Rect(rect.x+22,rect.y+3,100,20),"图标行 "+(index+1),EditorStyles.miniLabel);
            if (GUI.Button(new Rect(rect.xMax-51,rect.y+2,24,20),new GUIContent("+","添加内置图标或自定义图片"))) WorkspaceIconPicker.Open(icon=>{ WorkspaceIconCustomization.Add(hierarchy,icon,index); rows=null; Repaint(); });
            if (GUI.Button(new Rect(rect.xMax-25,rect.y+2,24,20),"×")) { palette.rows.RemoveAt(index); data.Persist(); GUIUtility.ExitGUI(); }
            int columns = Math.Max(1,(int)((rect.width-16)/28));
            for (int i = 0; i < row.icons.Count; i++)
            {
                int at = i; var r = new Rect(rect.x+4+(i%columns)*28,rect.y+27+(i/columns)*28,26,26);
                var old = GUI.color; if (!row.enabled) GUI.color = new Color(1,1,1,.4f);
                bool clicked = GUI.Button(r,new GUIContent("",row.icons[i]+" · 单击更换 / 右键移除"),GUIStyle.none);
                WorkspaceIcons.Draw(new Rect(r.x+3,r.y+3,20,20),row.icons[i],GUI.color);
                if (clicked) WorkspaceIconPicker.Open(icon=>{ WorkspaceIconCustomization.Replace(hierarchy,index,at,icon); rows=null; Repaint(); });
                GUI.color = old;
                if (Event.current.type == EventType.ContextClick && r.Contains(Event.current.mousePosition)) { row.icons.RemoveAt(i); data.Persist(); Event.current.Use(); GUIUtility.ExitGUI(); }
            }
            if (row.icons.Count == 0) GUI.Label(new Rect(rect.x+4,rect.y+28,rect.width-8,22),"点击 + 或拖入贴图",EditorStyles.centeredGreyMiniLabel);
            var ev = Event.current;
            if (rect.Contains(ev.mousePosition) && (ev.type == EventType.DragUpdated || ev.type == EventType.DragPerform))
            {
                var valid = DragAndDrop.objectReferences.OfType<Texture2D>().ToArray();
                DragAndDrop.visualMode = valid.Length > 0 ? DragAndDropVisualMode.Copy : DragAndDropVisualMode.Rejected;
                if (valid.Length > 0 && ev.type == EventType.DragPerform)
                {
                    DragAndDrop.AcceptDrag();
                    foreach (var image in valid) if (WorkspaceIconCustomization.AssetKey(image,out var key)) WorkspaceIconCustomization.Add(hierarchy,key,index);
                    rows=null;
                }
                ev.Use();
            }
        }
        internal static void Validate(WorkspacePaletteDefinition p)
        {
            if (p == null || p.colors == null || p.rows == null || p.rows.Any(r => r == null || r.icons == null) || p.colors.Count > 128 || p.rows.Count > 128 || p.rows.Sum(r => r.icons.Count) > 4096) throw new IOException("调色板格式或数量不符合要求。");
            if (float.IsNaN(p.saturation) || float.IsNaN(p.brightness) || float.IsInfinity(p.saturation) || float.IsInfinity(p.brightness) || p.saturation < 0 || p.brightness < 0 || p.saturation > 4 || p.brightness > 4 || p.colors.Any(c => new[] { c.r,c.g,c.b,c.a }.Any(v => float.IsNaN(v) || float.IsInfinity(v)))) throw new IOException("无效的颜色调整值。");
            p.schemaVersion = 1;
        }
        static void Export(WorkspacePaletteDefinition p)
        {
            var path = EditorUtility.SaveFilePanel("导出调色板", "", "VrcLibraryPalette", "json");
            if (!string.IsNullOrEmpty(path)) File.WriteAllText(path, JsonUtility.ToJson(p, true));
        }
        static void ExportPackage(WorkspacePaletteDefinition p)
        {
            var path = EditorUtility.SaveFilePanel("导出调色板及图标", "", "VrcLibraryPalette", "unitypackage"); if (string.IsNullOrEmpty(path)) return;
            var temp = "Assets/__VrcLibraryPaletteExport_" + Guid.NewGuid().ToString("N") + ".asset";
            var asset = CreateInstance<WorkspacePaletteAsset>(); asset.palette = JsonUtility.FromJson<WorkspacePaletteDefinition>(JsonUtility.ToJson(p));
            try
            {
                AssetDatabase.CreateAsset(asset, temp); AssetDatabase.SaveAssets();
                var icons = p.rows.SelectMany(r => r.icons).Where(s => s.Length == 32).Select(AssetDatabase.GUIDToAssetPath).Where(s => !string.IsNullOrEmpty(s));
                AssetDatabase.ExportPackage(icons.Append(temp).ToArray(), path, ExportPackageOptions.Default);
            }
            finally { if (AssetDatabase.LoadAssetAtPath<WorkspacePaletteAsset>(temp) == asset) AssetDatabase.DeleteAsset(temp); }
        }
    }

    internal sealed class WorkspaceIconPicker : EditorWindow
    {
        Action<string> choose;
        string query = "";
        string[] icons;
        Vector2 scroll;
        UnityEngine.Object selectedImage;
        string message;
        internal static void Open(Action<string> choose)
        {
            var w = CreateInstance<WorkspaceIconPicker>(); w.choose = choose;
            w.icons = WorkspaceIcons.Available.Union(WorkspaceAppearanceData.instance.Palette(false).rows.Concat(WorkspaceAppearanceData.instance.Palette(true).rows).SelectMany(r => r.icons)).Distinct().OrderBy(s => s, StringComparer.OrdinalIgnoreCase).ToArray();
            w.titleContent = new GUIContent("选择 / 自定义图标"); w.minSize = new Vector2(440,420); w.position = new Rect(w.position.position,new Vector2(520,580)); w.ShowUtility();
        }
        void OnGUI()
        {
            if (Event.current.type == EventType.KeyDown && Event.current.keyCode == KeyCode.Escape) { Close(); return; }
            GUI.SetNextControlName("icon-search"); query = EditorGUILayout.TextField("搜索内置图标", query);
            GUILayout.Label("自定义图片",EditorStyles.boldLabel);
            selectedImage = EditorGUILayout.ObjectField("工程贴图 / Sprite",selectedImage,typeof(UnityEngine.Object),false);
            using (new EditorGUILayout.HorizontalScope())
            {
                using (new EditorGUI.DisabledScope(!WorkspaceIconCustomization.AssetKey(selectedImage,out _)))
                    if (GUILayout.Button("使用所选图片")) { WorkspaceIconCustomization.AssetKey(selectedImage,out var key); Choose(key); return; }
                if (GUILayout.Button("导入独立 PNG / JPG…"))
                {
                    var path = EditorUtility.OpenFilePanelWithFilters("导入自定义图标","",new[] { "图片","png,jpg,jpeg" });
                    if (!string.IsNullOrEmpty(path))
                    { try { Choose(WorkspaceIconCustomization.ImportImage(path)); return; } catch (Exception error) { message=error.Message; } }
                }
            }
            var drop = GUILayoutUtility.GetRect(1,32,GUILayout.ExpandWidth(true));
            GUI.Box(drop,"也可将工程中的贴图或 Sprite 拖到这里",EditorStyles.helpBox);
            var ev = Event.current;
            if (drop.Contains(ev.mousePosition) && (ev.type==EventType.DragUpdated || ev.type==EventType.DragPerform))
            {
                var image = DragAndDrop.objectReferences.FirstOrDefault(o=>WorkspaceIconCustomization.AssetKey(o,out _));
                DragAndDrop.visualMode = image ? DragAndDropVisualMode.Copy : DragAndDropVisualMode.Rejected;
                if (image && ev.type==EventType.DragPerform) { DragAndDrop.AcceptDrag(); selectedImage=image; }
                ev.Use();
            }
            if (selectedImage && !WorkspaceIconCustomization.AssetKey(selectedImage,out _)) EditorGUILayout.HelpBox("请选择贴图或 Sprite。外部图片请用右侧导入按钮。",MessageType.Info);
            if (!string.IsNullOrEmpty(message)) EditorGUILayout.HelpBox(message,MessageType.Warning);
            GUILayout.Label("内置图标 · 单击选择",EditorStyles.boldLabel);
            var filtered = (icons ?? Array.Empty<string>()).Where(s => s.IndexOf(query, StringComparison.OrdinalIgnoreCase) >= 0).ToArray();
            scroll = EditorGUILayout.BeginScrollView(scroll); int columns = Math.Max(1, (int)((position.width - 24) / 32));
            int rows = (filtered.Length + columns - 1) / columns; var area = GUILayoutUtility.GetRect(1, rows * 32);
            int start = Math.Max(0, (int)(scroll.y / 32) - 2), end = Math.Min(rows, start + (int)(position.height / 32) + 5);
            for (int row = start; row < end; row++) for (int col = 0; col < columns; col++)
            {
                int at = row * columns + col; if (at >= filtered.Length) break;
                var rect = new Rect(area.x + col * 32, area.y + row * 32, 30, 30); var name = filtered[at];
                bool clicked = GUI.Button(rect,new GUIContent("",name),GUIStyle.none);
                WorkspaceIcons.Draw(new Rect(rect.x+5,rect.y+5,20,20),name,Color.white);
                if (clicked) { Choose(name); GUIUtility.ExitGUI(); }
            }
            EditorGUILayout.EndScrollView(); GUILayout.Label(filtered.Length + " 个图标 · 右键行内图标可移除", EditorStyles.miniLabel);
        }
        void Choose(string key)
        {
            try { choose?.Invoke(key); Close(); }
            catch (ExitGUIException) { throw; }
            catch (Exception error) { message=error.Message; Repaint(); }
        }
    }

    [CustomEditor(typeof(WorkspacePaletteAsset))]
    internal sealed class WorkspacePaletteAssetEditor : UnityEditor.Editor
    {
        public override void OnInspectorGUI()
        {
            DrawDefaultInspector();
            if (GUILayout.Button("应用到文件夹调色板")) Apply(false);
            if (GUILayout.Button("应用到层级调色板")) Apply(true);
        }
        void Apply(bool hierarchy)
        {
            var palette = JsonUtility.FromJson<WorkspacePaletteDefinition>(JsonUtility.ToJson(((WorkspacePaletteAsset)target).palette)); WorkspacePaletteEditor.Validate(palette);
            var data = WorkspaceAppearanceData.instance; data.Changed("应用调色板"); if (hierarchy) data.hierarchyPalette = palette; else data.folderPalette = palette; data.Persist();
        }
    }
}
