# Tether (테더)

**Tether** (`tether`)는 **Gemini Web, Desktop, Mobile**을 **Tailscale Funnel** 기반의 원격 MCP(`Streamable HTTP`) 및 로컬 Unix 도메인 소켓(`UDS`)으로 실제 Mac 호스트 환경, **`herdr-tui` / `herdr-core` (`hc`)** 터미널 멀티플렉서, **Aquarium** 워크플로, 그리고 다중 세션 실시간 토론방(**Rendezvous `room`**)에 직결하는 Go(`1.27.1+`) 인프라 데몬 및 CLI입니다.

수면 위의 모선(Gemini)과 수중 작업 공간(`herdr` 터미널 및 로컬 저장소)을 잇는 원격 잠수정 제어 케이블(**테더, Tether**)처럼, `tether`는 데스크톱·웹 샌드박스 제약을 해소하면서도 단일 사용자 OAuth 2.1 보안, 2단계 디렉터리 격리, `herdr` 포커스·소유권 보호, Aquarium `task-commit` 커밋 가드를 엄격하게 유지합니다.

> 영문 정본 개요: [`README.md`](README.md) | 메인테이너 문서 인덱스: [`docs/README.md`](docs/README.md)

## 핵심 특징

- **No-Sandbox 호스트 실행 & 2단계 디렉터리 지정:** 실제 macOS 사용자 세션(로그인 `PATH`, `mise` 도구 체인 자동 상속)에서 동작하며, `config.yaml`의 `workspace_roots` `realpath` 격리 경계 안에서 짧은 프로젝트 별칭(`workspace_list`)이나 경로로 파일 읽기·편집(`fs_read`, `fs_edit`)과 단발 명령(`term_exec`)을 수행합니다.
- **다중 세션 `herdr-tui` (`0.9.5+`) & Herdr Desktop `herdr-core` (`hc 0.1.20+`) 통합 제어:** 단일 데몬 위에서 `herdr_list` (`runtime: "all"` 통합 조회)로 여러 이름 지정 TUI 세션과 Herdr Desktop(`default` 세션 Space)을 한 번에 탐색하고, 대상이 모호할 때 `HERDR_SESSION_REQUIRED`로 확인하며, 프로젝트 `cwd`별 `tab create`/`workspace create --no-focus` 배치·`<session>/<pane_id>` 복합 소유권 원장 격리(`tui`) 및 `--label owner=tether`·`HERDR_PANE_BLOCKED` 보호(`core`)를 제공합니다.
- **Aquarium 하이브리드 연동 & `Sorage` `architect` 프로젝트 호환:** 호스트에 설치된 최신 Aquarium `SKILL.md` 및 `references/*.md`를 실시간으로 로드(`aquarium_load`)하고 `term_exec` 내부에서 로드맵 직접 `git commit`을 차단하며, 기획·진단 스킬은 Gemini가 직접 수행하고 장기 구현 핸들러(`task-handler`, `epic-handler`, `epic-squad`)는 `herdr` 패인의 정식 코딩 호스트로 위임·관제합니다. 또한 전용 `architect` Sorage 프로젝트 디렉터리(`workspace: "architect"`)에서 `term_exec`로 호스트의 `sorage` CLI를 호출해 설계안·분석 요청 Handoff와 Project Memo를 양방향으로 교환할 수 있습니다.
- **실시간 랑데부 토론방 (`Room` — Gemini ↔ Gemini 및 Gemini ↔ 호스트 AI):** 25초 하트비트 롱폴링, `readOnlyHint: true` 자동 턴 교대, `max_rounds` 상한을 갖춘 `room` 브로커와 로컬 UDS 기반 `tether room` CLI(`$use-tether`)를 통해 두 Gemini 세션 간 토론이나 호스트 AI와의 실시간 다중 라운드 토론을 중계합니다.
- **대화형 `tether init`, macOS `launchd` 자동 시작 & 관리형 Tailscale Funnel + OAuth 2.1 (`PKCE S256`):** 순수 Go `Tab` 디렉터리 자동 완성 기반 복수 `workspace_roots` 설정, 재실행 시 기존 값 유지/변경 인터뷰, `~/Library/LaunchAgents/xyz.rootkernel.tether.plist` 부팅·로그인 자동 실행, `Gul`(`:443`) 충돌을 막는 안전한 Funnel 포트 자동 연결·변경(`443`/`8443`/`10000`)을 제공하며, 5분 `tether oauth pair` 시간 외에는 `/oauth/authorize`를 잠금(`403`) 상태로 유지합니다.
- **`tide v0.1.0` (`TIDE-CLI` / `TIDE-1`) 네이티브 호환 (`0` 로컬 STDIO MCP):** `version`, 무쓰기 `doctor`(`service_state: "running" | "stopped"`), `config`, `clean`, `daemon` 및 `skills/use-tether`(`tide-tree-sha256/v1`)를 제공하며, 로컬 코딩 하네스의 MCP 토큰 예산을 소모하지 않도록 `surfaces.mcp.supported: false`를 선언합니다.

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
tether oauth <init-client | pair | status | revoke> [--json]

# 호스트 코딩 에이전트용 실시간 토론방 CLI ($use-tether 연동)
tether room <open | turn | wait | read | list | close> [--json]
```

## 로컬 개발 시작하기

필수 런타임: Go `1.27.1+`, Git `2.39+`, 블랙박스 E2E 및 링크 검증용 Python `3.11+` (`pytest`, `ruff` — [`mise.toml`](mise.toml) 참조).

```bash
make test-prepare   # 읽기 전용 포맷·vet·Markdown 상대 링크/#앵커 무결성 검사
make test           # 전체 로컬 테스트 게이트: prepare -> unit -> int -> e2e
make build          # ./bin/tether 바이너리 빌드
```

상세 테스트 계약은 [`TESTING.md`](TESTING.md), 아키텍처·보안·도구 명세·운영 런북·ADR·로드맵은 [`docs/README.md`](docs/README.md)에서 확인할 수 있습니다.

## 라이선스

[MIT License](LICENSE) — Copyright (c) 2026 Root Kernel.
