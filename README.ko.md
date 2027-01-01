# Tether (테더)

**Tether** (`tether`)는 **Tailscale Funnel** 기반의 원격 MCP(`Streamable HTTP`) 및 로컬 Unix 도메인 소켓(`UDS`)으로 **Gemini Web, Desktop, Mobile**을 실제 macOS 호스트 환경, 단일 **`herdr-core` (`hc 0.1.23+`, `Herdr.app` / Herdr Mobile)** 런타임, **Aquarium** 워크플로, 5-Mode **`Sorage`** 오케스트레이션, 그리고 다중 세션 실시간 토론방(**Rendezvous `room`**)에 연결하는 Go(`1.27.5+`) 데몬 및 CLI입니다.

Gemini의 로컬 샌드박스 제약을 없애면서도 단일 소유자 OAuth 2.1 보안, `realpath` 기반 디렉터리 격리, 라벨 기반 `herdr-core` 소유권 보호, `airlock.sock` 제어권 확인, Aquarium `task-commit` 커밋 가드를 유지합니다.

> 영문 정본 개요: [`README.md`](README.md) | 메인테이너 문서 인덱스: [`docs/README.md`](docs/README.md)

## 핵심 특징

- **No-Sandbox 호스트 실행 & 2단계 디렉터리 지정:** 실제 macOS 사용자 세션(로그인 `PATH`, `mise` 심볼릭 경로, `~/.local/bin` 다음의 `~/go/bin` 포함)에서 동작하며, `workspace_roots` `realpath` 격리 경계 안에서 짧은 프로젝트 별칭(`workspace_list`)이나 경로로 파일 읽기·편집(`fs_read`, `fs_edit`)과 단발 명령(`term_exec`)을 수행합니다.
- **단일 `herdr-core` (`hc 0.1.23+`) 제어 & `[C]` 비포커스 연동:** 비기동 `AF_UNIX` 준비 점검, `[C] <role>-<id>` / `c-<role>-<id>` 이중 명명, `default` 세션의 `Herdr.app` Space/Tab 비포커스 편입, 라벨 전용(`subagent_pane=1`, `owner=tether`) 노출·소유권 격리, `HERDR_PANE_BLOCKED` 보호, `airlock.sock` `TAKEOVER_LOCKED` 자문 확인을 제공합니다.
- **Aquarium 하이브리드 실행 & 5-Mode `Sorage` 오케스트레이션:** 설치된 Aquarium `SKILL.md` 및 `references/*.md`를 실시간 로드(`aquarium_load` — `$aquarium:` 접두사·`ref_path: "SKILL.md"` 정규화 및 `available_refs` 목록 자동 반환 지원)하고 `term_exec` 내부에서 로드맵 직접 `git commit`을 차단하며, Mode 1 직접 실행(`gaori --json`, `<= 25s` / `timeout_sec: 30`), Mode 2 Level-1 `Sorage Channel` 위임(`[C] co-<id>`), Mode 3 다중 프로젝트 `Sorage Exchange`(`[C] ex-<short8>`), Mode 4 비동기 Handoff/Project Memo(`workspace: "architect"`), Mode 5 실시간 Rendezvous `room` 토론을 지원합니다.
- **실시간 랑데부 토론방 (`Room` — Gemini ↔ Gemini 및 Gemini ↔ 호스트 AI):** 25초 하트비트 롱폴링, `readOnlyHint: true` 자동 턴 교대, `max_rounds` 상한을 갖춘 `room` 브로커와 로컬 UDS 기반 `tether room` CLI(`$use-tether`)를 통해 두 Gemini 세션 간 토론이나 호스트 AI와의 실시간 다중 라운드 토론을 중계합니다.
- **대화형 `tether init`, macOS `launchd` 자동 시작 & 관리형 Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** 순수 Go `Tab` 디렉터리 자동 완성 기반 복수 `workspace_roots` 설정, 마스킹된 OAuth 페어링 비밀번호 설정(최소 12자·대/소문자·숫자·특수문자, `PBKDF2-HMAC-SHA256` 파생키 저장), 재실행 시 기존 값 유지/변경 인터뷰, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` 부팅·로그인 자동 실행, `Gul`(`:443`) 충돌을 막는 안전한 Funnel 포트 자동 연결·변경(`443`/`8443`/`10000`)을 제공하며, 10분 `tether oauth pair` 시간 외에는 `/oauth/authorize`를 잠금(`403`) 상태로 유지합니다.
- **`tide v0.1.1` (`TIDE-CLI` / `TIDE-1`, `ADR-0006`) 네이티브 호환 (`0` 로컬 STDIO MCP):** `version`(`surfaces.cli` Read-Only / Write 및 `state_scopes`를 포함한 7-surface `tide.contract/v1`), 무쓰기 `doctor`(`service_state: "running" | "stopped"`), `config`, `clean`, `daemon` 및 `skills/use-tether`(`tide-tree-sha256/v1`)를 제공하며, 로컬 코딩 하네스의 MCP 토큰 예산을 소모하지 않도록 `surfaces.mcp.supported: false`를 선언합니다.

## 설치 및 빠른 시작

**사전 준비:** Apple Silicon macOS (`darwin/arm64`), Go `1.27.5+`, Tailscale 로그인 및 Funnel 활성화, (선택) `herdr-core` (`hc 0.1.23+` / `Herdr.app`), `airlock`, `gaori`, `sorage`.

### 1. 바이너리 및 페어 스킬 로컬 설치

```bash
make build
install -m 0755 ./bin/tether ~/.local/bin/tether
rm -rf ~/.agents/skills/use-tether && cp -R skills/use-tether ~/.agents/skills/use-tether
tether version
```

### 2. 대화형 초기 설정 (`tether init`), `launchd` 자동 시작 및 Funnel 개방

```bash
tether init
```

`tether init`은 4단계 안내로 설정 파일 생성부터 페어링 비밀번호 설정, `launchd` 자동 실행, Tailscale Funnel 연결까지 처리합니다.

1. **복수 `workspace_roots` 디렉터리 설정 (`<Tab>` 경로 자동 완성):** 경로 앞부분(`~/` 지원)을 입력하고 `<Tab>`을 누르면 디렉터리를 자동 완성하거나 후보 폴더를 보여 줍니다. 프로젝트 상위 폴더를 하나 이상 추가한 뒤(하위 Git 저장소 개수 표시, `$HOME`·`~/.ssh`·`<TETHER_HOME>` 등 민감 경로 차단) 빈 줄에서 `Enter`를 누르면 끝납니다.
2. **Tailscale Funnel 포트 선택 (`443`, `8443`, `10000`):** `tailscale status --json`과 `tailscale funnel status --json`을 조회해 MagicDNS 도메인과 사용 중인 포트를 확인합니다. `Gul` 등 다른 로컬 서비스가 쓰는 포트(`:443` 등)는 보호 대상으로 차단(`FUNNEL_PORT_IN_USE`)되며, 비어 있는 포트(`8443` 기본값 또는 `10000`)와 제안된 `public_base_url`을 확정합니다.
3. **Aquarium 플러그인 경로:** 자동 감지된 `aquarium` 플러그인 경로를 `Enter`로 수락하거나 `<Tab>` 자동 완성으로 직접 지정합니다(생략 시 `-` 입력).
4. **OAuth 페어링 비밀번호 설정:** 최소 12자 이상(대문자·소문자·숫자·특수문자 포함)의 비밀번호를 마스킹 입력합니다. `~/.root-kernel/tether/oauth/password.json`(`0600`)에는 평문이 아닌 솔트 기반 `PBKDF2-HMAC-SHA256`(`210,000`회) 파생키만 저장됩니다.

`~/.root-kernel/tether/config.yaml`(`0600`) 저장 후 `[Y/n]`에서 `Enter`를 누르면 **`~/Library/LaunchAgents/xyz.rootkernel.tether.plist`**(`RunAtLoad` + `KeepAlive`, `mise`·`~/go/bin`·Homebrew `PATH` 포함)를 등록하고 `tailscale funnel --bg --https=<funnel_port> <listen_port>`까지 실행합니다.

*(이전 버전에서 업그레이드하는 경우: 기존 `config.yaml`에 남은 `default_runtime`, `tui_session` 키는 오류 없이 무시됩니다. 기존 LaunchAgent plist `PATH`에 `~/go/bin`을 반영하려면 `tether daemon install`을 한 번 다시 실행하세요.)*

### 3. Gemini Web / Desktop / Mobile (`+ 맞춤` / `+ Custom`) 연결

1. Gemini **설정 → 연결된 앱(`Cloud MCP`)**에서 **`+ 맞춤`(`+ Custom`)**을 클릭하고, `tether init` 마지막에 출력된 `<your-tailscale-funnel-origin-on-8443>/mcp`를 MCP 서버 URL에 입력한 뒤 **추가 설정**을 펼쳐 Google이 생성한 OAuth Redirect URI를 복사합니다.
2. Mac 터미널에서 단일 소유자 OAuth 2.1 클라이언트를 등록하고 10분(`<= 600s`, 데몬 재시작 후에도 유지됨) 페어링 창을 엽니다.
   ```bash
   tether oauth init-client --redirect-uri "<복사한-google-redirect-uri>"
   tether oauth pair
   ```
3. 출력된 `Client ID`와 `Client Secret`을 Gemini 창에 붙여넣고 다음 단계로 이동한 뒤, 브라우저 승인 화면(`/oauth/authorize`)에 설정해 둔 **Tether 페어링 비밀번호**를 입력하면 연결이 완료됩니다(비밀번호는 브라우저 내부 WebCrypto `PBKDF2-HMAC-SHA256` + 일회용 `HMAC-SHA256` 챌린지 서명으로 변환되어 전송되므로 평문이 네트워크로 전송되지 않으며, `tether oauth pair` 10분 활성 시간 외에는 항상 `403` 잠금 상태를 유지합니다).

### 4. 설정 변경, Funnel 포트 전환 및 일상 운영

- **기존 설정 확인·수정 및 자동 재시작:**
  ```bash
  tether init
  ```
  이미 설정된 환경에서 `tether init`을 다시 실행하면 각 항목의 현재 값을 보여주고 변경 여부(`[y/N]`)만 묻습니다. 데몬 실행 중 설정이 바뀌면 `tether daemon restart`(`launchd` 환경에서는 `launchctl kickstart -k`)와 Tailscale Funnel 재동기화까지 자동으로 수행합니다.
- **Funnel 포트 즉시 변경 (`8443` ↔ `10000`) 및 데몬·토큰 관리:**
  ```bash
  tether daemon restart --funnel-port 10000   # 기존 tether Funnel 포트만 끄고 새 포트로 전환 (Gul :443 보존)
  tether daemon status                        # UDS 소켓, PID, 실행 상태 조회
  tether doctor                               # 무쓰기 TIDE-1 상태 및 0700/0600 권한 점검
  tether oauth set-password                   # OAuth 페어링 비밀번호 언제든 변경 (데몬 재시작 불필요)
  tether oauth status                         # OAuth 클라이언트·비밀번호 설정 여부·페어링 창·활성 토큰 확인
  tether oauth revoke                         # 발급된 모든 Access / Refresh 토큰 즉시 폐기
  tether daemon install                       # macOS LaunchAgent (xyz.rootkernel.tether) 재설치/재적재
  tether daemon uninstall --funnel-off        # LaunchAgent 해제, plist 삭제, 데몬 중지 및 tether Funnel 종료
  ```
- **선택 사항 — Sorage Handoff & Memo용 `architect` 전용 워크스페이스 등록:**
  ```bash
  mkdir -p <workspace_root>/architect && git -C <workspace_root>/architect init
  sorage project add --name "Architect" --slug architect --dir <workspace_root>/architect
  ```
  `workspace_roots` 중 한 곳에 Git 초기화된 `architect` 폴더를 등록하면 Gemini가 `workspace: "architect"` 별칭으로 로컬 코딩 에이전트들과 `sorage` Handoff 및 Project Memo를 주고받을 수 있습니다. 상세 장애 조치 및 긴급 차단 절차는 [`docs/ops/daemon-funnel-and-oauth-runbook.md`](docs/ops/daemon-funnel-and-oauth-runbook.md)를 참조하세요.
- **Gemini Web & App 고속 로딩, `"Tether: "` 선두 호출 규칙 및 메타데이터 갱신:** Tether는 공개 바이너리의 글로벌 호환성을 위해 `16 KiB` `tools/list` 메타데이터 예산 안에서 순수 영문 기반의 표준 MCP `serverInfo.title`, `<= 400`자 `instructions`, 최상위 `Tool.title`, 마침표 절단 없는 `"Tether: ..."` 전진 배치 설명을 제공합니다(최종 즉시/지연 로딩 결정은 Gemini 클라이언트 정책이 소유). 맥용 Gemini 데스크톱 앱에서 외부 CLI·Git·셸 없이 연결된 로컬 폴더(Connected Folders) 권한만으로 끝나는 단순 파일·문서 조회 및 수정은 Tether 없이 바로 수행되며, CLI·Git·셸·허더·실시간 토론방 작업이나 웹·모바일·외출 원격 접속 시에는 한국어 대화의 **첫 턴 문장 맨 앞에 `"Tether: ..."`(콜론 또는 공백 분리, 예: `"Tether: 로컬 레포 확인해줘"`, `"Tether 로 진행해줘"`, 조사 결합 `"Tether로 ..."` 지양)**를 붙여 시작하세요. 첫 턴에 12개 전체 도구가 한 번에 언락되면 2번째 턴부터는 `"커밋해줘"`, `"리뷰어 닫아줘"` 같은 짧은 순수 한글 명령도 그대로 실행됩니다. 함께 채팅 도구 서랍 활성 상태 확인, 미사용 Connected Apps 정리, [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template)의 영문 정본 `tether-aquarium` 스킬 + 아래 한국어 호출 보조 스킬(`tether-aquarium-ko`) 2종 설치, `xyz.rootkernel.tether`(`launchd`) 상시 실행 유지를 적용하고, `tether` 업그레이드 후에는 Gemini **설정 → 연결된 앱**에서 커스텀 앱을 껐다 켜거나 다시 저장해 캐시된 MCP 메타데이터를 갱신하세요.

### 5. 선택 사항 — 한국어 호출 전용 경량 컴패니언 스킬 (`tether-aquarium-ko`)

5-Mode 실행 규칙은 영문 정본 [`tether-aquarium`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template) 한 곳에만 두고(규칙 중복·드리프트 `0`), 한국어 사용자는 아래 경량 **`tether-aquarium-ko`** 스킬을 추가로 등록해 한국어 트리거 매칭, Turn-1 정본 동시 로드, 연결된 로컬 폴더(Connected Folder) 단순 수정 허용 경계, 외부 도구·CLI 작업 시 `"Tether: "` 선두 호출 안내만 위임할 수 있습니다.

```markdown
---
name: tether-aquarium-ko
description: 한국어 로컬 Mac/macOS Git 저장소/레포, 터미널/셸, 커밋/스테이징/푸시/테스트, 매트릭스/동기화/릴리즈, 아쿠아리움/가오리/물개/소라게/산호/돌고래/해파리/해룡/굴/불가사리/시차트/에어록/포드웨이, 허더 리뷰어/워커 터미널, 실시간 토론방 요청 및 "Tether:", "Tether로", "Tether가", "Tether를", "Tether에서", "테더", "테더로" 표현 시 사용하는 Tether 한국어 호출 보조 스킬. 트리거 시 Turn 1의 단일 lookup_skills 호출에서 영문 정본 tether-aquarium 스킬(및 라우팅된 경우 Tether 커넥터 스킬)과 함께 동시 로드하며, Tether 미라우팅 시 연결된 로컬 폴더(Connected Folder) 권한만으로 가능한 단순 파일/문서 읽기·수정은 바로 수행하고 CLI·Git·셸·허더·토론방 등 외부 도구 작업만 "Tether: " 재요청을 안내함.
---
# tether-aquarium-ko

