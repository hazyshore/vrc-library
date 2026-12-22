<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 에셋 라이브러리</h1>

<p align="center">
  여러 폴더에 흩어진 VRChat 에셋을 원래 위치에 둔 채 한 라이브러리에서 관리하세요. Windows에서 미리보기와 대응 아바타, 상품 출처를 확인하고 필요한 패키지를 Unity 프로젝트로 가져올 수 있습니다.
  <br><a href="#multi-store"><strong>1.0.8 Preview 1에서 지원하는 다섯 스토어</strong></a> · BOOTH, Gumroad, Payhip, Jinxxy, itch.io
  <br>NAS에서 fnOS나 Docker로 라이브러리를 운영하거나 Windows 로컬 라이브러리를 공유할 수 있습니다. 휴대폰·PC 브라우저, Windows 앱, Mac 미리보기 버전으로 같은 라이브러리에 접속하세요.
  <br>관리자가 평소 사용하는 라이브러리에는 <strong>VRChat 에셋 15,408개(총 3.2 TB)</strong>가 있습니다. <a href="#nas-indexing">NAS 인덱싱 실측 결과</a>
  <br><sub>프로젝트 관리자 · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a> · <strong>한국어</strong> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><strong>정식 버전 1.0.7 다운로드</strong></a> ·
  <a href="#preview-108"><strong>1.0.8 Preview 1 사용해 보기</strong></a> ·
  <a href="#release-107">1.0.7 변경 사항</a> ·
  <a href="#빠른-시작">빠른 시작</a> ·
  <a href="#코디-이미지">코디 이미지</a> ·
  <a href="#unity-플러그인과-ai-아바타-편집">Unity 플러그인과 AI 아바타 편집</a> ·
  <a href="GUIDE.md">사용 가이드(중국어)</a> ·
  <a href="native/static/docs/robot-integrations.md">봇 연동(중국어)</a> ·
  <a href="#이용-시-유의-사항-및-면책">이용 시 유의 사항 및 면책</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="현재 버전" height="20"></a>&nbsp;
  <a href="#windows-x64에서-설치"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#preview-108"><img src="https://img.shields.io/badge/macOS-Apple%20Silicon-333333?logo=apple&amp;logoColor=white" alt="macOS · Apple Silicon · Preview" height="20"></a>&nbsp;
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

<a id="preview-108"></a>

## 1.0.8 Preview 1의 새 기능과 다운로드

Apple Silicon Mac에서 로컬 라이브러리를 만들거나 기존 서버에 연결할 수 있습니다. 업로드 전에 파일 내용으로 중복을 확인하고 기존 에셋에 파일을 추가할 수 있습니다. 설정 → 저장 공간에서 에셋, 오프라인 상품 정보, 캐시의 용량을 확인하세요.

‘BOOTH 已购与免费鸡蛋’의 ‘每日鸡蛋’에서 무료 파일을 라이브러리에 바로 받을 수 있습니다. ‘照图找件’에서 BOOTH Lens API 키를 설정하면 이미지에서 의상이나 헤어를 지정해 검색할 수 있습니다.

| 미리보기 버전 다운로드 | 설치 및 사용 방법 |
| --- | --- |
| [Windows x64](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-desktop_1.0.8-preview.1_windows-x64.zip) | ZIP 전체를 압축 해제하고 `Start-Preview.cmd`를 실행하세요. Unity 프로젝트 관리, 패키지 가져오기, AI 아바타 편집에는 Windows 앱을 사용하세요. |
| [macOS · Apple Silicon](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-macos-arm64-1.0.8-preview.1.zip) | macOS 13 이상이 필요합니다. 압축을 푼 뒤 `VRC 素材库.app`을 여세요. 임시 서명만 적용되었으며 Apple 공증을 받지 않아 실행이 차단될 수 있습니다. |
| [fnOS x86-64 · 0.1.30](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-test_0.1.30_x86.fpk) | fnOS 개발자 인증서로 서명했습니다. 앱 센터의 수동 설치 메뉴에서 `vrc-library-test`를 설치하거나 업데이트하세요. 스토어 프록시 설정과 노드 지연 시간 측정을 지원합니다. |

> 미리보기 버전은 설정을 별도로 저장합니다. 파일 정리나 메타데이터 저장은 선택한 폴더에 적용되므로 에셋 사본으로 테스트하세요. fnOS 두 버전 모두 기본 포트로 HTTP `18891`과 HTTPS `18892`를 사용합니다. 같은 NAS에서는 정식 버전을 먼저 중지하세요.

