# Tether (테더)

**Tether** (`tether`)는 **Google Gemini**(웹, 데스크톱 앱, 모바일 앱)를 개인 **Tailscale** 네트워크를 통해 내 **Mac** 또는 **Windows PC**에 직접 연결해 주는 도구입니다.

> English guide: [`README.md`](README.md)

## 언제 사용하면 좋을까요?

기본적으로 Gemini는 클라우드에서만 동작하기 때문에 내 컴퓨터 안의 폴더를 보거나 프로그램을 직접 실행할 수 없고, 특히 외출 중에 스마트폰이나 다른 기기로 접속할 때는 컴퓨터 작업을 시키기 어렵습니다. Tether는 내 컴퓨터를 안전하게 연결해 이러한 제약을 해결합니다.

- **어디서나 내 컴퓨터의 파일 확인·정리:** 스마트폰, 태블릿, 노트북 어디서든 Gemini에게 내 Mac이나 Windows PC 폴더 안의 문서를 찾아 읽고 요약하거나, 새 파일을 만들고 정리하도록 요청할 수 있습니다.
- **내 컴퓨터에서 직접 작업 실행:** 제한된 클라우드 가상환경이 아니라, 내 컴퓨터 환경에서 직접 명령이나 스크립트를 실행하고 결과를 받아볼 수 있습니다.
- **로컬 작업 세션 확인:** 컴퓨터에서 **Herdr Desktop**을 사용 중이라면 현재 작업 화면을 방해하지 않고 백그라운드 터미널의 진행 상황을 확인하거나 추가 지시를 보낼 수 있습니다.
- **기본 잠금 보안:** 초기 설정에서 **직접 허용한 폴더만** 접근할 수 있습니다. 또한 Gemini 연결 승인 창은 평소에 완전히 잠겨 있으며, 내가 직접 터미널에서 10분 동안만 열고 설정한 비밀번호를 입력해야만 연결됩니다.

## 시작하기 전에 필요한 것

1. **Mac 또는 Windows PC:**
   - **macOS:** Apple Silicon (`M1` / `M2` / `M3` / `M4`)
   - **Windows 10 또는 11:** `ARM64` 또는 `64비트 x64` (WSL 설치 없이 윈도우에서 바로 실행됩니다)
2. **Tailscale 설치 및 로그인:**
   - 연결할 컴퓨터에 Tailscale을 설치하고 로그인한 뒤, Tailscale 관리자 설정에서 **MagicDNS**와 **Funnel**을 켜 두세요(공유기 포트포워딩 없이도 Gemini가 내 컴퓨터에 안전하게 접속할 수 있는 전용 HTTPS 주소를 만들어 줍니다).
3. **Google Gemini 유료 계정:**
   - Gemini 설정에서 **`+ 맞춤`(`+ Custom`)** 연결된 앱 추가 기능을 지원하는 플랜이 필요합니다.

*(선택 사항: 컴퓨터에서 백그라운드 AI 터미널을 함께 제어하려면 **Herdr Desktop**을 설치해 사용할 수 있습니다.)*

## 1단계. Tether 설치하기

운영체제에 맞는 최신 릴리즈 압축 파일(Mac은 `tether-v<버전>-darwin-arm64.tar.gz`, Windows는 `tether-v<버전>-windows-amd64.zip` 또는 `arm64.zip`)을 내려받아 압축을 풀고 실행 파일을 등록합니다.

**macOS (터미널 앱 실행):**

```bash
mkdir -p ~/.local/bin
tar -xzf tether-v0.1.1-darwin-arm64.tar.gz
install -m 0755 tether-v0.1.1-darwin-arm64/tether ~/.local/bin/tether
export PATH="$HOME/.local/bin:$PATH"
tether version
```

**Windows (PowerShell 실행):**

```powershell
New-Item -ItemType Directory -Force "$env:USERPROFILE\.local\bin" | Out-Null
Expand-Archive -Force .\tether-v0.1.1-windows-amd64.zip -DestinationPath .\tether-extract
Copy-Item -Force .\tether-extract\tether-v0.1.1-windows-amd64\tether.exe "$env:USERPROFILE\.local\bin\tether.exe"
$env:PATH = "$env:USERPROFILE\.local\bin;$env:PATH"
tether.exe version
```

*(ARM64 기반 Windows 기기라면 `tether-v0.1.1-windows-arm64.zip`을 사용하세요.)*

## 2단계. 초기 설정하기 (`tether init`)

터미널(Mac) 또는 PowerShell(Windows)에서 아래 명령어를 입력합니다.

```bash
tether init
```