영문 정본 `tether-aquarium` 스킬의 실행 규칙을 복제하지 않고 참조하면서, 한국어 프롬프트의 트리거 매칭, 로컬 연결 폴더(Connected Folder) 단순 수정 허용 경계, 조사 분리 호출 규칙만 담당하는 경량 컴패니언 스킬이다.

## When to Use

- 사용자가 `"Tether:"`, `"Tether로"`, `"Tether가"`, `"Tether를"`, `"Tether에서"`, `"테더"`, `"테더로"` 또는 한국어로 로컬 Mac 저장소 작업, 터미널 명령, Git 커밋/푸시, 테스트 실행을 요청할 때
- 가오리, 물개, 소라게, 산호, 돌고래, 해파리, 해룡, 굴, 불가사리, 시차트, 에어록, 포드웨이, 아쿠아리움 워크플로 또는 매트릭스/문서 동기화를 한국어로 지시할 때
- 허더(Herdr) 리뷰어/워커 터미널 제어나 실시간 토론방(Rendezvous room) 진행을 한국어로 요청할 때

## Steps

1. **Turn-1 정본 및 라우팅된 도구 동시 로드:** 이 스킬이 선택되면 추가 턴 지연을 막기 위해 Turn 1의 동일한 `lookup_skills` 호출에서 영문 정본 `tether-aquarium` 스킬(및 현재 턴에 Tether가 라우팅된 경우 Tether 커넥터 스킬 또는 `expand_tools` 일괄 확장)을 한 번에 동시 로드한다.

