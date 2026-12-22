<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 素材ライブラリ</h1>

<p align="center">
  複数のフォルダーにある VRChat 素材を、元の場所に置いたまま一つのライブラリで管理できます。Windows でプレビューや対応アバター、配布元を確認し、必要なパッケージを Unity に取り込めます。
  <br><a href="#multi-store"><strong>1.0.8 Preview 1 で使える 5 つのストア</strong></a> · BOOTH, Gumroad, Payhip, Jinxxy, itch.io
  <br>NAS では fnOS や Docker で運用でき、Windows のローカルライブラリも共有できます。スマホや PC のブラウザー、Windows 版、Mac プレビュー版から同じライブラリに接続できます。
  <br>メンテナーが日常的に使うライブラリには、<strong>15,408 件、合計 3.2 TB の VRChat 素材</strong>があります。 <a href="#nas-indexing">NAS での実測結果</a>
  <br><sub>メンテナー · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>日本語</strong> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>正式版 1.0.7 をダウンロード</strong></a> ·
  <a href="#preview-108"><strong>1.0.8 Preview 1 を試す</strong></a> ·
  <a href="#release-107">1.0.7 の変更点</a> ·
  <a href="#クイックスタート">クイックスタート</a> ·
  <a href="#コーデ紹介画像">コーデ紹介画像</a> ·
  <a href="#unity-プラグインと-ai-改変">Unity プラグインと AI 改変</a> ·
  <a href="GUIDE.md">使い方（中国語）</a> ·
  <a href="native/static/docs/robot-integrations.md">ボット連携（中国語）</a> ·
  <a href="#利用上の注意と免責事項">利用上の注意と免責事項</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="現在のバージョン" height="20"></a>&nbsp;
  <a href="#windows-x64"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#preview-108"><img src="https://img.shields.io/badge/macOS-Apple%20Silicon-333333?logo=apple&amp;logoColor=white" alt="macOS · Apple Silicon · Preview" height="20"></a>&nbsp;
  <a href="#fnos"><img src="docs/readme/badge-fnos.png" alt="fnOS x86-64" width="91" height="20"></a>&nbsp;
  <a href="#docker"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord サーバー" height="20"></a>&nbsp;
  <a href="#qq-group"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ グループ 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="左側にアバターのカテゴリツリー、右側に素材のサムネイルを表示した Windows 版の画面">
  <br>
  <sub>Windows デスクトップ版の実際の画面です。表示は簡体字中国語です。</sub>
</p>

<a id="preview-108"></a>

## 1.0.8 Preview 1 の新機能とダウンロード

Apple Silicon 搭載の Mac でローカルライブラリを作成したり、既存のサーバーに接続したりできます。アップロード前にファイルの内容で重複を確認でき、登録済みの素材にもファイルを追加できます。「設定 → ストレージ」では素材、オフラインの商品情報、キャッシュの使用量を確認できます。

「BOOTH 已购与免费鸡蛋」の「每日鸡蛋」から無料ファイルを直接取り込めます。「照图找件」では、BOOTH Lens の API キーを設定すると、画像内の衣装や髪型を範囲指定して検索できます。

| プレビュー版 | インストールと使い方 |
| --- | --- |
| [Windows x64](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-desktop_1.0.8-preview.1_windows-x64.zip) | ZIP をすべて展開し、`Start-Preview.cmd` を実行します。Unity プロジェクトの管理、パッケージのインポート、AI 改変には Windows 版を使ってください。 |
| [macOS · Apple Silicon](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-macos-arm64-1.0.8-preview.1.zip) | macOS 13 以降が必要です。展開後に `VRC 素材库.app` を開きます。アドホック署名のみで Apple の公証を受けていないため、起動がブロックされる場合があります。 |
| [fnOS x86-64 · 0.1.30](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-test_0.1.30_x86.fpk) | fnOS 開発者証明書で署名済みです。アプリセンターの手動インストールから `vrc-library-test` を導入または更新できます。ストア用プロキシの設定やノードの応答時間の計測に対応しています。 |

> プレビュー版は設定を別に保存します。整理や書き戻しは選択したフォルダーに反映されるため、素材のコピーでお試しください。fnOS の両版は初期設定で HTTP `18891`、HTTPS `18892` を使います。同じ NAS では正式版を停止してからプレビュー版を起動してください。