화면에 나오는 4가지 질문에 순서대로 답하면 설정과 실행이 한 번에 끝납니다.

1. **`[1/4]` 공유할 작업 폴더 (`Workspace Roots`):**
   - Gemini가 접근해도 되는 폴더 경로를 입력합니다(예: Mac은 `~/Documents/Work`, Windows는 `C:\Users\사용자이름\Work`). 경로를 일부만 치고 **`Tab` 키**를 누르면 폴더 이름이 자동 완성됩니다.
   - 여러 폴더를 하나씩 추가할 수 있으며, 모두 추가했다면 빈 줄에서 **`Enter`**를 누릅니다.
   - *보안 안내:* 개인 인증서나 시스템 파일 보호를 위해 사용자 홈 폴더 전체나 드라이브 전체(`C:\`, `/`)는 등록할 수 없습니다. 작업용 하위 폴더를 지정해 주세요.
2. **`[2/4]` Tailscale Funnel 포트 및 주소:**
   - Tether가 사용 가능한 포트(보통 **`8443`**)와 내 Tailscale 주소를 자동으로 찾아 보여줍니다. **`Enter`**를 두 번 눌러 기본값을 그대로 수락하면 됩니다.
3. **`[3/4]` 선택 플러그인 경로:**
   - 일반 단독 사용자는 **`-`** 를 입력하고 **`Enter`**를 눌러 건너뜁니다(기본값이 비어 있다면 그냥 `Enter`).
4. **`[4/4]` 연결 승인용 비밀번호 (`OAuth Pairing Password`):**
   - **12자 이상**(대문자, 소문자, 숫자, 특수문자 각 1개 이상 포함)의 비밀번호를 만들고 한 번 더 입력해 확인합니다.
   - **이 비밀번호를 꼭 기억해 두세요** — 바로 다음 3단계에서 브라우저 승인 화면에 입력하게 됩니다.

마지막으로 저장 확인과 컴퓨터 로그인 시 자동 시작 질문에 **`Enter`**(`Y`)를 누르면 백그라운드 실행과 Tailscale Funnel 연결까지 자동으로 완료됩니다.

**잠깐! 터미널 창을 닫지 마세요.** `tether init` 맨 마지막 줄에 **`/mcp`로 끝나는 내 전용 서버 주소**(`<your-tailscale-funnel-origin-on-8443>/mcp`)가 출력됩니다. 3단계에서 바로 복사해 사용합니다.

## 3단계. Gemini와 연결하기 (순서가 매우 중요합니다!)

> **꼭 기억하세요 — 순서와 10분 제한!**
> 1. Gemini 설정 창에서 **먼저 '다음 / 연결' 버튼을 누르지 마세요.** 반드시 아래 순서대로 터미널에서 `tether oauth` 명령어 2개를 먼저 실행해 비밀번호 입력 대기 상태를 열어 두어야 합니다.
> 2. `tether oauth pair`를 실행하면 **딱 10분 동안만** 비밀번호 입력창이 열립니다. 열어 두고 10분이 지나지 않도록 바로 이어서 완료해 주세요.

### 3-1. Gemini 설정 창 열고 Redirect URI 복사하기 (아직 연결 버튼 누르지 않기!)

1. 브라우저에서 **Google Gemini**를 열고 **설정 → 연결된 앱(`Connected Apps`)**으로 이동합니다.
2. **`+ 맞춤`(`+ Custom`)** 버튼을 클릭합니다.
3. **서버 URL** 칸에 2단계 마지막에 출력된 `<your-tailscale-funnel-origin-on-8443>/mcp` 주소를 붙여넣습니다.
4. 아래 **추가 설정(`Additional settings`)**을 펼쳐 Google이 생성해 준 **Redirect URI**를 복사합니다.
5. **여기서 잠깐 멈추세요! Gemini 팝업 창은 닫지 말고 그대로 둔 채, 아직 '다음 / 연결' 버튼을 누르지 마세요.**

### 3-2. 컴퓨터 터미널에서 OAuth 명령어 2개 순서대로 실행하기

터미널(또는 PowerShell)로 돌아와서 아래 두 명령어를 **순서대로** 실행합니다.

1. **방금 복사한 Redirect URI를 등록해 `Client ID`와 `Client Secret` 발급받기:**
   ```bash
   tether oauth init-client --redirect-uri "<복사한-Redirect-URI-붙여넣기>"
   ```
   화면에 출력된 **`Client ID`**와 **`Client Secret`**을 확인합니다.
2. **지금부터 10분 동안 비밀번호를 받을 준비 열기:**
   ```bash
   tether oauth pair
   ```

### 3-3. Gemini 창으로 돌아가 승인 및 비밀번호 입력하기 (10분 이내)

1. 터미널에 출력된 **`Client ID`**와 **`Client Secret`**을 복사해 열어 두었던 Gemini 팝업 창에 각각 붙여넣습니다.
2. **이제** Gemini 창에서 **다음 / 연결(`Next` / `Connect`)** 버튼을 누릅니다.
3. 새 브라우저 화면으로 **Tether 비밀번호 입력 페이지**가 열립니다. 2단계(`tether init`)에서 설정했던 **내 Tether 비밀번호**를 입력하고 승인하면 연결이 완료됩니다!

### 연결 중 자주 겪는 상황 해결법

- **`403` 또는 `PAIRING_WINDOW_CLOSED` 화면이 뜨는 경우:** 터미널에서 `tether oauth pair`를 실행하기 전에 Gemini 버튼을 먼저 눌렀거나, `tether oauth pair`를 실행한 뒤 **10분**이 지나 자동으로 다시 잠긴 상태입니다. 터미널에서 `tether oauth pair`만 다시 한 번 실행한 뒤 Gemini에서 바로 연결을 눌러 주세요.
- **설정한 비밀번호를 잊어버린 경우:** 터미널에서 `tether oauth set-password`를 실행하면 재시작 없이 새 비밀번호로 즉시 바꿀 수 있습니다. 바꾼 뒤 `tether oauth pair`를 실행하고 연결하세요.

## 4단계. Gemini에서 간단히 사용하는 법

별도의 추가 스킬 설치나 복잡한 명령어를 외울 필요가 없습니다. 연결만 되어 있으면 필요한 기능이 자동으로 동작합니다.

1. Gemini(웹, 데스크톱 앱, 스마트폰 앱) 채팅창에서 입력창 아래 **도구(`+`)** 메뉴를 눌러 **Tether**가 켜져 있는지 확인합니다.
2. 새 대화를 시작할 때 **첫 문장 맨 앞에 `Tether: `(콜론과 띄어쓰기 한 칸)**를 붙여 요청하세요(`"Tether로..."`처럼 조사를 붙여 쓰기보다 `"Tether: ..."`로 띄어 쓰는 것이 가장 정확하게 연결됩니다).
   - `"Tether: 내 컴퓨터에서 접근 가능한 폴더 목록 보여줘"`
   - `"Tether: 작업 폴더에 있는 회의록 파일 읽고 핵심 할 일만 요약해줘"`
   - `"Tether: 내 프로젝트 폴더 안의 문서들을 날짜별로 깔끔하게 정리해줘"`
3. 같은 대화방에서 첫 질문이 한 번 연결된 뒤에는 두 번째 메시지부터 `Tether: `를 반복하지 않고 평소처럼 자연스럽게 대화하셔도 됩니다.

*(참고 — macOS용 Gemini 데스크톱 앱 사용자: 데스크톱 앱 자체에 직접 연결한 로컬 폴더의 단순 파일 읽기·수정은 Tether 없이도 바로 동작합니다. Windows, 웹, 모바일에서 접속하거나 내 컴퓨터에서 직접 작업·프로그램을 실행하고 싶을 때 `Tether: `로 시작해 보세요.)*

## 설정 변경 및 기본 관리 명령어

폴더를 추가하거나 상태를 확인하고 싶을 때 터미널(Mac) 또는 PowerShell(Windows)에서 아래 명령어만 쓰면 됩니다.

| 하고 싶은 작업 | 실행할 명령어 |
| --- | --- |
| 공유 폴더 추가·변경 또는 포트 다시 설정하기 | `tether init` |
| Tether가 정상 실행 중인지 상태 점검하기 | `tether doctor` |
| 연결 승인용 비밀번호 변경하기 | `tether oauth set-password` |
| Gemini 연결 즉시 차단하기 (발급된 인증 토큰 폐기) | `tether oauth revoke` |
| 백그라운드 Tether 서비스 다시 시작하기 | `tether daemon restart` |
| Tether 완전히 중지하고 로그인 자동 시작 해제하기 | `tether daemon uninstall --funnel-off` |

## 개발자 및 고급 문서 안내

소스 코드 직접 빌드, 자동화 테스트 실행, 전체 CLI 및 설정 파일 상세 명세, 장애 복구 런북, 고급 멀티 에이전트 생태계 연동 가이드는 [`docs/README.md`](docs/README.md) 및 [`TESTING.md`](TESTING.md)에서 확인할 수 있습니다.

## 라이선스

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
