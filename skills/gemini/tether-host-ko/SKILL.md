---
name: tether-host-ko
description: Standalone 11-도구 환경에서 한국어 로컬 macOS/Windows Git 저장소, zsh/PowerShell 명령, 코드·문서 리뷰, 허더(Herdr) 터미널, 실시간 토론방 및 "Tether:", "Tether로", "테더" 표현 시 영문 정본 tether-host(및 리뷰 시 공유 리뷰 스킬)를 Turn 1에 동시 로드하는 경량 한국어 트리거 컴패니언 스킬
---
# tether-host-ko

Standalone(11-도구) 환경에서 영문 정본 `tether-host` 스킬의 실행 규칙을 복제하지 않고 참조하면서 한국어 프롬프트 트리거 매칭, Turn-1 정본 동시 로드, 조사 분리 `"Tether: "` 안내만 담당하는 경량 컴패니언 스킬이다.

## Trigger & Turn-1 Co-Load

- 사용자가 `"Tether:"`, `"Tether로"`, `"Tether가"`, `"Tether를"`, `"Tether에서"`, `"테더"`, `"테더로"` 또는 한국어로 로컬 macOS/Windows 저장소, `zsh`/`pwsh` 터미널, Git 커밋/빌드/테스트, 코드·문서 리뷰, 허더(`[C] co-<id>`/`[C] rev-<id>`), 실시간 토론방(`room`)을 요청할 때 활성화한다.
- 활성화 즉시 Turn 1의 단일 `lookup_skills` 호출에서 영문 정본 `tether-host`(및 현재 턴에 Tether가 라우팅된 경우 `Tether` 커넥터 스킬 또는 `expand_tools` 11개 일괄 확장)를 함께 로드한다.
- 코드·설계·문서 리뷰, 리뷰 트리아지, 리뷰 수렴/적용 요청이면 같은 Turn 1에서 `tether-herdr-review` 또는 `tether-herdr-review-repeat`, `tether-review-triage`도 함께 로드한다.

## Delegation to English SSOT

- 계층형 라우팅 경계(macOS 데스크톱 앱 `client:*` 연결 폴더 단순 파일 수정 허용 vs Windows 웹·모바일 및 Git/셸/허더/토론방 `"Tether: "` 1문장 재요청, 붙여넣은 리뷰 텍스트의 `tether-review-triage` 직접 평가), `term_exec`(`<= 25s`), Pure Herdr 위임, 2단계 승인 출처 표기, `room_turn`/`room_wait` 등 모든 실행 규칙은 영문 정본 `tether-host`를 그대로 따른다.
- 영문 단어 뒤에 한국어 조사를 붙여 쓰면(`"Tether로 ..."`) 라우터 단어 경계 매칭이 누락될 수 있으므로 후속 제안과 번호 선택지에는 항상 `"Tether: 1"`, `"Tether: <명령>"`처럼 선두 `"Tether: "`(콜론 또는 공백 분리)를 사용한다.
- Standalone 11-도구 전용이며 12-도구 생태계 라우터와 같은 Gemini 계정에서 동시에 활성화하지 않는다.
