<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 素材ライブラリ</h1>

<p align="center">
  PC や NAS にある素材フォルダを、自分用の VRChat 素材ライブラリに。
  <br>アバターに対応する衣装や髪型を探したり、紐づけた BOOTH の商品画像を見たりできます。コーデごとに使った素材も画像にまとめておけます。
  <br>改変するときは、Windows 版から選んだ素材を Unity プロジェクトに取り込めます。
  <br><sub>メンテナー · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>日本語</strong> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="#クイックスタート"><strong>クイックスタート</strong></a> ·
  <a href="GUIDE.md">使い方（中国語）</a> ·
  <a href="native/static/docs/robot-integrations.md">ボット連携（中国語）</a> ·
  <a href="#利用上の注意と免責事項">利用上の注意と免責事項</a> ·
  <a href="https://github.com/hazyshore/vrc-library/releases">リリース</a>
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
  <sub>Windows デスクトップ版の実際の画面です。表示は簡体字中国語です。</sub>
</p>

## 主な機能

- **アバター、衣装、テクスチャを整理。** 対応アバター、カテゴリ、タグ、ショップで絞り込めます。画像やアーカイブ内のサンプル画像、TXT、PDF をプレビューでき、表示名の変更や素材の移動、ごみ箱からの復元にも対応しています。
- **BOOTH の商品情報と照合。** 商品番号を関連付けて、商品画像や説明を表示します。自分の BOOTH アカウントを連携すると、購入済みの商品や受け取ったギフトを確認できます。
- **Unity プロジェクトで活用。** Windows 版では VCC / ALCOM のプロジェクトを一覧で確認し、VPM パッケージの管理、バックアップ、素材のインポートができます。AI 改変ツールも必要に応じて利用できます。
- **普段の運用と連携。** VTube Studio のモデルや百度網盤の素材を取り込めます。QQ、Discord、Telegram などのボットから利用できる HTTP API も用意しています。

## クイックスタート

Windows デスクトップ版、fnOS FPK、Docker イメージは [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) から入手できます。[ソースからのビルド](#ソースからビルド)も可能です。ログイン後に更新を確認します。設定の「关于」からも確認できます。

### Windows x64

デスクトップ版の ZIP をすべて展開して `vrc-library-desktop.exe` を起動します。PC 内の素材フォルダを選ぶか、稼働中の素材ライブラリサーバーに接続します。

### fnOS

fnOS の App Center から x86-64 版 FPK を手動でインストールします。素材フォルダへのアクセスを許可してからアプリを開きます。[fnOS インストール手順（中国語）](GUIDE.md#安装)

### Docker

Linux x86-64 ホストでは、Docker Hub から `hazyshore/vrc-library` を取得するか、GitHub Releases のイメージアーカイブを読み込めます。既定のポートは `18891` です。[Docker Hub イメージ](https://hub.docker.com/r/hazyshore/vrc-library) · [インストールと更新](website/install/docker.md)

## ソースからビルド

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
