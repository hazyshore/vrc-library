<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 素材ライブラリ</h1>

<p align="center">
  Windows で手持ちのフォルダーを選ぶと、VRChat 素材を商品画像・対応アバター・BOOTH 商品から探せます。
  <br>素材を NAS に置いているなら、fnOS や Docker でライブラリを自分で運用できます。スマホで衣装をお気に入りに入れ、Windows で同じライブラリから Unity へ取り込めます。
  <br><sub>メンテナー · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>日本語</strong> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>ダウンロード</strong></a> ·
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
  <a href="#fnos"><img src="docs/readme/badge-fnos.png" alt="fnOS x86-64" width="91" height="20"></a>&nbsp;
  <a href="#docker"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord サーバー" height="20"></a>&nbsp;
  <a href="#qq-group"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ グループ 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="左側にアバターのカテゴリツリー、右側に素材のサムネイルを表示した Windows 版の画面">
  <br>
  <sub>Windows デスクトップ版の実際の画面です。表示は簡体字中国語です。 メンテナーが普段使っているライブラリの規模は約 1.5 万件、3.2 TB です。</sub>
</p>

<a name="主な機能"></a>

<a name="素材選びからコーデの紹介まで"></a>

## こんな使い方に向いています

| やりたいこと | 正式版 v1.0.6 での使い方 |
| --- | --- |
| Windows PC 1 台で始めたい | デスクトップ版を展開し、素材フォルダーを選びます。見覚えのある衣装の画像と BOOTH の出典を確認し、開いている Unity プロジェクトへ取り込めます。 |
| スマホで選んだ衣装を PC で使いたい | スマホのブラウザーと Windows 版から同じ NAS に接続すれば、同じアカウントのお気に入りを開けます。ゲストにはプレビューを公開し、メンバーのダウンロード・アップロード・整理権限は個別に設定できます。 |
| 同じ衣装の ZIP が二つある | フォルダーとファイルを比較します。片方は愛莉用、もう片方にはマヌカ用もある場合は、統合後の内容を確認してからまとめられます。BOOTH アカウントを連携すると購入品やギフトも照合できます。 |
| 愛莉対応と判定した根拠を知りたい | カードで BOOTH の商品情報・素材名・アーカイブ内のファイルのどこに記載があったかを確認できます。共通素体の衣装には別の印が付きます。BOOTH の一括検索でも候補を確認してから商品を紐付けます。 |
| コーデ写真に使った素材の出典を載せたい | Windows 版で VCC・ALCOM のプロジェクト、VPM パッケージ、バックアップを管理できます。プロジェクトの素材一覧からクレジットをコピーするか、コーデ紹介画像に送って商品画像や BOOTH リンクを添えられます。 |

**参考画像から欲しいパーツだけ探す。** AI サービスを設定して「照图找件」に画像を入れると、前髪、後ろ髪、ポニーテールなどの部位ごとに手持ちの素材と BOOTH から候補を探せます。低めのツインテールだけ気に入ったら、その部分の候補だけを組み合わせリストに追加できます。

**普段の運用と連携。** VTube Studio のモデルや百度網盤の素材を取り込めます。QQ、Discord、Telegram などのボットから利用できる HTTP API も用意しています。

### 正式版と開発版

**`main` で追加された機能**には、Windows ローカルライブラリの複数フォルダー対応、HTTP 共有、ローカル管理者アカウントの復旧、項目を選べる移行バックアップがあります。BOOTH の一括検索では日英のタイトルを個別に検索して同名候補を照合でき、コーデ紹介画像の再編集時には BOOTH リンクから高解像度の画像を再取得できます。Unity プラグインには PhysBone 風源とローカル MMD プレイヤーが加わりました。

