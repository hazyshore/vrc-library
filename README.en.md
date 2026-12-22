<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC Asset Library</h1>

<p align="center">
  Keep your VRChat assets in their original folders and browse them in one library. On Windows, check covers, avatar compatibility and product sources, then import the packages you choose into Unity.
  <br><a href="#multi-store"><strong>Five stores in 1.0.8 Preview 1</strong></a> · BOOTH, Gumroad, Payhip, Jinxxy, itch.io
  <br>Host the library on a NAS with fnOS or Docker, or share a local Windows library. Connect from a phone or desktop browser, the Windows app, or the Mac preview.
  <br>The maintainer’s everyday library holds <strong>15,408 VRChat assets totaling 3.2 TB</strong>. <a href="#nas-indexing">See NAS indexing times</a>
  <br><sub>Maintained by <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <strong>English</strong> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>Download stable 1.0.7</strong></a> ·
  <a href="#preview-108"><strong>Try 1.0.8 Preview 1</strong></a> ·
  <a href="#release-107">What’s new in 1.0.7</a> ·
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
  <a href="#preview-108"><img src="https://img.shields.io/badge/macOS-Apple%20Silicon-333333?logo=apple&amp;logoColor=white" alt="macOS · Apple Silicon · Preview" height="20"></a>&nbsp;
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

<a id="preview-108"></a>

## What’s new in 1.0.8 Preview 1

Create a local library on an Apple Silicon Mac or connect to an existing server. Uploads now check file contents for duplicates, and you can add files to an existing asset. Settings → Storage shows how much space assets, offline product details and caches use.

In BOOTH purchases and freebies, open Daily Picks (每日鸡蛋) to download free files directly into the library. Find parts from a reference can search a selected area of an image with BOOTH Lens. Configure your own API key to use it.

| Preview download | How to get started |
| --- | --- |
| [Windows x64](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-desktop_1.0.8-preview.1_windows-x64.zip) | Extract the entire ZIP and run `Start-Preview.cmd`. Use Windows for Unity project management, package imports and AI-assisted avatar editing. |
| [macOS · Apple Silicon](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-macos-arm64-1.0.8-preview.1.zip) | Requires macOS 13 or later. Unzip and open `VRC 素材库.app`. The app has an ad hoc signature and has not been notarized by Apple, so macOS may block it. |
| [fnOS x86-64 · 0.1.30](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-test_0.1.30_x86.fpk) | Signed with an fnOS developer certificate. Install or upgrade `vrc-library-test` via App Center → Manual Install. Includes a store proxy and node latency tests. |

> The preview keeps separate settings. Organizing files and writing metadata still affect the selected folders, so test with copies. Both fnOS editions use HTTP `18891` and HTTPS `18892` by default. Stop the stable app before starting the preview on the same NAS.

