<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC Asset Library</h1>

<p align="center">
  Turn the folders on your PC or NAS into a personal VRChat asset library.
  <br>Find outfits and hairstyles that fit your avatar, browse images from linked BOOTH listings, and keep a visual record of the assets behind each look.
  <br>When you’re ready to edit your avatar, import the assets you’ve picked into your Unity project from the Windows app.
  <br><sub>Maintained by <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="#quick-start"><strong>Quick start</strong></a> ·
  <a href="GUIDE.md">User guide (Chinese)</a> ·
  <a href="native/static/docs/robot-integrations.md">Bot integrations (Chinese)</a> ·
  <a href="#responsible-use-and-disclaimer">Responsible use and disclaimer</a> ·
  <a href="https://github.com/hazyshore/vrc-library/releases">Releases</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="Current version" height="20"></a>&nbsp;
  <a href="#windows-x64"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#fnos"><img src="docs/readme/badge-fnos.png" alt="fnOS x86-64" width="91" height="20"></a>&nbsp;
  <a href="#docker"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord server" height="20"></a>&nbsp;
  <a href="#qq-group"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ Group 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="VRC Asset Library for Windows showing an avatar category tree and a grid of asset covers">
  <br>
  <sub>Windows desktop app shown in Simplified Chinese.</sub>
</p>

## What you can do

- **Organize avatars, outfits, and textures.** Browse covers and filter by compatible avatar, category, tag, or shop. Preview images, bundled artwork, TXT, and PDF. Change display names, move files, or restore items from the recycle bin.
- **Match BOOTH products.** Link an item to get its cover art and description. Connect your own BOOTH account to cross-check purchases and gifts.
- **Work with Unity projects.** The Windows app lists VCC and ALCOM projects, manages VPM packages, backs up projects, and imports assets. Optional AI editing tools are available.
- **Connect your workflow.** Import a VTube Studio model or assets from Baidu Netdisk, and use the HTTP API with QQ, Discord, Telegram, or a custom bot.

## Quick start

Download the Windows desktop app, fnOS FPK or Docker image from [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest), or [build from source](#build-from-source). The app checks for updates after sign-in. You can also check from Settings → About.

### Windows x64

Extract the whole desktop ZIP and run `vrc-library-desktop.exe`. Choose a local asset folder or connect to an existing library server.

### fnOS

Install the x86-64 FPK through the fnOS App Center. Grant access to the folder you want to index, then open the app. [fnOS installation guide (Chinese)](GUIDE.md#安装)

### Docker

On a Linux x86-64 host, pull `hazyshore/vrc-library` from Docker Hub or import the image archive from GitHub Releases. The default port is `18891`. [Docker Hub image](https://hub.docker.com/r/hazyshore/vrc-library) · [Installation and updates](website/install/docker.md)

## Build from source

Install Go 1.24.6, Python 3, and Pillow. The fnOS build also uses Node.js and Edge or Chrome for frontend tests by default. In PowerShell, set `-GoRoot` to your Go installation.

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

The desktop build goes to `build/desktop/` and the FPK goes to `dist/`. [Full build instructions (Chinese)](GUIDE.md#构建)

## More documentation (Chinese)

[BOOTH browser](docs/store-browser.md) · [Baidu Netdisk](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [Bot HTTP API](native/static/docs/bot-api.md) · [Changelog](CHANGELOG.md)

## QQ Group

Search for group `1102570050` in QQ to get help with setup, share tips, or report issues.

## Support on Afdian

<a href="https://afdian.com/a/hazyshore"><img src="native/static/docs/afdian-support.png" width="276" height="96" alt="Support hazyshore on Afdian"></a>

If VRC Library has been useful to you, you can support its development and maintenance on Afdian.

## Responsible use and disclaimer

Share only what the creator's terms permit, and only with people authorized to receive it. This applies to member downloads, download codes, bot attachments and previews, including in private groups. For browsing, disable original-file downloads. For bot lookups, prefer the creator's official product page.

To the extent permitted by applicable law, the project's authors, maintainers and contributors are not liable merely for providing the software when third parties independently upload or share assets. Self-hosted instances and bots are managed by their operators.

[Full notice and rights-reporting guidance (Chinese)](native/static/docs/usage-notice.md)

## License

Project-owned code is under the [MIT License](LICENSE). See the [third-party notices](THIRD-PARTY-NOTICES.md) for the licenses and attributions of bundled components.
