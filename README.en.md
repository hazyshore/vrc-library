<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC Asset Library</h1>

<p align="center">
  Host your VRChat asset folders on your own NAS with fnOS or Docker.
  <br>Browse covers, check avatar compatibility, and favorite outfits on your phone. Connect the Windows app to the same library to import your picks into Unity.
  <br>You can also start with a local folder on your PC.
  <br><sub>Maintained by <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>Download the app</strong></a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#outfit-boards">Outfit boards</a> ·
  <a href="#unity-plugin-and-ai-avatar-editing">Unity plugin and AI avatar editing</a> ·
  <a href="GUIDE.md">User guide (Chinese)</a> ·
  <a href="native/static/docs/robot-integrations.md">Bot integrations (Chinese)</a> ·
  <a href="#responsible-use-and-disclaimer">Responsible use and disclaimer</a>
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

<a name="what-you-can-do"></a>

## From picking assets to sharing a look

**One collection across devices, with access by account.** Favorite outfits in your phone’s browser and pick up the same list on your PC. Give a guest access to previews and product links, or grant a member download, upload, and organization permissions separately.

**See why an outfit shows up for Airi.** Filter by avatar and open a card to see whether the match came from BOOTH product details, the asset name, or files inside the archive. Enable shared-body matches to see separately labeled outfits made for avatars with the same base body. Check the creator’s notes when deciding what to try.

**Work from a reference photo.** With an AI provider configured, the reference search (照图找件) breaks a look into parts such as bangs, back hair, and ponytails, then finds similar candidates in your library and on BOOTH. If it’s the low twintails you like, pick just that part for your parts list.

**Find out what the second download adds.** Compare folders and file differences in the duplicate review. Two downloads of the same BOOTH outfit can contain different avatar editions. Preview a suggested merge before combining the folders. Connect your BOOTH account to check purchases and gifts against your collection.

**Keep track of what went into the Unity project.** The Windows app manages VCC and ALCOM projects, VPM packages, and project backups. Import your picks into the current project, then use its asset list to check sources, copy credits, or send the list to an outfit board for the finished photo.

**Connect your workflow.** Import a VTube Studio model or assets from Baidu Netdisk, and use the HTTP API with QQ, Discord, Telegram, or a custom bot.

## Unity plugin and AI avatar editing

In the Windows app, open Unity Projects → Manage (Unity 工程 → 管理) and install or update **VRC 素材库工具** (`com.hazyshore.vrclib`) for the target project. After Unity compiles, look for the **VRC 素材库** editor menu. From an asset card, choose **导入到当前工程**, select the `.unitypackage` files you need, and review the import list in Unity.

| Built-in tool | What it does |
| --- | --- |
| Performance check | Inspect triangle counts, material slots, and texture memory. Select the relevant object to investigate its cost. |
| Refresh avatar report | Update the desktop report with meshes, materials, textures, expression parameters, and PhysBones from the current avatar. |
| Project cleanup | Trace scene dependencies and mark potentially unused assets in the Project window. Protect folders, review batches before removal, and restore from backup. |
| T-pose repair | Select the model and check the scope before restoring its bone pose. |
| Merge matching PhysBones | Preview matching components on clothing, hair, or an avatar and generate an optimization configuration for your selection. Requires the VRChat Avatars SDK and Avatar Optimizer. |
| PhysBone wind (PhysBone 风场) | Adjust the wind direction, strength, and gusts in Unity Play mode to pose hair and skirts for a photo. With the VRChat Avatars SDK and Modular Avatar, you can also upload the wind source with your avatar and control it from the in-game expression menu. |
| Local MMD player (MMD 本地播放器) | Preview a dance VMD or AnimationClip on a Humanoid avatar with an optional camera VMD and audio track. Scrub or loop the motion to pick a pose, or enter Play mode to check hair and skirt physics. |
| Plugin localization | Enable Simplified Chinese for installed copies of EreMorph, MochiFitter, Fuwa Shadow Shader, AvaPo!, and Mesh Separator, or restore their original language. |
| Animator information | See animation clips, Blend Trees, parameter types, and mixed Write Defaults warnings in the native Animator graph. |
| Workspace tools | Color, label with icons, and bookmark Project folders and Hierarchy objects. Use hierarchy guides and the scene selector to navigate. |

