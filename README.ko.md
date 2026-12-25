# Tether (테더)

**Tether** (`tether`)는 **Gemini Web, Desktop, Mobile**을 **Tailscale Funnel** 기반의 원격 MCP(`Streamable HTTP`) 및 로컬 Unix 도메인 소켓(`UDS`)으로 실제 Mac 호스트 환경, **`herdr-tui` / `herdr-core` (`hc`)** 터미널 멀티플렉서, **Aquarium** 워크플로, 그리고 다중 세션 실시간 토론방(**Rendezvous `room`**)에 직결하는 Go(`1.27.1+`) 인프라 데몬 및 CLI입니다.

수면 위의 모선(Gemini)과 수중 작업 공간(`herdr` 터미널 및 로컬 저장소)을 잇는 원격 잠수정 제어 케이블(**테더, Tether**)처럼, `tether`는 데스크톱·웹 샌드박스 제약을 해소하면서도 단일 사용자 OAuth 2.1 보안, 2단계 디렉터리 격리, `herdr` 포커스·소유권 보호, Aquarium `task-commit` 커밋 가드를 엄격하게 유지합니다.

> 영문 정본 개요: [`README.md`](README.md) | 메인테이너 문서 인덱스: [`docs/README.md`](docs/README.md)

## 핵심 특징

