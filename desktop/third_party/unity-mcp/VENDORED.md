# MCP for Unity（改过的副本）

来源：https://github.com/CoplayDev/unity-mcp ，版本 10.3.1-beta.7，MIT 许可（见 LICENSE）。
只用它的 Unity 端（C#），不用 Python 服务；桌面版直接连它的本机 TCP 桥。

改动：

1. `EditorConfigurationCache`：固定走 TCP 桥，不走 HTTP。
2. `TelemetryHelper.IsEnabled`：恒为 false，不上报遥测。
3. 去掉 `SetupWindowService`、`StartupConfigRewrite`、`StdIoVersionMigration`、`LegacyServerSrcMigration` 的 `[InitializeOnLoad]`：不弹向导、不改其它 AI 客户端的配置。
4. 新增 `VrcLibraryToolAllowlist`，`TransportCommandDispatcher` 只执行名单里的工具。名单要和 `desktop/aifix_tools.go` 一致。
