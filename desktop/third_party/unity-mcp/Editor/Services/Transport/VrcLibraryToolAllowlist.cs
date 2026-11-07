using System.Collections.Generic;

namespace MCPForUnity.Editor.Services.Transport
{
    // VRC 素材库加的白名单：和 desktop/aifix_tools.go 开放给 AI 的工具保持一致。
    // 桌面版负责分级确认，这里保证 execute_code 这类工具无论谁连上来都不执行。
    // 工具版本 0.148.25（vrc_avatar 加 menu / animator / physbones / add_toggle / set_wd）：改了这一行，桌面版就会提示工程里的 AI 工具要更新。
    internal static class VrcLibraryToolAllowlist
    {
        static readonly HashSet<string> Tools = new HashSet<string>
        {
            "read_console", "find_gameobjects", "manage_scene", "manage_gameobject", "manage_components", "manage_material",
            "manage_asset", "manage_prefabs", "refresh_unity", "run_tests", "get_test_job", "execute_menu_item", "manage_packages", "manage_build", "vrc_face", "vrc_avatar"
        };
        internal static bool Allows(string tool) => Tools.Contains(tool);
    }
}