- **No-Sandbox 호스트 실행 & 2단계 디렉터리 지정:** 실제 macOS 사용자 세션(로그인 `PATH`, `mise` 도구 체인 자동 상속)에서 동작하며, `config.yaml`의 `workspace_roots` `realpath` 격리 경계 안에서 짧은 프로젝트 별칭(`workspace_list`)이나 경로로 파일 읽기·편집(`fs_read`, `fs_edit`)과 단발 명령(`term_exec`)을 수행합니다.
- **다중 세션 `herdr-tui` (`0.9.5+`) & Herdr Desktop `herdr-core` (`hc 0.1.20+`) 통합 제어:** 단일 데몬 위에서 `herdr_list` (`runtime: "all"` 통합 조회)로 여러 이름 지정 TUI 세션과 Herdr Desktop(`default` 세션 Space)을 한 번에 탐색하고, 대상이 모호할 때 `HERDR_SESSION_REQUIRED`로 확인하며, 프로젝트 `cwd`별 `tab create`/`workspace create --no-focus` 배치·`<session>/<pane_id>` 복합 소유권 원장 격리(`tui`) 및 `--label owner=tether`·`HERDR_PANE_BLOCKED` 보호(`core`)를 제공합니다.
- **Aquarium 하이브리드 연동 & `Sorage` `architect` 프로젝트 호환:** 호스트에 설치된 최신 Aquarium `SKILL.md` 및 `references/*.md`를 실시간으로 로드(`aquarium_load`)하고 `term_exec` 내부에서 로드맵 직접 `git commit`을 차단하며, 기획·진단 스킬은 Gemini가 직접 수행하고 장기 구현 핸들러(`task-handler`, `epic-handler`, `epic-squad`)는 `herdr` 패인의 정식 코딩 호스트로 위임·관제합니다. 또한 전용 `architect` Sorage 프로젝트 디렉터리(`workspace: "architect"`)에서 `term_exec`로 호스트의 `sorage` CLI를 호출해 설계안·분석 요청 Handoff와 Project Memo를 양방향으로 교환할 수 있습니다.
- **실시간 랑데부 토론방 (`Room` — Gemini ↔ Gemini 및 Gemini ↔ 호스트 AI):** 25초 하트비트 롱폴링, `readOnlyHint: true` 자동 턴 교대, `max_rounds` 상한을 갖춘 `room` 브로커와 로컬 UDS 기반 `tether room` CLI(`$use-tether`)를 통해 두 Gemini 세션 간 토론이나 호스트 AI와의 실시간 다중 라운드 토론을 중계합니다.
- **대화형 `tether init`, macOS `launchd` 자동 시작 & 관리형 Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** 순수 Go `Tab` 디렉터리 자동 완성 기반 복수 `workspace_roots` 설정, 마스킹된 OAuth 페어링 비밀번호 설정(최소 12자·대/소문자·숫자·특수문자, `PBKDF2-HMAC-SHA256` 파생키 저장), 재실행 시 기존 값 유지/변경 인터뷰, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` 부팅·로그인 자동 실행, `Gul`(`:443`) 충돌을 막는 안전한 Funnel 포트 자동 연결·변경(`443`/`8443`/`10000`)을 제공하며, 10분 `tether oauth pair` 시간 외에는 `/oauth/authorize`를 잠금(`403`) 상태로 유지합니다.
- **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) 네이티브 호환 (`0` 로컬 STDIO MCP):** `version`, 무쓰기 `doctor`(`service_state: "running" | "stopped"`), `config`, `clean`, `daemon` 및 `skills/use-tether`(`tide-tree-sha256/v1`)를 제공하며, 로컬 코딩 하네스의 MCP 토큰 예산을 소모하지 않도록 `surfaces.mcp.supported: false`를 선언합니다.

## 설치 및 빠른 시작

**사전 준비:** Apple Silicon macOS (`darwin/arm64`), Go `1.27.1+`, Tailscale 로그인 및 Funnel 활성화, (선택) `herdr` `0.9.5+` / Herdr Desktop (`hc 0.1.20+`) / `sorage`.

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

`tether init`은 5단계 인터뷰를 통해 설정 파일 생성부터 페어링 비밀번호 설정, `launchd` 자동 기동, Tailscale Funnel 연결까지 한 번에 처리합니다.

1. **복수 `workspace_roots` 디렉터리 설정 (`<Tab>` 경로 자동 완성):** 경로 앞부분(`~/` 지원)을 입력하고 `<Tab>` 키를 누르면 디렉터리 자동 완성 및 후보 폴더 목록이 표시됩니다. 하나 이상의 프로젝트 상위 폴더를 순차 추가할 수 있으며(추가 시 하위 Git 저장소 개수 즉시 표시, `$HOME`·`~/.ssh`·`<TETHER_HOME>` 등 민감 경로는 차단), 빈 줄에서 `Enter`를 누르면 입력이 완료됩니다.
2. **Tailscale Funnel 포트 선택 (`443`, `8443`, `10000`):** `tailscale status --json` 및 `tailscale funnel status --json`을 자동 조회해 MagicDNS 도메인과 이미 사용 중인 포트를 감지합니다. `Gul` 등 다른 로컬 서비스가 사용 중인 포트(`:443` 등)는 보호 대상으로 표시·차단(`FUNNEL_PORT_IN_USE`)되며, 비어 있는 포트(`8443` 기본값 또는 `10000`)를 선택하고 제안된 MagicDNS `public_base_url`에서 `Enter`를 누르면 확정됩니다.
3. **Herdr 런타임 기본값:** `default_runtime: tui`를 유지하고 `tui_session`을 비워 두면 단일 `tether` 데몬이 여러 이름 지정 `herdr-tui` 세션과 Herdr Desktop(`core`) 터미널을 동시에 탐색합니다.
4. **Aquarium 플러그인 경로:** 자동 감지된 `aquarium` 플러그인 경로를 `Enter`로 수락하거나 `<Tab>` 자동 완성으로 직접 지정합니다(생략 시 `-` 입력).
5. **OAuth 페어링 비밀번호 설정:** 최소 12자 이상(대문자·소문자·숫자·특수문자 포함)의 비밀번호를 마스킹 입력합니다. 디스크(`~/.root-kernel/tether/oauth/password.json`, `0600`)에는 평문이 아닌 랜덤 솔트 기반 `PBKDF2-HMAC-SHA256`(`210,000`회) 파생키만 저장됩니다.

`~/.root-kernel/tether/config.yaml`(`0600`) 저장 후 안내에 따라 `[Y/n]`에서 `Enter`를 누르면 **`~/Library/LaunchAgents/xyz.rootkernel.tether.plist`**(`RunAtLoad` + `KeepAlive`, `mise`/Homebrew 로그인 `PATH` 포함)가 등록되어 macOS 재부팅·로그인 시 자동 실행되며, `tailscale funnel --bg --https=<funnel_port> <listen_port>`까지 자동으로 활성화됩니다.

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
- **Gemini Web & App 고속 로딩 및 메타데이터 갱신:** Tether는 `16 KiB` `tools/list` 메타데이터 예산 안에서 표준 MCP `serverInfo.title`, `<= 400`자 `instructions`, 최상위 `Tool.title`, 도메인 키워드를 전진 배치한 설명을 제공합니다(최종 즉시/지연 로딩 결정은 Gemini 클라이언트 정책이 소유). Web·Desktop·Mobile에서 로딩 지연을 줄이려면 프롬프트 앞에 `Tether`를 명시하거나 채팅 도구 서랍에서 활성 상태를 확인하고, 사용하지 않는 Connected Apps를 정리하며, [`docs/specs/workspace-herdr-and-aquarium-bridge.md`](docs/specs/workspace-herdr-and-aquarium-bridge.md#canonical-tether-aquarium-gemini-user-skill-template)의 최신 `tether-aquarium` 템플릿을 적용하고 `xyz.rootkernel.tether`(`launchd`)와 Tailscale Funnel을 상시 실행 상태로 유지하세요. `tether` 업그레이드 후 새 설명이 즉시 보이지 않으면 Gemini **설정 → 연결된 앱**에서 해당 커스텀 앱을 껐다 켜거나 다시 저장해 캐시된 MCP 메타데이터를 갱신하세요.

## CLI 명령어 (`v0.1.0`)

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

필수 런타임: Go `1.27.1+`, Git `2.39+`, 블랙박스 E2E 및 링크 검증용 Python `3.11+` (`pytest`, `ruff` — [`mise.toml`](mise.toml) 참조).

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
