<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 에셋 라이브러리</h1>

<p align="center">
  PC나 NAS에 보관해 둔 폴더로 나만의 VRChat 에셋 라이브러리를 만들어 보세요.
  <br>내 아바타에 맞는 의상과 헤어를 찾고, 연결된 BOOTH 상품의 이미지를 살펴볼 수 있습니다. 코디 이미지에는 어떤 에셋을 썼는지 기록해 두세요.
  <br>아바타를 꾸밀 때는 Windows 앱에서 고른 에셋을 Unity 프로젝트로 가져올 수 있습니다.
  <br><sub>프로젝트 관리자 · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a> · <strong>한국어</strong> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="#빠른-시작"><strong>빠른 시작</strong></a> ·
  <a href="GUIDE.md">사용 가이드(중국어)</a> ·
  <a href="native/static/docs/robot-integrations.md">봇 연동(중국어)</a> ·
  <a href="#이용-시-유의-사항-및-면책">이용 시 유의 사항 및 면책</a> ·
  <a href="https://github.com/hazyshore/vrc-library/releases">릴리스</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="현재 버전" height="20"></a>&nbsp;
  <a href="#windows-x64에서-설치"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#fnos에서-설치"><img src="docs/readme/badge-fnos.png" alt="fnOS x86-64" width="91" height="20"></a>&nbsp;
  <a href="#docker로-설치"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord 커뮤니티" height="20"></a>&nbsp;
  <a href="#qq-그룹"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ 그룹 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="Windows 앱에서 왼쪽에 아바타 분류가, 오른쪽에 에셋 표지 이미지가 표시된 화면">
  <br>
  <sub>Windows 앱의 실제 화면입니다. 표시 언어는 중국어 간체입니다.</sub>
</p>

## 주요 기능

- **아바타, 의상, 텍스처 정리.** 대응 아바타, 분류, 태그, 상점으로 에셋을 찾고 압축 파일 안의 이미지와 TXT, PDF 문서를 미리 볼 수 있습니다. 표시 이름을 바꾸거나 파일을 옮기고 휴지통에서 복원할 수도 있습니다.
- **BOOTH 상품 확인.** 상품 번호를 연결하면 표지 이미지와 상품 설명을 불러옵니다. 본인의 BOOTH 계정을 연결하면 구매하거나 선물 받은 상품도 확인할 수 있습니다.
- **Unity 프로젝트 관리.** Windows 앱에서 VCC·ALCOM 프로젝트를 확인하고, VPM 패키지를 관리하고, 프로젝트를 백업하거나 에셋을 가져올 수 있습니다. AI를 활용한 아바타 편집 도구도 선택해 쓸 수 있습니다.
- **다른 도구와 연동.** VTube Studio 모델과 바이두 넷디스크의 에셋을 가져올 수 있습니다. QQ, Discord, Telegram 봇과 연동할 수 있는 HTTP API도 제공합니다.

## 빠른 시작

Windows 앱, fnOS용 FPK, Docker 이미지는 [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest)에서 받을 수 있습니다. 직접 [소스에서 빌드](#소스에서-빌드)할 수도 있습니다. 로그인하면 업데이트를 확인하며, 설정의 정보 화면(设置 → 关于)에서 직접 확인할 수도 있습니다. [업데이트 안내(중국어)](docs/app-updates.md)

### Windows x64에서 설치

데스크톱 버전 ZIP 파일의 압축을 모두 풀고 `vrc-library-desktop.exe`를 실행하세요. PC에 있는 에셋 폴더를 선택하거나 기존 라이브러리 서버에 연결하세요.

### fnOS에서 설치

fnOS 앱 센터에서 x86-64용 FPK를 수동으로 설치하세요. 에셋 폴더에 대한 접근 권한을 부여한 뒤 앱을 여세요. [fnOS 설치 안내(중국어)](GUIDE.md#安装)

### Docker로 설치

Linux x86-64 호스트에서 Docker Hub의 `hazyshore/vrc-library` 이미지를 받거나 릴리스 페이지의 이미지 아카이브를 가져오세요. 기본 포트는 `18891`입니다. [Docker Hub 이미지](https://hub.docker.com/r/hazyshore/vrc-library) · [설치 및 업데이트 안내(중국어)](website/install/docker.md)

## 소스에서 빌드

Go 1.24.6, Python 3, Pillow가 필요합니다. fnOS 패키지를 빌드할 때는 기본적으로 Node.js와 Edge 또는 Chrome으로 프런트엔드 테스트도 실행합니다. PowerShell에서 `-GoRoot`에 Go가 설치된 경로를 지정하세요.

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

Windows 앱은 `build/desktop/`에, FPK는 `dist/`에 생성됩니다. [전체 빌드 안내(중국어)](GUIDE.md#构建)

## 추가 문서(중국어)

[BOOTH 상점](docs/store-browser.md) · [바이두 넷디스크에서 가져오기](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [봇 HTTP API](native/static/docs/bot-api.md) · [변경 내역](CHANGELOG.md)

## QQ 그룹

QQ에서 그룹 번호 `1102570050`을 검색하세요. 설치나 사용 방법을 묻거나 문제를 제보할 수 있습니다.

## Afdian에서 후원하기

<a href="https://afdian.com/a/hazyshore"><img src="native/static/docs/afdian-support.png" width="276" height="96" alt="Afdian에서 hazyshore 후원하기"></a>

이 라이브러리가 도움이 되었다면 Afdian에서 프로젝트의 개발과 유지보수를 후원할 수 있습니다.

## 이용 시 유의 사항 및 면책

**제작자가 정한 에셋 이용 조건을 지켜 주세요.** 에셋을 구매하거나 선물로 받거나 무료로 내려받아도, 다른 사람에게 배포할 권한이 자동으로 생기지는 않습니다. 친구에게 계정을 만들어 줄 때도 마찬가지입니다. 회원 다운로드를 허용하거나 다운로드 코드를 전달하거나 봇으로 이미지와 파일을 보낼 때는 해당 방식과 수신 대상이 이용 조건에 맞는지 확인하세요. 열람만 허용하려면 원본 다운로드를 끄고, 봇으로 상품을 안내할 때는 공식 상품 페이지 링크를 우선 사용하세요.

관계 법령이 허용하는 범위에서, 프로젝트 작성자와 관리자 및 기여자는 이 소프트웨어를 제공했다는 이유만으로 제3자가 독자적으로 에셋을 업로드하거나 공유해 발생한 권리 침해 분쟁 또는 손실에 대해 책임을 지지 않습니다. 자체 호스팅한 라이브러리와 봇은 각 운영자가 관리합니다.

[전문 및 권리 침해 신고 안내(중국어)](native/static/docs/usage-notice.md)

## 라이선스

프로젝트에서 작성한 코드는 [MIT 라이선스](LICENSE)를 따릅니다. 함께 배포되는 구성 요소의 라이선스와 저작권 표기는 [서드파티 고지](THIRD-PARTY-NOTICES.md)를 참고하세요.