2. **실행 및 보안 규칙의 정본 위임:** 워크스페이스 격리, 5-Mode 오케스트레이션(Direct, Sorage Channel, Exchange, Handoff/Memo, Room), 2단계 승인 출처 표기, `gaori` 테스트 실행, 커밋 게이트 등 모든 실행 규칙은 `tether-aquarium` 정본을 그대로 따른다.

3. **계층형 로컬 접근 경계 (단순 파일 수정 허용 vs 도구·CLI `"Tether: "` 요청):**
   - **Tether 라우팅 턴:** 현재 턴에 Tether 원격 MCP 도구가 선언되어 있거나 확장 가능하면 `tether-aquarium` 정본에 따라 Tether 도구를 우선 사용한다.
   - **Tether 미라우팅 턴 — 단순 로컬 파일/문서 읽기·검색·수정 (Tether 없이 즉시 수행):** 맥 Gemini 앱의 연결된 폴더 파일 도구(`client:connect_folders`, `client:find_folders`, `client:list_dir`, `client:find_by_name`, `client:grep_search`, `client:view_file`, `client:write_to_file`, `client:replace_file_content`, `client:multi_replace_file_content`)를 사용할 수 있고, 요청이 외부 CLI·Git·셸 실행 없이 로컬 저장소 파일/문서 조회나 수정만으로 완결된다면 `"Tether: "`를 요구하지 말고 연결된 폴더 파일 도구로 바로 처리한다.
   - **Tether 미라우팅 턴 — 외부 도구·Git·셸·허더·원격 작업 (`"Tether: "` 1문장 안내):** Git 상태/커밋/푸시(`$aquarium:task-commit`), 아쿠아리움 스킬 및 생태계 CLI(`aquarium_load`, `gaori`, `mulgae`, `tide`, `seachart`, `sanho`, `podway`, `airlock`, `sorage`, `dolgorae`, `haepari`, `haeryong`, `gul`, 다중 레포 실시간 Git 동기화), 빌드·테스트·데몬·SSH 등 호스트 셸 명령, 허더(`hc`) 터미널, 실시간 토론방(`room`), 또는 연결된 폴더 도구가 없는 환경(웹·모바일·외부 원격 접속)일 때만 즉시 멈추고 문장 맨 앞에 `"Tether: "`(콜론 또는 공백 분리, 조사 결합 `"Tether로"` 금지)를 붙여 다시 보내 달라고 한 문장으로 안내한다. 이때 클라우드 VM 샌드박스(`/working_dir`)나 격리된 `client:run_command`로 우회하지 않으며, OAuth·데몬 끊김이나 대화 압축 탓으로 오진하지 않는다.

