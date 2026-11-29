using System;
using System.IO;
using System.Reflection;
using UnityEditor;
using UnityEngine;

namespace Hazyshore.VrcLibrary.Editor
{
    // 只在 scripts/test_import_bridge.py 创建的空白工程中运行。
    internal static class PackageImportBridgeProbe
    {
        static int checks;
        static readonly Type Bridge = typeof(PackageImportBridge);
        static FieldInfo Field(string name) => Bridge.GetField(name, BindingFlags.Static | BindingFlags.NonPublic);
        static void Active(double age) { Field("active").SetValue(null,"cached-hash"); Field("activeSince").SetValue(null,EditorApplication.timeSinceStartup-age); }
        static string ActiveName => (string)Field("active").GetValue(null);
        static void Check(bool value,string text) { if(!value) throw new Exception(text);checks++;Debug.Log("IMPORT_CHECK " + text); }

        public static void Run()
        {
            string root=Path.GetFullPath(Path.Combine(Application.dataPath,".."));
            if(!File.Exists(Path.Combine(root,"import-bridge-disposable.fixture"))) throw new Exception("Only disposable fixtures are allowed");
            try
            {
                SessionState.EraseString("VrcLibrary.PendingPackageImports");
                Active(0);PackageImportBridge.Check();Check(ActiveName.Length!=0,"刚提交的导入不能提前解除状态");
                Active(4);PackageImportBridge.Check();Check(ActiveName.Length==0,"没有结束回调、窗口已关闭时恢复");
                var type=typeof(EditorWindow).Assembly.GetType("UnityEditor.PackageImport",true);
                var window=(EditorWindow)ScriptableObject.CreateInstance(type);
                try { Active(20);PackageImportBridge.Check();Check(ActiveName.Length!=0,"仍存在的导入窗口必须保护"); }
                finally { UnityEngine.Object.DestroyImmediate(window); } // batchmode 中没有原生窗口容器，直接模拟窗口销毁
                Active(4);PackageImportBridge.Check();Check(ActiveName.Length==0,"关闭导入窗口后可继续");
                Active(4);
                var dir=Path.Combine(root,"Library","VrcLibrary","imports");Directory.CreateDirectory(dir);
                var request=Path.Combine(dir,"import-probe.request");
                File.WriteAllText(request,JsonUtility.ToJson(new Payload{project=root,packagePath=Path.Combine(root,"missing.unitypackage"),expires=DateTimeOffset.UtcNow.ToUnixTimeMilliseconds()+60000}));
                PackageImportBridge.Check();
                Check(File.Exists(request+".reply")&&!File.Exists(request),"旧状态解除后能认领下一次请求");
                Check(File.ReadAllText(request+".reply").Contains("不存在"),"认领后仍校验包路径，不导入无效文件");
                File.WriteAllText(Path.Combine(root,"import-result.json"),"{\"checks\":"+checks+"}");
                EditorApplication.Exit(0);
            }
            catch(Exception e) { Debug.LogException(e);EditorApplication.Exit(1); }
        }
        [Serializable] sealed class Payload { public string project,packagePath;public long expires; }
    }
}
