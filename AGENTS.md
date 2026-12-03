# Repository Guidelines

## Project Structure

- `native/` is the Go server. It embeds `native/static/`, including the browser UI, JavaScript modules, styles, and rendering assets.
- `desktop/` is a separate Go module for the Windows Wails client. Its Unity editor integration lives in `desktop/unity-plugin/`.
- `fnos/` and `scripts/build_fpk.py` define the fnOS package. `Dockerfile` and `compose.yaml` build and run the container. `website/` contains the VitePress site, and `docs/` holds project guides.

## Build, Test, and Development

Run these from the repository root with Go 1.24.6. The PowerShell scripts accept `-GoRoot` to select your Go installation.

- `.\build.ps1` runs server tests and vet, builds the Windows preview, runs browser regressions, then builds Linux amd64 and packages the FPK. Packaging needs Python and Pillow.
- `.\build-desktop.ps1` builds the Windows client and its local server. Add `-OutputDir build/my-preview` for an isolated output directory.
- `docker compose up --build` builds and starts a local library on port 18891. Use a disposable library and data directory for testing.
- `npm ci --prefix website` installs site dependencies. Use `npm run dev --prefix website` to preview and `npm run build --prefix website` to build the site.

### 飞牛测试包与正式发布

- 日常在 NAS 上试改动时，默认构建 `vrc-library-test`。运行 `.\build.ps1 -FpkTest -FpkVersion <测试包版本>`，升级时从上一次安装的测试包版本递增。测试版默认端口为 HTTP `18901`、HTTPS `18902`，使用独立的应用数据和测试素材目录。
- 正式发布使用 `vrc-library`，默认端口为 HTTP `18891`、HTTPS `18892`。只有准备正式发版时才更新根目录 `VERSION`，按正式发布流程构建和更新 `release-feed.json`。
- 构建示例和安装说明见 [飞牛日常测试包](GUIDE.md#飞牛日常测试包)。

## Coding Style

Use `gofmt` for Go and keep Go filenames in `snake_case`. Match the surrounding browser JavaScript, including two-space indentation and `camelCase` names. Preserve existing line endings, especially LF in `fnos/` shell scripts. For generated browser assets, update their source and rerun the documented build.

## Testing

Keep Go tests in adjacent `*_test.go` files with `Test...` functions. Run `go -C native test ./...` for server changes and `go -C desktop test -tags production .` for desktop changes. Browser regressions live in `tests/ui/`. Run `node tests/ui/run.mjs build/vrc-library-preview.exe` with Edge or Chrome installed. Use the existing fixtures or disposable data.

## Commits and Pull Requests

Keep commits focused and use short, action-oriented subjects, following the history’s Chinese style, for example `让预制件预览图铺满封面卡片`. In pull requests, describe the change and list the checks you ran. Link a related issue when available and attach screenshots for visible changes. Keep `build/`, `dist/`, credentials, and private model files out of commits.