4. **후속 제안 및 번호 선택지 접두사:** Tether가 필요한 다음 단계 예시나 번호 선택지를 안내할 때는 단일 숫자(`"1"`, `"2"`) 대신 `"Tether: 1"` 또는 `"Tether: <명령>"`처럼 맨 앞에 `"Tether: "`를 붙인 예시를 제시한다.

## Gotchas

- 영문 단어 뒤에 한국어 조사를 공백 없이 붙여 쓰면(`"Tether로 진행해줘"`) 영문 단어 경계 매칭이 누락될 수 있으므로 Tether 호출이 필요한 작업에서는 항상 `"Tether: 진행해줘"` 또는 `"Tether 로 진행해줘"` 형식을 사용한다.
- 이 스킬에 5-Mode 실행 절차를 중복 기술하지 않고 항상 `tether-aquarium`을 단일 정본(SSOT)으로 유지한다.
```

### 6. 선택 사항 — Standalone 사용자용 한국어 호출 보조 스킬 (`tether-host-ko`)

Aquarium 없이 **Standalone(11-도구)** 프로파일로 Tether를 사용하는 경우 Gemini User Skill을 하나도 설치하지 않아도 기본 `ServerInstructions`만으로 바로 동작합니다. 한국어 프롬프트에서 `"Tether: "` 선두 호출과 Turn-1 일괄 언락을 보조하고 싶다면 영문 정본 [`tether-host`](README.md#5-optional--standalone-gemini-user-skill-template-tether-host)와 아래 **`tether-host-ko`** 컴패니언 스킬을 함께 등록하세요.

> **`tether-aquarium` / `tether-aquarium-ko`와 상호 배타적:** 같은 Gemini 계정에서 `tether-host` / `tether-host-ko`와 `tether-aquarium` / `tether-aquarium-ko`를 절대 동시에 활성화하지 마세요. Standalone(11-도구) 환경에서는 `tether-host`(+ 선택 `tether-host-ko`)만, Aquarium(12-도구) 환경에서는 `tether-aquarium`(+ 선택 `tether-aquarium-ko`)만 활성화합니다.

```markdown
---
name: tether-host-ko
description: Standalone 환경에서 한국어 로컬 Git 저장소/레포, 터미널/셸, 커밋/푸시/빌드/테스트, 허더(Herdr) 워커/리뷰어 터미널, 실시간 토론방 요청 및 "Tether:", "Tether로", "Tether가", "Tether를", "Tether에서", "테더", "테더로" 표현 시 사용하는 Tether 한국어 호출 보조 스킬. 트리거 시 Turn 1의 단일 lookup_skills 호출에서 영문 정본 tether-host 스킬(및 라우팅된 경우 Tether 커넥터 스킬)과 함께 동시 로드하며, Tether 미라우팅 시 연결된 로컬 폴더(Connected Folder) 권한만으로 가능한 단순 파일/문서 읽기·수정은 바로 수행하고 CLI·Git·셸·허더·토론방 등 외부 도구 작업만 "Tether: " 재요청을 안내함.
---
# tether-host-ko