<details>
<summary>Where do other plugins come from?</summary>

The library plugin list in the desktop app shows avatar or world plugins from your own collection, filtered by project type. Search it to import a plugin. The recommendations list offers third-party VPM packages to install as needed.

- For avatars, **Modular Avatar** assembles outfits and menus, **lilToon** shades materials, **Avatar Optimizer** optimizes meshes, **Gesture Manager** previews gestures and expressions, and **VRCFury** builds toggles and animations.
- For worlds, **AudioLink** drives materials and effects from music, and **VRWorld Toolkit** checks scene settings and assists with builds.

</details>

**Edit with AI.** Open **AI 改模**, select the project, and enter your provider’s API key under **AI 设置**. Use **报错检查** to investigate Unity compilation errors and review each suggested script edit before applying it. For scene edits, open **让 AI 动手** and use the prompt to install or update the **AI tools (AI 工具)**. Open the target project in Unity and let it finish compiling.

For example, import a hair accessory, then ask: “Attach the accessory I just imported to my avatar’s head and add a toggle for it.” In **捏脸工作台**, you can use a reference image to adjust the avatar’s existing blend shapes. Check the result in Unity and save the scene. When you ask for error analysis, the relevant logs and scripts are sent to your selected AI provider.

[Unity project and avatar editing guide (Chinese)](docs/unity-workflows.md)

## Outfit boards

An outfit board answers “Which assets did you use?” right on your avatar photo. Open the board editor (搭配图) from the sidebar and drag in a photo. Find clothing, hair, and accessories by name, BOOTH URL, or item number. Arrange the asset cards around the photo and drag each connector to the part it labels.

<p align="center">
  <a href="docs/readme/outfit-board-polaroid.png"><img src="docs/readme/outfit-board-polaroid.png" width="950" alt="A board with instant-photo-style product covers arranged around an avatar photo"></a>
</p>

Choose a style such as instant photos and export a PNG. Use **复制清单** to copy the labeled asset list with BOOTH links into your post. To edit the board later, select **附加底图和编辑数据** before exporting. Reopen that PNG with **导入搭配图** to change the photo or rearrange the cards.

<details>
<summary>See how to pick assets and place labels</summary>

Choosing assets from the library, with selected cards on both sides of the photo

<p align="center">
  <a href="docs/readme/outfit-board-picker.png"><img src="docs/readme/outfit-board-picker.png" width="950" alt="Choosing assets from the library, with selected cards on both sides of the photo"></a>
</p>

Connectors point to the hair accessory, umbrella, and other items in the photo

<p align="center">
  <a href="docs/readme/outfit-board-callouts.png"><img src="docs/readme/outfit-board-callouts.png" width="950" alt="Connectors point to the hair accessory, umbrella, and other items in the photo"></a>
</p>

</details>

## Quick start

For a first look, select one of your existing asset folders. Once the scan finishes, filter by an avatar you use and open a familiar outfit to inspect its cover, compatibility clues, and BOOTH source.

Download the Windows desktop app, fnOS FPK or Docker image from [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest), or [build from source](#build-from-source). The app checks for updates after sign-in. You can also check from Settings → About.

### Windows x64

Extract the whole desktop ZIP and run `vrc-library-desktop.exe`. Choose a local asset folder or connect to an existing library server.

### fnOS

Install the x86-64 FPK through the fnOS App Center. Grant access to the folder you want to index, then open the app. [fnOS installation guide (Chinese)](GUIDE.md#安装)

### Docker

On a Linux x86-64 host, pull `hazyshore/vrc-library` from Docker Hub or import the image archive from GitHub Releases. The default port is `18891`. [Docker Hub image](https://hub.docker.com/r/hazyshore/vrc-library) · [Installation and updates](website/install/docker.md)

## Build from source

**Host and maintain your own instance.** The repository includes the server, Windows client, Unity plugin, and build scripts. The project’s own code is [MIT licensed](LICENSE), so you can modify, build, and deploy it yourself.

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
