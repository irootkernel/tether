---
name: tether-aquarium-ko
description: Aquarium 12-도구 환경에서 한국어 로컬 macOS/Windows Git 저장소, 커밋/테스트/리뷰, 아쿠아리움/가오리/물개/소라게/산호/시차트/에어록/포드웨이, 허더 터미널, 실시간 토론방 및 "Tether:", "Tether로", "테더" 표현 시 영문 정본 tether-aquarium과 작업별 tether-* 리프 스킬을 Turn 1에 동시 로드하는 경량 한국어 트리거 컴패니언 스킬
---
# tether-aquarium-ko

Aquarium(12-도구) 환경에서 영문 정본 `tether-aquarium`의 5-Mode 실행 규칙을 복제하지 않고 참조하면서 한국어 프롬프트 트리거 매칭, Turn-1 정본 및 리프 스킬 동시 로드, `Explicit-Only` Mode 2 게이트, 조사 분리 `"Tether: "` 안내만 담당하는 경량 컴패니언 스킬이다.

## Trigger & Turn-1 Co-Load

- 사용자가 `"Tether:"`, `"Tether로"`, `"Tether가"`, `"Tether를"`, `"Tether에서"`, `"테더"`, `"테더로"` 또는 한국어로 로컬 macOS/Windows 저장소, 터미널/셸, Git 커밋/푸시/테스트, 코드·문서 리뷰, 아쿠아리움 생태계 CLI(가오리, 물개, 소라게, 산호, 돌고래, 해파리, 해룡, 굴, 시차트, 에어록, 포드웨이), 허더(`[C]`), 실시간 토론방(`room`)을 요청할 때 활성화한다.
- 활성화 즉시 Turn 1의 단일 `lookup_skills` 호출에서 영문 정본 `tether-aquarium`(및 현재 턴에 Tether가 라우팅된 경우 `Tether` 커넥터 스킬 또는 `expand_tools` 12개 일괄 확장)과 작업에 맞는 경량 리프 스킬을 함께 로드한다:
  - 코드·설계·문서 리뷰 / 트리아지 / 수렴·적용: `tether-herdr-review`, `tether-herdr-review-repeat`, `tether-review-triage`
  - 로드맵 커밋: `tether-task-commit`

## Delegation to English SSOT

- 계층형 라우팅 경계(macOS 데스크톱 앱 `client:*` 연결 폴더 단순 파일 수정 허용 vs Windows 웹·모바일 및 CLI/Git/셸/아쿠아리움/허더/토론방 `"Tether: "` 1문장 재요청, 붙여넣은 리뷰 텍스트의 `tether-review-triage` 직접 평가), Mode 1 직접 실행(`use-{tool}` 조회 및 `gaori --json`), Mode 2–5 `Sorage`/`Room` 규칙, Mode 4 OS별 `localPath` 인용, 2단계 승인 출처 표기 등 모든 실행 규칙은 영문 정본 `tether-aquarium`을 그대로 따른다.
- **Mode 2 `Explicit-Only` 원칙:** 장기 파이프라인(`initiative-tribe`/`initiative-commander`, `epic-squad`, `epic-handler`, `epic-validator`, `release-handler`/`handle-release`, `tool-adoption`/`adopt-tool`, `task-handler`/`agent-work`)은 Master가 파이프라인명과 대상 ID를 명시한 경우에만 실행하며 임의로 Mode 2로 승격하지 않는다.
- 영문 단어 뒤에 한국어 조사를 붙여 쓰면(`"Tether로 ..."`) 라우터 단어 경계 매칭이 누락될 수 있으므로 후속 제안과 번호 선택지에는 항상 `"Tether: 1"`, `"Tether: <명령>"`처럼 선두 `"Tether: "`(콜론 또는 공백 분리)를 사용한다.
- Aquarium 12-도구 전용이며 `tether-host` / `tether-host-ko`와 같은 Gemini 계정에서 동시에 활성화하지 않는다.