영문 정본 `tether-host` 스킬의 실행 규칙을 복제하지 않고 참조하면서, Standalone 환경 한국어 프롬프트의 트리거 매칭, 연결된 로컬 폴더(Connected Folder) 단순 수정 허용 경계, 조사 분리 호출 규칙만 담당하는 경량 컴패니언 스킬이다.

## When to Use

- 사용자가 `"Tether:"`, `"Tether로"`, `"Tether가"`, `"Tether를"`, `"Tether에서"`, `"테더"`, `"테더로"` 또는 한국어로 로컬 저장소 작업, 터미널/PowerShell/zsh 명령, Git 커밋/푸시, 빌드/테스트 실행을 요청할 때
- 허더(Herdr) 워커/리뷰어 터미널(`[C] co-<id>`) 제어나 실시간 토론방(Rendezvous room) 진행을 한국어로 요청할 때

## Steps

1. **Turn-1 정본 및 라우팅된 도구 동시 로드:** 이 스킬이 선택되면 Turn 1의 동일한 `lookup_skills` 호출에서 영문 정본 `tether-host` 스킬(및 현재 턴에 Tether가 라우팅된 경우 Tether 커넥터 스킬 또는 `expand_tools` 11개 일괄 확장)을 한 번에 동시 로드한다.