[Release notes and downloads](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [Checksums](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/SHA256SUMS.txt) · [Browser extension 0.1.5](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-browser_0.1.5.zip) · [Store browser service](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-store-browser_1.0.8-preview.1.zip)

<a id="multi-store"></a>

## Manage assets from five stores

> **All five stores are available in 1.0.8 Preview 1 and on `main`.** When you connect to a server, its version determines which stores you can browse. Stable 1.0.7 lets you browse BOOTH and save product links and names from other stores.

Paste a product URL into **素材商店** (Asset Store) to check for a local copy. If you already have the ZIP, open its details and choose **关联商品** (Link product). Each asset links to one product at a time. Changing the link keeps your local files.

| Store | Finding products | Getting files into the library |
| --- | --- | --- |
| BOOTH | Search by keyword and filter by avatar, category or price. | Check purchases, gifts and free downloads. Download missing or updated files. |
| Gumroad | Search by keyword or paste a link. | Use the extension to read your purchases and import selected downloads. Scheduled server sync requires a separate browser component. |
| Payhip | Filter the current catalog or paste a link. | Read purchases by shop or import saved purchase pages. Download files from Payhip and upload them to the library. |
| Jinxxy | Filter the current catalog or paste a link. | Mark products as owned or import links. Download from your inventory and upload the files. |
| itch.io | Search by keyword or paste a link. | Use a personal API key to sync purchases, check for file updates and download selected versions. |

**Offline access.** BOOTH keeps its TXT notes and product images. For the other four stores, the library saves Markdown descriptions, original images and animated GIFs alongside the asset by default. Videos remain links.

The [Chrome and Edge extension](extensions/vrc-library-browser/README.md) uses your existing browser sessions to check listings against your library, import files and help fill in missing product details. [Store setup and sync options (Chinese)](docs/multi-store.md)

**If Payhip returns HTTP 202 or 403**, save the product page in a browser that can open it. Open the linked asset and choose Import Webpage (导入网页). You can import HTML or MHTML, or enter a description and choose a cover manually. For a saved catalog, choose Asset Store → Payhip → 导入目录网页.

<a name="what-you-can-do"></a>

<a name="from-picking-assets-to-sharing-a-look"></a>

## When is VRC Asset Library a good fit?

| What I want to do | How it works in v1.0.7 |
| --- | --- |
| Can I use it on one Windows PC? | Unzip the desktop app, choose **本地素材库** (Local library), and select your existing asset folder. The first scan uses the files in place. Open an asset to check its product page and choose the packages to import into Unity. |
| Can I pick outfits on my phone and use them on my PC? | Open the library address in your phone browser and enter the same address under Connect to Server in the Windows app. Sign in with the same account to favorite outfits on your phone and import them into Unity on your PC. Guest and member permissions can be set separately. |
| Can I download my BOOTH purchases directly into the library? | Yes. Connect your account in **BOOTH 已购与免费鸡蛋** to read your purchases, gifts, and free download history. Review and link files you already have, or download missing files individually or in bulk to a category you choose. Then select the packages in the Windows app to import them into your current Unity project. [From a BOOTH purchase to a Unity project](#booth-to-unity) |
| Which copy of an outfit should I keep? | Compare the folders and files. If one archive has the Airi edition and another adds Manuka, preview the merge before combining them. |
| Why is this outfit listed for Airi? | Each card shows whether the evidence came from BOOTH, the asset name, or a file in the archive. Shared-body matches have a separate label. You can also review batch BOOTH search results before linking a product. |
| How do I credit the assets in a finished look? | Manage VCC or ALCOM projects, VPM packages, and backups on Windows. Copy credits from the project’s asset list, or send it to an outfit board to label your photo with covers and BOOTH links. |

**Connect your workflow.** Import a VTube Studio model or assets from Baidu Netdisk, and use the HTTP API with QQ, Discord, Telegram, or a custom bot.

<a id="nas-indexing"></a>

### NAS indexing times

The maintainer runs this library on an fnOS NAS with an AMD Ryzen 5 5600GT and 16 GB of RAM. Both timings come from the server’s directory indexing log.

- **December 4, 2026 (test build `0.1.7`)** — On its first scan of the authorized asset directory, the server read 8,658 folders in **5.1 seconds**, with no folder index entries reused.
- **December 7, 2026 (test build `0.1.9`)** — The library held 15,408 assets totaling 3.2 TB. An update reread 8 folders, added 2 index entries and removed 2 in **1.4 seconds**.

<a id="release-107"></a>

### What’s new in 1.0.7

- **Migrate an existing library.** Preview backups from VRCAL, MioVRCA, ItemManager, or AvatarVault, then select the assets and BOOTH links to import. Existing files are reused, and only new files are copied.
- **Download inbox and multiple folders.** A Windows local library can index folders across drives. The inbox watches browser and Baidu Netdisk download folders and recognizes asset packages, product folders, and Unity projects.
- **Unity tools.** Install Avatar testing and publishing tools in compatible projects from the Windows app. The local MMD player has playback speeds. PhysBone wind, Hierarchy activation controls, and T-pose restoration have also been updated.
- **Organization and settings.** Settings are grouped by task. The first-run guide opens library migration directly, migration backups can be exported by category, and outfit boards can recover high-resolution covers from BOOTH links.

[Download the current stable release](https://github.com/hazyshore/vrc-library/releases/latest) · [1.0.8 Preview 1](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [Full changelog (Chinese)](CHANGELOG.md) · [Replay the BOOTH matching samples (Chinese guide)](docs/booth-match-samples.md)

## What’s in the sidebar?

The seven shortcuts sit above the folder tree, in the order shown below. With permission to organize assets, select a folder and click **+** to create a subfolder, or drag an asset into its destination.

| Shortcut | What you can do |
| --- | --- |
| Notices | Read pinned announcements from the admin, see what’s unread, and view remote notices configured from GitHub. |
| Browse | Explore the assets you already have by tag or shop. The avatar inventory shows the categories and number of assets available for each avatar. |
| Find a source | Start with the cover of a local archive. Use a configured AI search provider or the Google image recognition API to find product pages, compare the images side by side, and confirm the source. You can also enter a link or mark an asset as having no public source. |
| Find parts from a reference | Pick out bangs, a ponytail, or a top from a reference image. AI searches your library and BOOTH for candidates for each part. Save your picks to a parts list, or configure BOOTH Lens and crop the image to search for a specific outfit or hairstyle. |
| Outfit boards | Place product cards beside your avatar photo and draw lines to the clothes, accessories, and props they identify. Export a PNG with product details and optionally embed the original photo and editing data for later changes. |
| BOOTH purchases and freebies | Review purchases, gifts, and free downloads. Link files already in your library and queue missing ones. You can also browse free products and inspect the variants and files available to download. |
| Asset Store (素材商店, BOOTH 商店 in 1.0.7) | [Switch between five stores](#multi-store) in the preview and check for local matches. BOOTH also shows new releases from followed shops, wishlist price drops and recent views. Requires the 商品来源与 BOOTH permission. |

<a name="sidebar-screenshots"></a>

<p align="center">
  <a href="docs/readme/booth-store.png"><img src="docs/readme/booth-store.png" width="950" alt="Switch between five stores at the top. BOOTH cards show library matches, purchases and gifts."></a>
  <br><sub>Switch between five stores at the top. BOOTH cards show library matches, purchases and gifts.</sub>
</p>

<details>
<summary>Show Daily Picks and one-click downloads</summary>

<p align="center">
  <a href="docs/readme/booth-free-items.png"><img src="docs/readme/booth-free-items.png" width="950" alt="Choose a date and browse free items, listings with free variants or popular picks. Select a category and add a free file to your library in one click."></a>
  <br><sub>Choose a date and browse free items, listings with free variants or popular picks. Select a category and add a free file to your library in one click.</sub>
</p>

</details>

<details>
<summary>Show how Find parts from a reference identifies parts and compares matches</summary>

<p align="center">
  <a href="docs/readme/part-finder-overview.png"><img src="docs/readme/part-finder-overview.png" width="950" alt="Colored lines connect the bangs, ponytails and hair accessories in the reference to matching assets on either side."></a>
  <br><sub>Colored lines connect the bangs, ponytails and hair accessories in the reference to matching assets on either side.</sub>
</p>

<p align="center">
  <a href="docs/readme/part-finder-outfits.png"><img src="docs/readme/part-finder-outfits.png" width="950" alt="Scroll down to compare outfits and bottoms found by BOOTH Lens. The green labels mark assets already in your library. Click + to add a match to your parts list."></a>
  <br><sub>Scroll down to compare outfits and bottoms found by BOOTH Lens. The green labels mark assets already in your library. Click + to add a match to your parts list.</sub>
</p>

</details>

<details>
<summary>Show the three library views: tags, shops, and avatar inventory</summary>

<p align="center">
  <a href="docs/readme/browse-tags.png"><img src="docs/readme/browse-tags.png" width="950" alt="Seasonal tags such as Christmas and winter appear alongside popular clothing tags. Each card shows the local asset count."></a>
  <br><sub>Seasonal tags such as Christmas and winter appear alongside popular clothing tags. Each card shows the local asset count.</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-shops.png"><img src="docs/readme/browse-shops.png" width="950" alt="Each shop lists its asset count in your library, tags, and sample covers."></a>
  <br><sub>Each shop lists its asset count in your library, tags, and sample covers.</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-avatars.png"><img src="docs/readme/browse-avatars.png" width="950" alt="Read across an avatar’s row to see how many outfits, hairstyles, and accessories you have for it."></a>
  <br><sub>Read across an avatar’s row to see how many outfits, hairstyles, and accessories you have for it.</sub>
</p>

</details>

<a name="booth-to-unity"></a>

## From a BOOTH purchase to a Unity project

1. **Check what you already have.** Suppose an outfit comes in editions for Airi and Manuka. Open **BOOTH 已购与免费鸡蛋**, connect your BOOTH account, and load your list. Review the files for that product and link any local copies. Download one missing file, or queue the missing files in bulk. Confirm the destination category to save them directly into the library. This requires upload permission.

2. **Choose the project and packages.** In the Windows app, open the outfit and choose **导入到当前工程**. Keep the current project or select another VCC or ALCOM project. The picker lists readable `.unitypackage` files with their source archives and sizes, and marks material packages and packages to import first. For Airi, select her edition and any shared materials it needs. You can back up the project before importing.

3. **Review dependencies and finish in Unity.** The app prepares the selected files and lists recognized dependencies and files already in the project. You can approve installation of individual missing plugins when available, and review SDK hints in project management. Confirm the import dialogs in Unity in order. The project’s management panel keeps the import history.

<p align="center">
  <a href="docs/readme/booth-purchases.png"><img src="docs/readme/booth-purchases.png" width="950" alt="Purchases are grouped by product. The Airi and Manuka editions of an outfit and its shared materials each have their own download button."></a>
  <br><sub>Purchases are grouped by product. The Airi and Manuka editions of an outfit and its shared materials each have their own download button.</sub>
</p>

[BOOTH purchase guide (Chinese)](GUIDE.md#浏览商店核对已购)

## Unity plugin and AI avatar editing

In the Windows app, open Unity Projects → Manage (Unity 工程 → 管理) and install or update **VRC 素材库工具** (`com.hazyshore.vrclib`) for the target project. After Unity compiles, look for the **VRC 素材库** editor menu. From an asset card, choose **导入到当前工程**, select the `.unitypackage` files you need, and review the import list in Unity.

| Built-in tool | What it does |
| --- | --- |
| Avatar testing and publishing (Avatar 测试与上传) | Select an avatar in the scene and build it for local testing on Windows, or open the VRChat SDK Builder to review and confirm publishing. One-click installation requires Unity 2022.3 or later and a stable VRChat Avatars SDK release from 3.10.6 through 3.10.x. [Plugin guide in Chinese](desktop/unity-plugin/com.hazyshore.avatar-builder/README.md) |
| Performance check | Inspect triangle counts, material slots, and texture memory. Select the relevant object to investigate its cost. |
| Refresh avatar report | Update the desktop report with meshes, materials, textures, expression parameters, and PhysBones from the current avatar. |
| Project cleanup | Trace scene dependencies and mark potentially unused assets in the Project window. Protect folders, review batches before removal, and restore from backup. |
| T-pose repair | Restore the body bones to the imported T-pose or A-pose, or use the pose of a reference model. |
| Merge matching PhysBones | Preview matching components on clothing, hair, or an avatar and generate an optimization configuration for your selection. Requires the VRChat Avatars SDK and Avatar Optimizer. |
| PhysBone wind (PhysBone 风场) (Preview) | Adjust the wind direction, strength, and gusts in Unity Play mode to pose hair and skirts for a photo. With the VRChat Avatars SDK and Modular Avatar, you can also upload the wind source with your avatar and control it from the in-game expression menu. |
| Local MMD player (MMD 本地播放器) (Preview) | Play a dance VMD or AnimationClip on a Humanoid avatar with an optional camera VMD and audio track. Adjust their speed together, scrub or loop playback, and enter Play mode to check hair and skirt physics. |
| Plugin localization | Enable Simplified Chinese for installed copies of EreMorph, MochiFitter, Fuwa Shadow Shader, AvaPo!, and Mesh Separator, or restore their original language. |
| Animator information | See animation clips, Blend Trees, parameter types, and mixed Write Defaults warnings in the native Animator graph. |
| Workspace tools | Assign colors, icons, and bookmarks to Project folders and Hierarchy objects. Navigate with hierarchy guides and the scene selector, or toggle objects directly in the Hierarchy. |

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

For a first look, select one of your existing asset folders. Once the scan finishes, filter by an avatar you use and open a familiar outfit to inspect its cover, compatibility clues, and product source.

The instructions below cover stable 1.0.7. For macOS or all five stores, see [1.0.8 Preview 1](#preview-108). Update the preview manually.

Download the Windows desktop app, fnOS FPK or Docker image from [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest), or [build from source](#build-from-source). The app checks for updates after sign-in. You can also check from Settings → About.

### Windows x64

Extract the whole desktop ZIP and run `vrc-library-desktop.exe`. Choose a local asset folder or connect to an existing library server.

### fnOS

Install the x86-64 FPK through the fnOS App Center. Grant access to the folder you want to index, then open the app. [fnOS installation guide (Chinese)](GUIDE.md#安装)

### Docker

On a Linux x86-64 host, pull `hazyshore/vrc-library` from Docker Hub or import the image archive from GitHub Releases. The default port is `18891`. [Docker Hub image](https://hub.docker.com/r/hazyshore/vrc-library) · [Installation and updates](website/install/docker.md)

## Build from source

**Host and maintain your own instance.** The repository includes the server, Windows and macOS clients, Unity plugin, and build scripts. The project’s own code is [MIT licensed](LICENSE), so you can modify, build, and deploy it yourself.

Install Go 1.24.6, Python 3, and Pillow. The fnOS build also uses Node.js and Edge or Chrome for frontend tests by default. In PowerShell, set `-GoRoot` to your Go installation.

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

The desktop build goes to `build/desktop/` and the FPK goes to `dist/`. [Full build instructions (Chinese)](GUIDE.md#构建)

On an Apple Silicon Mac with Go and the Xcode command line tools, run `bash build-macos.sh`. The app and ZIP are written to `build/macos/`. [Mac build and test guide (Chinese)](docs/macos-desktop.md)

## More documentation (Chinese)

[Store integration](docs/multi-store.md) · [Browser extension](extensions/vrc-library-browser/README.md) · [BOOTH browser](docs/store-browser.md) · [Baidu Netdisk](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [Bot HTTP API](native/static/docs/bot-api.md) · [Changelog](CHANGELOG.md)

## Partners

Special thanks to [@sthsmall](https://github.com/sthsmall) for creating [BOOTH Lens](https://booth.catlee.fun/). Its API lets you break down an outfit and search by image in **Find parts from a reference**.

Thanks to 焦糖可可 for letting us use [BOOTH Daily](https://loliice.github.io/booth-daily/) in **每日鸡蛋**. Browse free items, listings with free variants, and popular picks, then add free files to your library in one click.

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