[正式版 v1.0.6 をダウンロード](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.6) · [v1.0.6 以降の差分](https://github.com/hazyshore/vrc-library/compare/v1.0.6...main) · [BOOTH 照合テストの再現手順（中国語）](docs/booth-match-samples.md)

## Unity プラグインと AI 改変

Windows 版の「Unity 工程 → 管理」で対象プロジェクトに **VRC 素材库工具**（`com.hazyshore.vrclib`）をインストールまたは更新します。コンパイル後、Unity に「VRC 素材库」メニューが現れます。素材の詳細から「导入到当前工程」を選び、必要な `.unitypackage` を指定して Unity でインポート内容を確認します。

| 内蔵ツール | できること |
| --- | --- |
| パフォーマンスチェック | 三角形数、マテリアルスロット数、テクスチャメモリを確認し、該当オブジェクトを選択できます。 |
| 改変情報の更新 | メッシュ、マテリアル、テクスチャ、表情パラメーター、PhysBone の情報をデスクトップ版のレポートに反映します。 |
| プロジェクトの整理 | シーンの依存関係を追って未使用候補を Project ウィンドウに表示。保護フォルダを指定し、確認してから回収でき、バックアップから復元できます。 |
| T ポーズ修復 | モデルと対象範囲を確認してボーンの姿勢を戻します。 |
| 同一 PhysBone の統合 | 衣装・髪・アバター内の統合候補を確認し、選んだ項目の最適化設定を生成します。VRChat Avatars SDK と Avatar Optimizer が必要です。 |
| PhysBone 風源（PhysBone 风场） (`main`) | Unity の Play モードで風向き・強さ・突風を調整し、髪やスカートのなびき方を見ながら撮影できます。VRChat Avatars SDK と Modular Avatar があれば、風源をアバターと一緒にアップロードしてゲーム内の表情メニューから操作できます。 |
| ローカル MMD プレイヤー（MMD 本地播放器） (`main`) | Humanoid アバターでダンス VMD や AnimationClip を再生し、カメラ VMD や音源も合わせられます。シークやループでポーズを選び、Play モードで髪やスカートの揺れを確認できます。 |
| プラグインの中国語化 | インストール済みの EreMorph、MochiFitter、ふんわり影シェーダー、AvaPo!、Mesh Separator を簡体字中国語に切り替え、元の言語にも戻せます。 |
| Animator 情報 | 標準 Animator 上にクリップ、Blend Tree、パラメーターの型、Write Defaults の混在警告を表示します。 |
| ワークスペース拡張 | フォルダや Hierarchy のオブジェクトに色・アイコン・ブックマークを設定し、ガイド線やシーンセレクターで移動できます。 |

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

最初は手持ちの素材フォルダを一つ選んでみてください。スキャン後、普段使っているアバターで絞り込み、見覚えのある衣装の表紙、対応判定の根拠、BOOTH の出典を確認できます。

Windows デスクトップ版、fnOS FPK、Docker イメージは [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) から入手できます。[ソースからのビルド](#ソースからビルド)も可能です。ログイン後に更新を確認します。設定の「关于」からも確認できます。

### Windows x64

デスクトップ版の ZIP をすべて展開して `vrc-library-desktop.exe` を起動します。PC 内の素材フォルダを選ぶか、稼働中の素材ライブラリサーバーに接続します。

### fnOS

fnOS の App Center から x86-64 版 FPK を手動でインストールします。素材フォルダへのアクセスを許可してからアプリを開きます。[fnOS インストール手順（中国語）](GUIDE.md#安装)

### Docker

Linux x86-64 ホストでは、Docker Hub から `hazyshore/vrc-library` を取得するか、GitHub Releases のイメージアーカイブを読み込めます。既定のポートは `18891` です。[Docker Hub イメージ](https://hub.docker.com/r/hazyshore/vrc-library) · [インストールと更新](website/install/docker.md)

## ソースからビルド

**自分で運用・保守する。** サーバー、Windows クライアント、Unity プラグインのソースとビルドスクリプトを公開しています。プロジェクト独自のコードは [MIT ライセンス](LICENSE)で、用途に合わせて変更・ビルド・デプロイできます。

Go 1.24.6、Python 3、Pillow を用意します。fnOS 向けのビルドでは、既定で Node.js と Edge または Chrome を使ってフロントエンドのテストを実行します。PowerShell で `-GoRoot` に実際の Go のインストール先を指定してください。

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

デスクトップ版は `build/desktop/`、FPK は `dist/` に出力されます。[ビルドの詳細（中国語）](GUIDE.md#构建)

## 関連ドキュメント（中国語）

[BOOTH 商品ブラウザー](docs/store-browser.md) · [百度網盤](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [ボット HTTP API](native/static/docs/bot-api.md) · [変更履歴](CHANGELOG.md)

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