[릴리스 노트와 전체 다운로드](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [체크섬](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/SHA256SUMS.txt) · [브라우저 확장 프로그램 0.1.5](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-library-browser_0.1.5.zip) · [전용 브라우저 구성 요소](https://github.com/hazyshore/vrc-library/releases/download/v1.0.8-preview.1/vrc-store-browser_1.0.8-preview.1.zip)

<a id="multi-store"></a>

## 다섯 스토어의 에셋을 한곳에서 관리하기

> **1.0.8 Preview 1과 개발 버전에서 다섯 스토어를 지원합니다.** 서버에 연결하면 서버 버전에 따라 사용할 수 있는 기능이 달라집니다. 정식 버전 1.0.7은 BOOTH 상품 조회와 다른 스토어의 상품 링크 및 이름 저장을 지원합니다.

사이드바의 ‘素材商店’에서 스토어를 선택하고 상품 링크를 붙여 넣으면 라이브러리에 같은 에셋이 있는지 확인할 수 있습니다. 이미 ZIP 파일이 있다면 에셋 상세 화면에서 ‘关联商品’을 눌러 연결하세요. 에셋 하나에는 상품 하나만 연결할 수 있으며 연결을 변경해도 로컬 파일은 유지됩니다.

| 스토어 | 상품 찾기 | 라이브러리에 파일 추가하기 |
| --- | --- | --- |
| BOOTH | 키워드 검색, 대응 아바타·카테고리·가격 필터 | 구매·선물·무료 다운로드 내역을 확인하고 누락된 파일이나 새 버전을 다운로드합니다. |
| Gumroad | 키워드 검색 또는 링크 붙여넣기 | 확장 프로그램으로 구매 내역을 읽고 원하는 파일을 선택합니다. 서버에서 주기적으로 동기화하려면 별도의 브라우저 구성 요소가 필요합니다. |
| Payhip | 현재 카탈로그 필터링 또는 링크 붙여넣기 | 상점별로 구매 내역을 읽거나 저장해 둔 구매 페이지를 가져옵니다. 파일은 원래 사이트에서 다운로드한 후 업로드합니다. |
| Jinxxy | 현재 카탈로그 필터링 또는 링크 붙여넣기 | 보유 상품으로 표시하거나 링크를 일괄 등록합니다. 인벤토리에서 파일을 다운로드한 후 업로드합니다. |
| itch.io | 키워드 검색 또는 링크 붙여넣기 | 개인 API 키로 구매 내역을 동기화하고 업데이트를 확인한 뒤 필요한 버전을 다운로드합니다. |

**오프라인 저장**　BOOTH는 기존 TXT 안내 파일과 상품 이미지를 사용합니다. 나머지 네 스토어는 기본적으로 에셋 옆에 Markdown 상품 설명, 원본 이미지, 애니메이션 GIF를 저장합니다. 동영상은 링크로 남습니다.

[Chrome·Edge 확장 프로그램](extensions/vrc-library-browser/README.md)은 브라우저의 로그인 상태를 활용합니다. 상품 페이지에서 라이브러리를 조회하고 파일을 추가하거나 누락된 상품 정보를 보완할 수 있습니다. [스토어별 설정과 동기화 방법(중국어)](docs/multi-store.md)

**Payhip에서 HTTP 202 또는 403이 표시되면** 상품이 보이는 브라우저에서 페이지를 저장하고 연결된 에셋의 상세 화면에서 ‘导入网页’를 선택하세요. HTML과 MHTML을 지원하며 설명을 직접 입력하거나 표지를 선택할 수도 있습니다. 저장한 상품 목록은 ‘素材商店 → Payhip → 导入目录网页’에서 불러오세요.

<a name="주요-기능"></a>

<a name="에셋-고르기부터-코디-공유까지"></a>

## 어떤 경우에 쓰기 좋을까요?

| 하고 싶은 일 | 정식 버전 v1.0.7에서 하는 방법 |
| --- | --- |
| Windows PC 한 대로 시작하고 싶어요 | 데스크톱 앱의 압축을 풀고 ‘本地素材库’(로컬 라이브러리)에서 기존 에셋 폴더를 선택하세요. 처음에는 원래 위치의 파일을 그대로 스캔합니다. 에셋 상세 화면에서 상품 출처를 확인하고 Unity로 가져올 패키지를 선택할 수 있습니다. |
| 휴대폰에서 고른 의상을 PC에서 쓰고 싶어요 | 휴대폰 브라우저에서 라이브러리 주소를 열고, Windows 앱의 ‘서버에 연결’에 같은 주소를 입력하세요. 같은 계정으로 로그인하면 휴대폰에서 즐겨찾기에 담은 의상을 PC에서 Unity로 가져올 수 있습니다. 게스트와 멤버의 권한은 따로 설정할 수 있습니다. |
| BOOTH에서 구매한 에셋을 라이브러리로 바로 받을 수 있나요? | ‘BOOTH 已购与免费鸡蛋’에서 내 계정을 연결하면 구매·선물·무료 다운로드 내역을 불러옵니다. 이미 있는 파일은 확인 후 상품에 연결하고, 빠진 파일은 원하는 카테고리에 개별 또는 일괄 다운로드할 수 있습니다. 그런 다음 Windows 앱에서 필요한 패키지를 골라 현재 Unity 프로젝트로 가져오세요. [BOOTH 구매 파일을 Unity 프로젝트로 가져오는 과정](#booth-to-unity) |
| 같은 의상의 ZIP 파일이 두 개예요 | 폴더와 파일을 비교하세요. 한쪽에는 아이리 버전, 다른 쪽에는 마누카 버전도 있다면 병합 결과를 미리 보고 합칠 수 있습니다. |
| 왜 아이리 대응 의상으로 표시됐나요? | 카드에서 BOOTH 상품 정보, 에셋 이름, 압축 파일 내부 중 어디에서 근거를 찾았는지 확인하세요. 공통 바디 의상은 별도로 표시됩니다. BOOTH 일괄 검색에서도 후보를 확인한 후 상품을 연결할 수 있습니다. |
| 코디 사진에 사용한 에셋의 출처를 남기고 싶어요 | Windows에서 VCC·ALCOM 프로젝트, VPM 패키지와 백업을 관리하세요. 프로젝트의 에셋 목록에서 크레디트를 복사하거나 코디 이미지로 보내 사진에 상품 표지와 BOOTH 링크를 붙일 수 있습니다. |

**다른 도구와 연동.** VTube Studio 모델과 바이두 넷디스크의 에셋을 가져올 수 있습니다. QQ, Discord, Telegram 봇과 연동할 수 있는 HTTP API도 제공합니다.

<a id="nas-indexing"></a>

### NAS 인덱싱 실측 결과

관리자가 평소 사용하는 fnOS NAS(AMD Ryzen 5 5600GT, 메모리 16 GB)에서 측정했습니다. 소요 시간은 서버의 디렉터리 인덱싱 로그에 기록된 값입니다.

- **2026년 12월 4일(테스트 버전 `0.1.7`)** — 에셋 디렉터리에 접근 권한을 부여한 후 처음 스캔할 때 기존 폴더 인덱스를 재사용하지 않고 폴더 8,658개를 읽는 데 **5.1초**가 걸렸습니다.
- **2026년 12월 7일(테스트 버전 `0.1.9`)** — 이날 라이브러리에는 에셋 15,408개(총 3.2 TB)가 있었습니다. 폴더 8개를 다시 읽고 인덱스에 2개 항목을 추가하고 2개를 제거하는 데 **1.4초**가 걸렸습니다.

<a id="release-107"></a>

### 1.0.7 변경 사항

- **기존 라이브러리에서 이전**. VRCAL, MioVRCA, ItemManager, AvatarVault 백업을 미리 보고 가져올 에셋과 BOOTH 링크를 선택할 수 있습니다. 기존 파일을 재사용하고 새 파일만 복사합니다.
- **다운로드 대기함과 여러 폴더**. Windows 로컬 라이브러리에 여러 드라이브의 폴더를 등록할 수 있습니다. 브라우저와 바이두 넷디스크의 다운로드 폴더를 감시해 에셋 패키지, 상품 폴더, Unity 프로젝트를 구분합니다.
- **Unity 도구**. 호환되는 Avatar 프로젝트에 테스트 및 업로드 도구를 Windows 앱에서 한 번에 설치할 수 있습니다. 로컬 MMD 플레이어 재생 속도, PhysBone 바람 효과, 계층의 활성화 전환, T 포즈 복원도 업데이트했습니다.
- **정리와 설정**. 설정을 기능별로 묶고 첫 실행 가이드에서 이전 화면을 바로 열 수 있게 했습니다. 이전용 백업 항목을 선택할 수 있고, 코디 이미지는 BOOTH 링크로 고해상도 표지를 다시 가져올 수 있습니다.

[현재 정식 버전 다운로드](https://github.com/hazyshore/vrc-library/releases/latest) · [1.0.8 Preview 1](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.8-preview.1) · [전체 변경 기록(중국어)](CHANGELOG.md) · [BOOTH 매칭 샘플 재현 방법(중국어)](docs/booth-match-samples.md)

## 사이드바에서 할 수 있는 일

폴더 트리 위 아이콘 일곱 개를 왼쪽부터 소개합니다. 정리 권한이 있으면 카테고리를 선택하고 **＋**로 하위 폴더를 만들거나 에셋을 원하는 카테고리로 끌어 옮길 수 있습니다.

| 메뉴 | 사용 예 |
| --- | --- |
| 公告板 (공지) | 관리자가 올리거나 상단에 고정한 공지, 읽지 않은 공지를 확인합니다. GitHub를 배포처로 설정한 원격 공지도 표시됩니다. |
| 浏览 (태그·상점·모델) | 보유한 에셋을 태그나 제작자 상점별로 둘러봅니다. 모델별 에셋 표에서 각 아바타에 어떤 종류의 에셋이 몇 개 있는지 확인할 수 있습니다. |
| 以图搜源 (출처 찾기) | 출처를 잊은 파일은 표지로 검색하세요. 설정한 AI 검색이나 Google 이미지 인식 API로 상품 후보를 찾고 이미지를 나란히 비교한 뒤 출처를 확정합니다. 링크를 직접 넣거나 공개 출처가 없다고 표시할 수도 있습니다. |
| 照图找件 (참고 이미지로 파츠 찾기) | AI가 참고 이미지에서 앞머리, 포니테일, 상의 등을 나누고 내 라이브러리와 BOOTH에서 부위별 후보를 찾습니다. 고른 항목을 조합 목록에 담거나, BOOTH Lens를 설정해 이미지의 일부를 지정하고 의상·헤어를 검색할 수 있습니다. |
| 搭配图 (코디 이미지) | 아바타 사진에 상품 카드를 놓고 의상·액세서리·소품을 선으로 표시해 PNG로 내보냅니다. 원본 사진과 편집 데이터를 포함하면 나중에 배치를 다시 바꿀 수 있습니다. |
| BOOTH 已购与免费鸡蛋 (구매·무료 에셋) | 구매·선물·무료 다운로드 내역을 보유 파일과 대조해 연결하고 빠진 파일을 다운로드 대기열에 넣습니다. 무료 에셋을 둘러보며 옵션별 배포 파일도 확인할 수 있습니다. |
| 素材商店 (1.0.7에서는 BOOTH 商店) | 미리보기 버전에서는 [다섯 스토어](#multi-store)를 전환하며 라이브러리에 같은 상품이 있는지 확인합니다. BOOTH에서는 팔로우한 상점의 신상품, 위시리스트 가격 인하, 최근 본 상품도 확인할 수 있습니다. ‘商品来源与 BOOTH’ 권한이 필요합니다. |

<a name="sidebar-screenshots"></a>

<p align="center">
  <a href="docs/readme/booth-store.png"><img src="docs/readme/booth-store.png" width="950" alt="상단 탭에서 다섯 스토어를 전환합니다. BOOTH 상품 카드에는 라이브러리 일치 여부와 구매·선물 표시가 나타납니다."></a>
  <br><sub>상단 탭에서 다섯 스토어를 전환합니다. BOOTH 상품 카드에는 라이브러리 일치 여부와 구매·선물 표시가 나타납니다.</sub>
</p>

<details>
<summary>‘每日鸡蛋’에서 무료 에셋을 찾아 한 번에 추가하는 화면 보기</summary>

<p align="center">
  <a href="docs/readme/booth-free-items.png"><img src="docs/readme/booth-free-items.png" width="950" alt="날짜별로 전체 무료, 일부 무료, 인기 상품을 둘러보세요. 저장할 카테고리를 선택한 뒤 ‘一键入库’를 누르면 무료 파일이 라이브러리에 추가됩니다."></a>
  <br><sub>날짜별로 전체 무료, 일부 무료, 인기 상품을 둘러보세요. 저장할 카테고리를 선택한 뒤 ‘一键入库’를 누르면 무료 파일이 라이브러리에 추가됩니다.</sub>
</p>

</details>

<details>
<summary>‘照图找件’에서 참고 이미지를 파츠별로 나누고 후보를 비교하는 예시 보기</summary>

<p align="center">
  <a href="docs/readme/part-finder-overview.png"><img src="docs/readme/part-finder-overview.png" width="950" alt="참고 이미지 속 앞머리, 포니테일, 헤어 액세서리와 양쪽의 후보 에셋이 색상별 선으로 연결됩니다."></a>
  <br><sub>참고 이미지 속 앞머리, 포니테일, 헤어 액세서리와 양쪽의 후보 에셋이 색상별 선으로 연결됩니다.</sub>
</p>

<p align="center">
  <a href="docs/readme/part-finder-outfits.png"><img src="docs/readme/part-finder-outfits.png" width="950" alt="아래로 스크롤하면 BOOTH Lens가 찾은 의상과 하의를 비교할 수 있습니다. ‘库里有’는 이미 보유한 에셋입니다. ‘＋’를 눌러 조합 목록에 추가하세요."></a>
  <br><sub>아래로 스크롤하면 BOOTH Lens가 찾은 의상과 하의를 비교할 수 있습니다. ‘库里有’는 이미 보유한 에셋입니다. ‘＋’를 눌러 조합 목록에 추가하세요.</sub>
</p>

</details>

<details>
<summary>태그·상점·모델별 에셋 표 화면 펼치기</summary>

<p align="center">
  <a href="docs/readme/browse-tags.png"><img src="docs/readme/browse-tags.png" width="950" alt="크리스마스·겨울 같은 계절 태그와 인기 의상 태그가 함께 표시됩니다. 카드의 숫자는 보유 에셋 수입니다."></a>
  <br><sub>크리스마스·겨울 같은 계절 태그와 인기 의상 태그가 함께 표시됩니다. 카드의 숫자는 보유 에셋 수입니다.</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-shops.png"><img src="docs/readme/browse-shops.png" width="950" alt="상점별로 라이브러리에 있는 에셋 수와 태그, 대표 상품 표지를 볼 수 있습니다."></a>
  <br><sub>상점별로 라이브러리에 있는 에셋 수와 태그, 대표 상품 표지를 볼 수 있습니다.</sub>
</p>

<p align="center">
  <a href="docs/readme/browse-avatars.png"><img src="docs/readme/browse-avatars.png" width="950" alt="모델별 에셋 표는 행이 아바타, 열이 에셋 종류입니다. 아이리 행을 따라가면 의상·헤어·액세서리 수를 확인할 수 있습니다."></a>
  <br><sub>모델별 에셋 표는 행이 아바타, 열이 에셋 종류입니다. 아이리 행을 따라가면 의상·헤어·액세서리 수를 확인할 수 있습니다.</sub>
</p>

</details>

<a name="booth-to-unity"></a>

## BOOTH 구매 파일을 Unity 프로젝트로 가져오는 과정

1. **이미 있는 파일부터 확인하세요.** 아이리용과 마누카용 버전이 있는 의상을 예로 들면, ‘BOOTH 已购与免费鸡蛋’에서 내 BOOTH 계정을 연결하고 목록을 불러옵니다. 상품별 파일을 살펴보고 보유 파일을 연결합니다. 빠진 버전은 하나만 받거나 일괄로 대기열에 넣고 저장할 카테고리를 고릅니다. 라이브러리에 다운로드하려면 업로드 권한이 필요합니다.

2. **대상 프로젝트와 패키지를 고르세요.** Windows 앱의 의상 상세 화면에서 ‘导入到当前工程’을 누릅니다. 현재 프로젝트를 쓰거나 다른 VCC·ALCOM 프로젝트를 선택하세요. 읽어 낸 `.unitypackage`의 출처 압축 파일과 크기가 표시되고, 머티리얼 패키지와 먼저 가져올 패키지에는 표시가 붙습니다. 아이리용 의상과 필요한 공용 머티리얼만 선택할 수 있고, 가져오기 전에 프로젝트 백업도 가능합니다.

3. **의존성을 확인하고 Unity에서 마무리하세요.** 앱이 선택한 파일을 준비한 뒤 식별한 의존성과 프로젝트에 이미 있는 파일을 보여 줍니다. 설치 가능한 누락 플러그인은 개별적으로 설치를 승인하고 SDK 관련 안내는 프로젝트 관리에서 확인하세요. Unity에서 가져오기 창을 순서대로 확인하면 프로젝트 관리 화면에 가져온 기록이 남습니다.

<p align="center">
  <a href="docs/readme/booth-purchases.png"><img src="docs/readme/booth-purchases.png" width="950" alt="구매 목록에는 상품별 파일이 표시됩니다. 같은 의상의 아이리용, 마누카용 파일과 공용 머티리얼을 따로 받을 수 있습니다."></a>
  <br><sub>구매 목록에는 상품별 파일이 표시됩니다. 같은 의상의 아이리용, 마누카용 파일과 공용 머티리얼을 따로 받을 수 있습니다.</sub>
</p>

[BOOTH 구매 내역 안내(중국어)](GUIDE.md#浏览商店核对已购)

## Unity 플러그인과 AI 아바타 편집

Windows 앱의 ‘Unity 工程 → 管理’에서 대상 프로젝트에 **VRC 素材库工具**(`com.hazyshore.vrclib`)를 설치하거나 업데이트하세요. 컴파일 후 Unity에 ‘VRC 素材库’ 메뉴가 나타납니다. 에셋 상세 화면에서 ‘导入到当前工程’을 누르고 필요한 `.unitypackage`를 선택한 뒤 Unity에서 가져올 항목을 확인하세요.

| 내장 도구 | 기능 |
| --- | --- |
| 아바타 테스트 및 게시 (Avatar 测试与上传) | 씬에서 아바타를 선택해 Windows 로컬 테스트용으로 빌드하거나 VRChat SDK의 Builder에서 내용을 확인하고 게시할 수 있습니다. 원클릭 설치에는 Unity 2022.3 이상과 VRChat Avatars SDK 3.10.6부터 3.10.x까지의 정식 버전이 필요합니다. [사용 안내(중국어)](desktop/unity-plugin/com.hazyshore.avatar-builder/README.md) |
| 성능 검사 | 삼각형 수, 머티리얼 슬롯, 텍스처 메모리를 확인하고 해당 오브젝트를 선택할 수 있습니다. |
| 아바타 정보 갱신 | 현재 아바타의 메시, 머티리얼, 텍스처, 표정 파라미터와 PhysBone 정보를 데스크톱 보고서에 반영합니다. |
| 프로젝트 정리 | 씬의 의존성을 추적해 미사용 후보를 Project 창에 표시합니다. 보호 폴더를 지정하고 후보를 확인한 뒤 정리하며 백업에서 복원할 수 있습니다. |
| T 포즈 복구 | 몸의 본을 임포트 당시의 T 포즈나 A 포즈로 복구하거나 참조 모델의 자세를 적용합니다. |
| 동일 PhysBone 병합 | 의상, 헤어 또는 아바타에서 병합 후보를 미리 보고 선택한 항목의 최적화 설정을 생성합니다. VRChat Avatars SDK와 Avatar Optimizer가 필요합니다. |
| PhysBone 바람 효과 (PhysBone 风场) (Preview) | Unity Play 모드에서 풍향과 세기, 돌풍을 조절하며 머리카락과 치맛자락이 날리는 모습을 촬영할 수 있습니다. VRChat Avatars SDK와 Modular Avatar가 있으면 바람 효과를 아바타와 함께 업로드해 게임 내 표정 메뉴에서도 조절할 수 있습니다. |
| 로컬 MMD 플레이어 (MMD 本地播放器) (Preview) | Humanoid 아바타에서 댄스 VMD나 AnimationClip을 재생하고 카메라 VMD와 음악을 함께 사용할 수 있습니다. 재생 속도를 함께 바꾸거나 재생 위치를 옮기고 반복 재생할 수 있으며, Play 모드에서는 머리카락과 옷자락의 움직임을 확인할 수 있습니다. |
| 플러그인 중국어화 | 설치된 EreMorph, MochiFitter, Fuwa Shadow Shader, AvaPo!, Mesh Separator의 인터페이스를 중국어 간체로 전환하거나 원래 언어로 되돌립니다. |
| Animator 정보 | 기본 Animator 그래프에 애니메이션 클립, Blend Tree, 파라미터 유형과 Write Defaults 혼용 경고를 표시합니다. |
| 작업 공간 확장 | Project 폴더와 Hierarchy 오브젝트에 색상, 아이콘, 북마크를 지정합니다. 계층 안내선과 씬 선택기로 이동하고, Hierarchy에서 오브젝트를 바로 켜거나 끌 수 있습니다. |

<details>
<summary>다른 플러그인은 어디에서 추가하나요?</summary>

‘素材库插件’ 목록에는 내 라이브러리의 아바타용 또는 월드용 플러그인이 프로젝트 유형에 따라 표시됩니다. 여기서 검색해 가져오거나 ‘常用插件推荐’에서 필요한 서드파티 VPM 패키지를 골라 설치할 수 있습니다.

- 아바타용으로는 의상과 메뉴를 조립하는 **Modular Avatar**, 툰 셰이더 **lilToon**, 메시 최적화용 **Avatar Optimizer**, 제스처와 표정 테스트용 **Gesture Manager**, 토글과 애니메이션 제작용 **VRCFury**가 있습니다.
- 월드용 **AudioLink**는 음악에 맞춰 머티리얼과 효과를 움직이고, **VRWorld Toolkit**은 씬 설정 검사와 빌드를 돕습니다.

</details>

**AI로 아바타 편집하기.** 데스크톱 앱의 ‘AI 改模’에서 프로젝트를 선택하고 ‘AI 设置’에 사용할 서비스의 API 키를 입력하세요. ‘报错检查’로 Unity 컴파일 오류를 분석하고 수정 제안을 하나씩 확인한 뒤 스크립트에 적용할 수 있습니다. AI로 씬을 편집하려면 ‘让 AI 动手’의 안내에 따라 **AI 도구(AI 工具)**를 설치하거나 업데이트하세요. Unity에서 해당 프로젝트를 열고 컴파일이 끝날 때까지 기다리세요.

예를 들어 머리 장식을 가져온 뒤 “방금 가져온 머리 장식을 이 아바타의 머리에 달고 켜고 끌 수 있는 토글을 추가해 줘”라고 요청할 수 있습니다. ‘捏脸工作台’에서는 참고 이미지와 비교하면서 모델에 있는 블렌드셰이프로 이목구비를 조절할 수 있습니다. Unity에서 결과를 확인하고 씬을 저장하세요. 오류 분석에 필요한 로그와 스크립트는 선택한 AI 서비스로 전송됩니다.

[Unity 프로젝트 및 아바타 편집 가이드(중국어)](docs/unity-workflows.md)

## 코디 이미지

“이 코디에 어떤 에셋을 썼나요?”라는 질문에 아바타 사진 한 장으로 답할 수 있습니다. 사이드바에서 ‘搭配图’를 열고 사진을 끌어다 놓으세요. 이름, BOOTH 링크 또는 상품 번호로 의상과 헤어, 액세서리를 찾은 다음 상품 카드를 사진 주위에 배치하고 연결선 끝을 해당 부위로 드래그하세요.

<p align="center">
  <a href="docs/readme/outfit-board-polaroid.png"><img src="docs/readme/outfit-board-polaroid.png" width="950" alt="아바타 사진 주위에 즉석사진 스타일의 상품 카드를 배치한 코디 이미지"></a>
</p>

즉석사진 등 원하는 스타일을 골라 PNG로 내보낼 수 있습니다. ‘复制清单’을 누르면 부위, 에셋 이름, BOOTH 링크를 함께 복사해 게시글에 붙여 넣을 수 있습니다. 나중에 수정하려면 내보내기 전에 ‘附加底图和编辑数据’를 선택하세요. ‘导入搭配图’로 해당 PNG를 다시 열어 사진을 바꾸거나 카드를 옮길 수 있습니다.

<details>
<summary>에셋 선택 및 연결선 배치 화면 보기</summary>

왼쪽 라이브러리에서 에셋을 골라 사진 양옆에 카드를 배치한 화면

<p align="center">
  <a href="docs/readme/outfit-board-picker.png"><img src="docs/readme/outfit-board-picker.png" width="950" alt="왼쪽 라이브러리에서 에셋을 골라 사진 양옆에 카드를 배치한 화면"></a>
</p>

상품 카드의 연결선이 사진 속 머리 장식과 우산 등을 가리키는 화면

<p align="center">
  <a href="docs/readme/outfit-board-callouts.png"><img src="docs/readme/outfit-board-callouts.png" width="950" alt="상품 카드의 연결선이 사진 속 머리 장식과 우산 등을 가리키는 화면"></a>
</p>

</details>

## 빠른 시작

처음에는 기존 에셋 폴더 하나를 선택해 보세요. 스캔이 끝나면 평소 쓰는 아바타로 필터링하고 익숙한 의상 카드를 열어 표지, 호환 판정 근거, 상품 출처를 확인할 수 있습니다.

아래는 정식 버전 1.0.7 설치 방법입니다. Mac 앱이나 다섯 스토어를 사용하려면 [1.0.8 Preview 1](#preview-108)을 참고하세요. 미리보기 버전은 수동으로 업데이트하세요.

Windows 앱, fnOS용 FPK, Docker 이미지는 [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest)에서 받을 수 있습니다. 직접 [소스에서 빌드](#소스에서-빌드)할 수도 있습니다. 로그인하면 업데이트를 확인하며, 설정의 정보 화면(设置 → 关于)에서 직접 확인할 수도 있습니다. [업데이트 안내(중국어)](docs/app-updates.md)

### Windows x64에서 설치

데스크톱 버전 ZIP 파일의 압축을 모두 풀고 `vrc-library-desktop.exe`를 실행하세요. PC에 있는 에셋 폴더를 선택하거나 기존 라이브러리 서버에 연결하세요.

### fnOS에서 설치

fnOS 앱 센터에서 x86-64용 FPK를 수동으로 설치하세요. 에셋 폴더에 대한 접근 권한을 부여한 뒤 앱을 여세요. [fnOS 설치 안내(중국어)](GUIDE.md#安装)

### Docker로 설치

Linux x86-64 호스트에서 Docker Hub의 `hazyshore/vrc-library` 이미지를 받거나 릴리스 페이지의 이미지 아카이브를 가져오세요. 기본 포트는 `18891`입니다. [Docker Hub 이미지](https://hub.docker.com/r/hazyshore/vrc-library) · [설치 및 업데이트 안내(중국어)](website/install/docker.md)

## 소스에서 빌드

**직접 배포하고 유지보수하세요.** 서버, Windows 및 macOS 클라이언트, Unity 플러그인의 소스와 빌드 스크립트를 제공합니다. 프로젝트 자체 코드는 [MIT 라이선스](LICENSE)로 공개되어 직접 수정하고 빌드해 배포할 수 있습니다.

Go 1.24.6, Python 3, Pillow가 필요합니다. fnOS 패키지를 빌드할 때는 기본적으로 Node.js와 Edge 또는 Chrome으로 프런트엔드 테스트도 실행합니다. PowerShell에서 `-GoRoot`에 Go가 설치된 경로를 지정하세요.

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

Windows 앱은 `build/desktop/`에, FPK는 `dist/`에 생성됩니다. [전체 빌드 안내(중국어)](GUIDE.md#构建)

Apple Silicon Mac에 Go와 Xcode 명령줄 도구를 설치하고 `bash build-macos.sh`를 실행하세요. 앱과 ZIP은 `build/macos/`에 생성됩니다. [Mac 빌드 및 테스트 안내(중국어)](docs/macos-desktop.md)

## 추가 문서(중국어)

[스토어 연동](docs/multi-store.md) · [브라우저 확장 프로그램](extensions/vrc-library-browser/README.md) · [BOOTH 상점](docs/store-browser.md) · [바이두 넷디스크에서 가져오기](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [봇 HTTP API](native/static/docs/bot-api.md) · [변경 내역](CHANGELOG.md)

## 파트너

[BOOTH Lens](https://booth.catlee.fun/)를 개발한 [@sthsmall](https://github.com/sthsmall) 님께 특별히 감사드립니다. 「照图找件」에서는 BOOTH Lens API로 코디를 부위별로 나누고 이미지로 검색할 수 있습니다.

「每日鸡蛋」에서 [BOOTH Daily](https://loliice.github.io/booth-daily/) 데이터를 사용할 수 있도록 허락해 주신 焦糖可可 님께 감사드립니다. 무료 상품, 무료 버전이 있는 상품, 인기 상품을 둘러보고 클릭 한 번으로 무료 파일을 라이브러리에 추가할 수 있습니다.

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