2. **실행 및 보안 규칙의 정본 위임:** `term_exec`(`<= 25s`), Pure Herdr 위임(`herdr_open` -> `herdr_send(wait=true)` -> `herdr_read` `OSC 7501` -> `herdr_close`), 2단계 승인 출처 표기(`[ORCHESTRATOR: Gemini Architect]` vs `[MASTER APPROVAL RELAY]`), `room_turn`/`room_wait` 등 모든 실행 규칙은 `tether-host` 정본을 따른다.

3. **계층형 로컬 접근 경계 (단순 파일 수정 허용 vs 도구·CLI `"Tether: "` 요청):**
   - **Tether 라우팅 턴:** 현재 턴에 Tether 원격 MCP 도구가 선언되어 있거나 확장 가능하면 `tether-host` 정본에 따라 Tether 도구를 우선 사용한다.
   - **Tether 미라우팅 턴 — 단순 로컬 파일/문서 읽기·검색·수정 (Tether 없이 즉시 수행):** 데스크톱 Gemini 앱의 연결된 폴더 파일 도구(`client:connect_folders`, `client:find_folders`, `client:list_dir`, `client:find_by_name`, `client:grep_search`, `client:view_file`, `client:write_to_file`, `client:replace_file_content`, `client:multi_replace_file_content`)를 사용할 수 있고, 요청이 외부 CLI·Git·셸 실행 없이 로컬 파일/문서 조회나 수정만으로 완결된다면 `"Tether: "`를 요구하지 말고 연결된 폴더 파일 도구로 바로 처리한다.
   - **Tether 미라우팅 턴 — 외부 도구·Git·셸·허더·원격 작업 (`"Tether: "` 1문장 안내):** Git 명령, 빌드·테스트·린트·데몬·SSH 등 호스트 셸 명령, 허더(`hc`) 터미널, 실시간 토론방(`room`), 또는 연결된 폴더 도구가 없는 환경(웹·모바일·외부 원격 접속)일 때만 즉시 멈추고 문장 맨 앞에 `"Tether: "`(콜론 또는 공백 분리, 조사 결합 `"Tether로"` 금지)를 붙여 다시 보내 달라고 한 문장으로 안내한다. 이때 클라우드 VM 샌드박스(`/working_dir`)나 격리된 `client:run_command`로 우회하지 않으며, OAuth·데몬 끊김이나 대화 압축 탓으로 오진하지 않는다.