[リリースノートと全ファイル](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [チェックサム](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/SHA256SUMS.txt) · [ブラウザー拡張機能 0.1.5](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-browser_0.1.5.zip) · [専用ブラウザー](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-store-browser_1.0.8-preview.1.zip)

<a id="multi-store"></a>

## 5 つのストアの素材をまとめて管理

> **5 つのストアに対応するのは 1.0.8 Preview 1 と開発版です。** サーバーに接続する場合は、サーバーのバージョンによって機能が決まります。正式版 1.0.7 では BOOTH の商品を閲覧でき、他のストアでは商品リンクと名前を記録できます。

サイドバーの「素材商店」でストアを選び、商品 URL を貼り付けると、手元に同じ素材があるか確認できます。すでに ZIP がある場合は、素材の詳細から「关联商品」で商品を紐付けます。素材ごとに紐付けられる商品は 1 件です。紐付けを変更しても手元のファイルは残ります。

| ストア | 商品の探し方 | ファイルの取り込み |
| --- | --- | --- |
| BOOTH | キーワード検索、対応アバター・カテゴリ・価格で絞り込み | 購入履歴、ギフト、無料ダウンロード履歴から不足分や更新版をダウンロードできます。 |
| Gumroad | キーワード検索または URL 入力 | 拡張機能で購入履歴を読み込み、必要なファイルを選択します。サーバー側の定期同期には専用ブラウザーコンポーネントが必要です。 |
| Payhip | 表示中のカタログを絞り込むか URL を入力 | ショップ別に購入履歴を読み込むか、保存済みの購入ページを取り込みます。ファイルは公式サイトからダウンロードして登録します。 |
| Jinxxy | 表示中のカタログを絞り込むか URL を入力 | 所有済みの印を付けるか、リンクを一括登録します。ファイルは公式サイトのインベントリからダウンロードして登録します。 |
| itch.io | キーワード検索または URL 入力 | 個人用 API キーで購入履歴を同期し、更新を確認して必要なファイルをダウンロードできます。 |

**オフライン保存**　BOOTH は従来の TXT と商品画像を使用します。他の 4 ストアでは、標準で素材と同じ場所に Markdown の商品説明、元画像、アニメーション GIF を保存します。動画はリンクとして残ります。

[Chrome・Edge 拡張機能](extensions/vrc-library-browser/README.md)では、ブラウザーのログイン状態を利用して、登録済み素材の確認、ファイルの取り込み、商品情報の補完ができます。[ストア別の設定と同期方法（中国語）](docs/multi-store.md)

**Payhip で HTTP 202 や 403 が返る場合**は、商品が表示できるブラウザーでページを保存し、紐付け済みの素材の詳細から「导入网页」を選びます。HTML と MHTML に対応し、説明の入力やカバー画像の選択もできます。保存した商品一覧は「素材商店 → Payhip → 导入目录网页」で読み込めます。

<a name="主な機能"></a>

<a name="素材選びからコーデの紹介まで"></a>

## こんな使い方に向いています

| やりたいこと | 正式版 v1.0.7 での使い方 |
| --- | --- |
| Windows PC 1 台で始めたい | デスクトップ版を展開し、「本地素材库」（ローカルライブラリ）で手持ちの素材フォルダーを選びます。初回は元のフォルダーをそのままスキャンします。素材の詳細で配布元を確認し、Unity に取り込むパッケージを選べます。 |
| スマホで選んだ衣装を PC で使いたい | スマホのブラウザーでライブラリのアドレスを開き、Windows 版の「サーバーに接続」に同じアドレスを入力します。同じアカウントでログインすれば、スマホでお気に入りに入れた衣装を PC で Unity に取り込めます。ゲストとメンバーの権限は個別に設定できます。 |
| BOOTH の購入品をライブラリに直接ダウンロードできますか？ | 「BOOTH 已购与免费鸡蛋」で自分のアカウントを連携すると、購入品・ギフト・無料ダウンロードの履歴を読み込めます。手元にあるファイルは確認して商品と紐付け、足りないファイルは指定したカテゴリに個別または一括でダウンロードできます。その後、Windows 版で必要なパッケージを選んで現在の Unity プロジェクトに取り込みます。 [BOOTH の購入品を Unity プロジェクトに取り込むまで](#booth-to-unity) |
| 同じ衣装の ZIP が二つある | フォルダーとファイルを比較します。片方は愛莉用、もう片方にはマヌカ用もある場合は、統合後の内容を確認してからまとめられます。 |
| 愛莉対応と判定した根拠を知りたい | カードで BOOTH の商品情報・素材名・アーカイブ内のファイルのどこに記載があったかを確認できます。共通素体の衣装には別の印が付きます。BOOTH の一括検索でも候補を確認してから商品を紐付けます。 |
| コーデ写真に使った素材の出典を載せたい | Windows 版で VCC・ALCOM のプロジェクト、VPM パッケージ、バックアップを管理できます。プロジェクトの素材一覧からクレジットをコピーするか、コーデ紹介画像に送って商品画像や BOOTH リンクを添えられます。 |

**普段の運用と連携。** VTube Studio のモデルや百度網盤の素材を取り込めます。QQ、Discord、Telegram などのボットから利用できる HTTP API も用意しています。

<a id="nas-indexing"></a>

### NAS でのインデックス作成時間

メンテナーが普段使用している fnOS NAS（AMD Ryzen 5 5600GT、メモリ 16 GB）で測定しました。所要時間はサーバーのディレクトリインデックス作成ログの値です。

- **2026 年 12 月 4 日（テスト版 `0.1.7`）** — 素材ディレクトリへのアクセスを許可した後の初回スキャンでは、既存のフォルダー索引を再利用せず、8,658 個のフォルダーを **5.1 秒**で読み取りました。
- **2026 年 12 月 7 日（テスト版 `0.1.9`）** — この日のライブラリは 15,408 件、合計 3.2 TB でした。更新時に 8 個のフォルダーを再読込し、索引に 2 件追加、2 件削除するまでに **1.4 秒**かかりました。

<a id="release-107"></a>

### 1.0.7 の変更点

- **既存ライブラリから移行**。VRCAL、MioVRCA、ItemManager、AvatarVault のバックアップをプレビューし、移行する素材と BOOTH リンクを選べます。登録済みの原本は再利用し、新しいファイルだけをコピーします。
- **ダウンロードの取り込みと複数フォルダー**。Windows のローカルライブラリに複数のドライブやフォルダーを登録できます。ブラウザーや百度網盤のダウンロード先を監視し、素材パッケージ、商品フォルダー、Unity プロジェクトを判別します。
- **Unity ツール**。対応する Avatar プロジェクトにテスト・アップロード用ツールを Windows 版から一括インストールできます。ローカル MMD プレイヤーの再生速度、PhysBone 風源、Hierarchy の有効・無効操作、T ポーズ復元も更新しました。
- **整理と設定**。設定を用途別にまとめ、初回ガイドから移行画面を開けます。移行バックアップは項目を選んで出力でき、コーデ紹介画像は BOOTH リンクから高解像度の画像を再取得できます。

[現在の正式版をダウンロード](https://github.com/hazyshore/vrc-library/releases/latest) · [1.0.8 Preview 1](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [更新履歴（中国語）](CHANGELOG.md) · [BOOTH 照合テストの再現手順（中国語）](docs/booth-match-samples.md)

## サイドバーの使い方

フォルダーツリーの上に並ぶ七つのアイコンを左から順に紹介します。整理権限があれば、選択したカテゴリの「＋」でサブフォルダーを作成したり、素材を目的のカテゴリにドラッグして移動したりできます。

| メニュー | できること |
| --- | --- |
| 公告板（お知らせ） | 管理者のお知らせや固定投稿、未読の通知を確認できます。GitHub を配信元に設定したお知らせも表示します。 |
| 浏览（タグ・ショップ・モデル） | 手持ちの素材をタグやショップでたどれます。モデル別の素材表では、各アバター用にどのカテゴリの素材を何点持っているか確認できます。 |
| 以图搜源（出典検索） | 出典が分からない素材は、表紙画像から設定済みの AI 検索または Google の画像認識 API で商品ページを探せます。画像を並べて確認し、出典を登録します。リンクの手入力や「公開されている出典なし」の記録も可能です。 |
| 照图找件（参考画像からパーツ検索） | AI が参考画像を前髪・ポニーテール・トップスなどに分け、手持ちの素材と BOOTH から部位ごとの候補を探します。選んだものはパーツリストにまとめられます。BOOTH Lens を設定すると、範囲を指定して衣装や髪型も検索できます。 |
| 搭配图（コーデ紹介画像） | アバターの写真に商品カードを添え、衣装・髪飾り・小物を線で示して PNG に書き出せます。元の写真と編集データを埋め込めば、後から配置を変更できます。 |
| BOOTH 已购与免费鸡蛋（購入品・無料素材） | 購入品、ギフト、無料ダウンロードの履歴を手持ちのファイルと照合し、商品への紐付けや不足ファイルのダウンロードができます。無料素材の一覧では、バリエーションと配布ファイルも確認できます。 |
| 素材商店（1.0.7 では「BOOTH 商店」） | プレビュー版では [5 つのストア](#multi-store)を切り替えて登録済みの素材を確認できます。BOOTH ではフォロー中のショップの新着、ウィッシュリストの値下げ、閲覧履歴も確認できます。「商品来源与 BOOTH」権限が必要です。 |

<a name="sidebar-screenshots"></a>

<p align="center">
  <a href="docs/readme/booth-store.png"><img src="docs/readme/booth-store.png" width="950" alt="上部のタブで 5 つのストアを切り替えます。BOOTH の商品カードには、ライブラリとの一致、購入済み、ギフトのマークが表示されます。"></a>
  <br><sub>上部のタブで 5 つのストアを切り替えます。BOOTH の商品カードには、ライブラリとの一致、購入済み、ギフトのマークが表示されます。</sub>
</p>

<details>
<summary>「每日鸡蛋」で無料素材を探してワンクリックで取り込む画面を見る</summary>

<p align="center">
  <a href="docs/readme/booth-free-items.png"><img src="docs/readme/booth-free-items.png" width="950" alt="日付を選んで、無料商品、無料版のある商品、人気商品を閲覧できます。保存先のカテゴリを指定し、「一键入库」で無料ファイルを取り込みます。"></a>
  <br><sub>日付を選んで、無料商品、無料版のある商品、人気商品を閲覧できます。保存先のカテゴリを指定し、「一键入库」で無料ファイルを取り込みます。</sub>
</p>

</details>

<details>
<summary>「照图找件」で参考画像をパーツに分けて候補を比べる例を見る</summary>

<p align="center">
  <a href="docs/readme/part-finder-overview.png"><img src="docs/readme/part-finder-overview.png" width="950" alt="参考画像の前髪、ポニーテール、髪飾りと、左右に並ぶ候補が色別の線で結ばれています。"></a>
  <br><sub>参考画像の前髪、ポニーテール、髪飾りと、左右に並ぶ候補が色別の線で結ばれています。</sub>
</p>

<p align="center">
  <a href="docs/readme/part-finder-outfits.png"><img src="docs/readme/part-finder-outfits.png" width="950" alt="下にスクロールすると、BOOTH Lens が見つけた衣装やボトムスを比較できます。「库里有」は登録済みの素材です。「＋」でパーツリストに追加できます。"></a>
  <br><sub>下にスクロールすると、BOOTH Lens が見つけた衣装やボトムスを比較できます。「库里有」は登録済みの素材です。「＋」でパーツリストに追加できます。</sub>
</p>

</details>

<details>
<summary>タグ・ショップ・モデル別素材表の画面を見る</summary>

<p align="center">
  <a href="docs/readme/browse-tags.png"><img src="docs/readme/browse-tags.png" width="950" alt="タグ画面にはクリスマスや冬などの季節タグと人気の衣装タグが並び、手持ちの素材数も分かります。"></a>
  <br><sub>タグ画面にはクリスマスや冬などの季節タグと人気の衣装タグが並び、手持ちの素材数も分かります。</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-shops.png"><img src="docs/readme/browse-shops.png" width="950" alt="ショップごとに手持ちの素材数、タグ、代表的な商品画像を確認できます。"></a>
  <br><sub>ショップごとに手持ちの素材数、タグ、代表的な商品画像を確認できます。</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-avatars.png"><img src="docs/readme/browse-avatars.png" width="950" alt="モデル別素材表はアバターが行、素材の種類が列です。愛莉の行を横に見ると衣装、髪型、アクセサリーの数が分かります。"></a>
  <br><sub>モデル別素材表はアバターが行、素材の種類が列です。愛莉の行を横に見ると衣装、髪型、アクセサリーの数が分かります。</sub>
</p>

</details>

<a name="booth-to-unity"></a>

## BOOTH の購入品を Unity プロジェクトに取り込むまで

1. **手元のファイルと照合する。** たとえば愛莉用とマヌカ用がある衣装なら、「BOOTH 已购与免费鸡蛋」で自分の BOOTH アカウントを連携して一覧を読み込みます。商品のファイルを確認し、手元にあるものを紐付けます。不足分は個別または一括でキューに追加し、保存先のカテゴリを選びます。ライブラリへのダウンロードにはアップロード権限が必要です。

2. **工程とパッケージを選ぶ。** Windows 版で衣装の詳細から「导入到当前工程」を開きます。現在のプロジェクトのほか、別の VCC・ALCOM プロジェクトも選べます。読み取れた `.unitypackage` ごとに収録元のアーカイブとサイズが表示され、マテリアルや先に取り込むパッケージには印が付きます。愛莉用ならその版と必要な共通マテリアルを選びます。事前バックアップも選択できます。

3. **依存関係を確認して取り込む。** 選択したファイルの準備ができると、認識できた依存関係や工程内に既にあるファイルが表示されます。追加可能な不足プラグインは個別にインストールでき、SDK に関する案内は工程管理で確認できます。最後に Unity のインポート画面を順に確認します。履歴はプロジェクトの管理画面で確認できます。

<p align="center">
  <a href="docs/readme/booth-purchases.png"><img src="docs/readme/booth-purchases.png" width="950" alt="購入品は商品ごとにファイルが並びます。同じ衣装でも愛莉用、マヌカ用、共通マテリアルを個別にダウンロードできます。"></a>
  <br><sub>購入品は商品ごとにファイルが並びます。同じ衣装でも愛莉用、マヌカ用、共通マテリアルを個別にダウンロードできます。</sub>
</p>

[購入品の操作ガイド（中国語）](GUIDE.md#浏览商店核对已购)

## Unity プラグインと AI 改変

Windows 版の「Unity 工程 → 管理」で対象プロジェクトに **VRC 素材库工具**（`com.hazyshore.vrclib`）をインストールまたは更新します。コンパイル後、Unity に「VRC 素材库」メニューが現れます。素材の詳細から「导入到当前工程」を選び、必要な `.unitypackage` を指定して Unity でインポート内容を確認します。

| 内蔵ツール | できること |
| --- | --- |
| アバターのテストと公開（Avatar 测试与上传） | シーン内のアバターを選び、Windows でのローカル試着用にビルドしたり、VRChat SDK の Builder を開いて内容を確認し、公開したりできます。ワンクリックインストールには Unity 2022.3 以降と VRChat Avatars SDK 3.10.6 から 3.10.x までの正式版が必要です。 [使い方（中国語）](desktop/unity-plugin/com.hazyshore.avatar-builder/README.md) |
| パフォーマンスチェック | 三角形数、マテリアルスロット数、テクスチャメモリを確認し、該当オブジェクトを選択できます。 |
| 改変情報の更新 | メッシュ、マテリアル、テクスチャ、表情パラメーター、PhysBone の情報をデスクトップ版のレポートに反映します。 |
| プロジェクトの整理 | シーンの依存関係を追って未使用候補を Project ウィンドウに表示。保護フォルダを指定し、確認してから回収でき、バックアップから復元できます。 |
| T ポーズ修復 | 体のボーンをインポート時の T ポーズや A ポーズに戻せます。参照モデルのポーズも使えます。 |
| 同一 PhysBone の統合 | 衣装・髪・アバター内の統合候補を確認し、選んだ項目の最適化設定を生成します。VRChat Avatars SDK と Avatar Optimizer が必要です。 |
| PhysBone 風源（PhysBone 风场） (Preview) | Unity の Play モードで風向き・強さ・突風を調整し、髪やスカートのなびき方を見ながら撮影できます。VRChat Avatars SDK と Modular Avatar があれば、風源をアバターと一緒にアップロードしてゲーム内の表情メニューから操作できます。 |
| ローカル MMD プレイヤー（MMD 本地播放器） (Preview) | Humanoid アバターでダンス VMD や AnimationClip を再生し、カメラ VMD や音源も合わせられます。動き・カメラ・音源の再生速度をまとめて変更できます。シークやループでポーズを選び、Play モードで髪やスカートの揺れを確認できます。 |
| プラグインの中国語化 | インストール済みの EreMorph、MochiFitter、ふんわり影シェーダー、AvaPo!、Mesh Separator を簡体字中国語に切り替え、元の言語にも戻せます。 |
| Animator 情報 | 標準 Animator 上にクリップ、Blend Tree、パラメーターの型、Write Defaults の混在警告を表示します。 |
| ワークスペース拡張 | Project のフォルダや Hierarchy のオブジェクトに色・アイコン・ブックマークを設定し、ガイド線やシーンセレクターで移動できます。オブジェクトの有効・無効は Hierarchy から直接切り替えられます。 |

<details>
<summary>ほかのプラグインを追加するには</summary>

「素材库插件」には自分のライブラリ内のアバター用・ワールド用プラグインがプロジェクトの種類に応じて表示され、検索して取り込めます。「常用插件推荐」からは必要なサードパーティーの VPM パッケージを選んでインストールできます。

- アバター用には、衣装とメニューの組み込みに **Modular Avatar**、トゥーン表現に **lilToon**、メッシュ最適化に **Avatar Optimizer**、ジェスチャーと表情の確認に **Gesture Manager**、トグルとアニメーションの作成に **VRCFury** があります。
- ワールド用には、音楽に合わせてマテリアルやエフェクトを動かす **AudioLink** と、シーン設定のチェックやビルドを支援する **VRWorld Toolkit** があります。

</details>

**AI でアバターを改変する。** デスクトップ版の「AI 改模」でプロジェクトを選び、「AI 设置」に利用するサービスの API キーを入力します。「报错检查」では Unity のコンパイルエラーを解析し、修正案を一件ずつ確認してからスクリプトに反映できます。シーンを編集するには「让 AI 动手」の案内に従って **AI ツール（AI 工具）** をインストールまたは更新し、対象のプロジェクトを Unity で開いてコンパイルが終わるまで待ちます。

たとえば髪飾りをインポートしてから「今入れた髪飾りをこのアバターの頭に付けて、オン・オフを切り替えられるようにして」と頼めます。「捏脸工作台」では参考画像と見比べながら、モデルに用意されたシェイプキーで顔立ちを調整できます。仕上がりを Unity で確認し、シーンを保存してください。エラー解析時には、関連するログとスクリプトが選択した AI サービスに送信されます。

[Unity プロジェクトと改変のガイド（中国語）](docs/unity-workflows.md)

## コーデ紹介画像

「このコーデに何を使ったの？」という質問に、アバターの写真一枚で答えられます。サイドバーの「搭配图」に写真をドラッグし、素材名・BOOTH の URL・商品番号で衣装や髪型、アクセサリーを探します。商品カードを写真の周りに並べ、線の先端を該当する部位に合わせます。

<p align="center">
  <a href="docs/readme/outfit-board-polaroid.png"><img src="docs/readme/outfit-board-polaroid.png" width="950" alt="アバター写真の周囲にチェキ風の商品カードを並べたコーデ紹介画像"></a>
</p>

チェキ風などのスタイルを選んで PNG に書き出せます。「复制清单」を押すと、部位・素材名・BOOTH リンクをまとめてコピーして投稿に貼り付けられます。後から編集したい場合は、書き出す前に「附加底图和编辑数据」にチェックを入れてください。その PNG を「导入搭配图」で開くと、写真の差し替えやカードの配置変更ができます。

<details>
<summary>素材の選び方とラベルの配置を見る</summary>

左のライブラリから素材を選び、写真の両側にカードを並べた画面

<p align="center">
  <a href="docs/readme/outfit-board-picker.png"><img src="docs/readme/outfit-board-picker.png" width="950" alt="左のライブラリから素材を選び、写真の両側にカードを並べた画面"></a>
</p>

髪飾りや傘などの位置にカードから線を引いた画面

<p align="center">
  <a href="docs/readme/outfit-board-callouts.png"><img src="docs/readme/outfit-board-callouts.png" width="950" alt="髪飾りや傘などの位置にカードから線を引いた画面"></a>
</p>

</details>

## クイックスタート

最初は手持ちの素材フォルダを一つ選んでみてください。スキャン後、普段使っているアバターで絞り込み、見覚えのある衣装の表紙、対応判定の根拠、配布元を確認できます。

以下は正式版 1.0.7 の手順です。Mac 版や 5 つのストアを試すには [1.0.8 Preview 1](#preview-108) をご覧ください。プレビュー版は手動で更新します。

Windows デスクトップ版、fnOS FPK、Docker イメージは [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) から入手できます。[ソースからのビルド](#ソースからビルド)も可能です。ログイン後に更新を確認します。設定の「关于」からも確認できます。

### Windows x64

デスクトップ版の ZIP をすべて展開して `vrc-library-desktop.exe` を起動します。PC 内の素材フォルダを選ぶか、稼働中の素材ライブラリサーバーに接続します。

### fnOS

fnOS の App Center から x86-64 版 FPK を手動でインストールします。素材フォルダへのアクセスを許可してからアプリを開きます。[fnOS インストール手順（中国語）](GUIDE.md#安装)

### Docker

Linux x86-64 ホストでは、Docker Hub から `hazyshore/vrc-library` を取得するか、GitHub Releases のイメージアーカイブを読み込めます。既定のポートは `18891` です。[Docker Hub イメージ](https://hub.docker.com/r/hazyshore/vrc-library) · [インストールと更新](website/install/docker.md)

## ソースからビルド

**自分で運用・保守する。** サーバー、Windows および macOS クライアント、Unity プラグインのソースとビルドスクリプトを公開しています。プロジェクト独自のコードは [MIT ライセンス](LICENSE)で、用途に合わせて変更・ビルド・デプロイできます。

Go 1.24.6、Python 3、Pillow を用意します。fnOS 向けのビルドでは、既定で Node.js と Edge または Chrome を使ってフロントエンドのテストを実行します。PowerShell で `-GoRoot` に実際の Go のインストール先を指定してください。

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

デスクトップ版は `build/desktop/`、FPK は `dist/` に出力されます。[ビルドの詳細（中国語）](GUIDE.md#构建)

Apple Silicon 搭載の Mac に Go と Xcode コマンドラインツールを用意し、`bash build-macos.sh` を実行します。アプリと ZIP は `build/macos/` に出力されます。[Mac 版のビルドとテスト（中国語）](docs/macos-desktop.md)

## 関連ドキュメント（中国語）

[ストア連携](docs/multi-store.md) · [ブラウザー拡張機能](extensions/vrc-library-browser/README.md) · [BOOTH 商品ブラウザー](docs/store-browser.md) · [百度網盤](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [ボット HTTP API](native/static/docs/bot-api.md) · [変更履歴](CHANGELOG.md)

## パートナー

[BOOTH Lens](https://booth.catlee.fun/) の開発者 [@sthsmall](https://github.com/sthsmall) さんに感謝します。「照图找件」では、BOOTH Lens の API を利用してコーデをパーツごとに分け、画像で検索できます。

「每日鸡蛋」への [BOOTH Daily](https://loliice.github.io/booth-daily/) のデータ利用を許可してくださった焦糖可可さんに感謝します。無料商品、無料版のある商品、人気商品を閲覧し、無料のファイルをワンクリックでライブラリに追加できます。

## QQ Group

QQ でグループ番号 `1102570050` を検索してください。インストールや使い方の相談、不具合の報告にご利用ください。

## 愛発電で支援

<a href="https://afdian.com/a/hazyshore"><img src="native/static/docs/afdian-support.png" width="276" height="96" alt="愛発電で hazyshore を支援する"></a>

VRC 素材ライブラリがお役に立ちましたら、愛発電から開発とメンテナンスを支援できます。

## 利用上の注意と免責事項

素材を共有する前に、作者の利用規約で共有方法と共有相手の両方が許可されていることを確認してください。メンバーによるダウンロード、ダウンロード用の合言葉、ボットの添付ファイルやプレビューには、非公開グループでも同じ確認が必要です。閲覧のみの場合は元ファイルのダウンロードを無効にし、ボットで商品を案内するときは公式商品ページを優先してください。

適用法令で認められる範囲において、本プロジェクトの作者、メンテナーおよび貢献者は、第三者が独自に素材をアップロードまたは共有したことによる紛争や損害について、ソフトウェアを提供したことのみを理由として責任を負いません。セルフホスト環境とボットは各運営者が管理します。

[利用上の注意と権利侵害の連絡方法（中国語）](native/static/docs/usage-notice.md)

## ライセンス

本プロジェクトの独自コードは [MIT ライセンス](LICENSE)で提供します。同梱コンポーネントのライセンスと著作権表示は[サードパーティーライセンス](THIRD-PARTY-NOTICES.md)をご覧ください。