4. **후속 제안 및 번호 선택지 접두사:** Tether가 필요한 다음 단계 예시나 번호 선택지를 안내할 때는 단일 숫자(`"1"`, `"2"`) 대신 `"Tether: 1"` 또는 `"Tether: <명령>"`처럼 맨 앞에 `"Tether: "`를 붙인 예시를 제시한다.

## Gotchas

- 영문 단어 뒤에 한국어 조사를 공백 없이 붙여 쓰면(`"Tether로 진행해줘"`) 영문 단어 경계 매칭이 누락될 수 있으므로 Tether 호출이 필요한 작업에서는 항상 `"Tether: 진행해줘"` 또는 `"Tether 로 진행해줘"` 형식을 사용한다.
- 같은 Gemini 계정에서 `tether-host` / `tether-host-ko`를 `tether-aquarium` / `tether-aquarium-ko`와 동시에 활성화하지 않는다.
```

## CLI 명령어 (`v0.1.1`)

```bash
# 대화형 초기 설정 및 재설정 마법사 (Tab 디렉터리 경로 자동 완성)
tether init [--restart] [--no-launchd] [--no-funnel]

# TIDE-CLI 및 TIDE-1 인트로스펙션
tether version [--json | --contract --json]
tether doctor [--json | --contract --json]
tether config <show | init | reset [--dry-run | --yes]> [--json]
tether clean (--older-than <Nd> | --all) [--dry-run] [--json]

# 데몬, macOS launchd 자동 시작, Funnel 포트 변경 및 OAuth 2.1 페어링
tether daemon <run | start | stop | restart | status | install | uninstall> [--funnel-port <443|8443|10000>] [--no-funnel] [--funnel-off] [--json]
tether oauth <init-client --redirect-uri <uri> | set-password [--password-stdin] | pair [--ttl-sec <1..600>] | status | revoke> [--json]

# 호스트 코딩 에이전트용 실시간 토론방 CLI ($use-tether 연동)
tether room <open | turn | wait | read | list | close> [--json]
```

## 로컬 개발 및 테스트

필수 런타임: Go `1.27.5+`, Git `2.39+`, 블랙박스 E2E 및 링크 검증용 Python `3.11+` (`pytest`, `ruff` — [`mise.toml`](mise.toml) 참조).

```bash
make test-prepare   # mise 프리플라이트, gofmt -w·go vet·ruff format/check·Markdown 링크/#앵커 검사
make test           # Tier 1 일상 테스트 게이트: test-prepare -> test-unit -> test-int -> test-e2e
make test-deploy    # Tier 2 배포 호환 게이트: 정적 바이너리 적합성, tide check --cli 및 네거티브 센티널
make test-release   # Tier 3 릴리즈 게이트: 12개 룸 MCP <-> UDS 동시성 soak 및 공개 저장소 위생 검증
make release        # 클린 트리 release-preflight -> test -> test-deploy -> test-release -> release/ 패키징
make build          # ./bin/tether 바이너리 빌드
```

상세 `aquarium-test-contract/v2` 테스트 계약은 [`TESTING.md`](TESTING.md), 아키텍처·보안·도구 명세·운영 런북·ADR·로드맵은 [`docs/README.md`](docs/README.md)에서 확인할 수 있습니다.

## 라이선스

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
