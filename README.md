# go_googlesheet_sync

Google Sheets 기반 게임 테이블 동기화 도구 (Go). 두 개의 커맨드를 제공합니다.

| 커맨드 | 설명 | 원본 |
|--------|------|------|
| `cmd/csvsync` | 각 시트 탭을 CSV로 내려받음 | `project/sync` (C#) |
| `cmd/gentbl` | 시트를 **암호화된 Protocol Buffer 테이블**로 변환 | `ProjectH/utils/sbin/gen_to_tbl.js` (Node) |

공유 Google Sheets 클라이언트(인증 + 읽기)는 `internal/sheets`에 있습니다.

## 준비

1. Google Cloud Console에서 `credentials.json` 다운로드 (서비스 계정 또는 OAuth2 클라이언트)
2. `sheet.json` — `{ "그룹명": "스프레드시트ID" }` 매핑
3. OAuth2의 경우 최초 실행 시 브라우저 인증 → `token.json`에 저장 (C# `Google.Apis.Auth` 토큰 디렉토리 포맷도 지원)

## csvsync

각 그룹의 스프레드시트 안 모든 탭을 `output/<그룹>/<그룹>_<탭>.csv`로 저장합니다.
헤더(1행) 기준으로 `#` 컬럼/행은 제외됩니다.

```bash
cp cmd/csvsync/config.json.example config.json   # 필요 시
go run ./cmd/csvsync
```

## gentbl

`gen_to_tbl.js` 파이프라인을 Go로 포팅한 도구입니다. 데이터 소스는 **Excel → Google Sheets**,
직렬화는 **FlatBuffers → Protocol Buffers**로 대체했습니다.

### 시트 구조

각 탭은 다음 4행 규약을 따릅니다.

| 행 | 의미 |
|----|------|
| 1행 | 컬럼명 (`#` 시작 컬럼은 무시) |
| 2행 | 타입 |
| 3행 | 설명 |
| 4행~ | 데이터 (첫 컬럼이 비었거나 `eof`면 종료) |

타입: `int`, `long`, `float`, `double`, `string`, `LocalizeString`, `array<T>`.

배열(`array<T>`)은 한 셀에 인라인으로 입력합니다: `[10, 20, 30]`
(콤마 구분, 빈 요소·후행 콤마는 무시). 콤마가 구분자이므로 요소 안에 천 단위
콤마는 쓸 수 없습니다 (`1200` O, `1,200` X).

### 다국어

`sheet.json`의 그룹 이름에 `localization`(대소문자 무관)이 포함되면 언어
스프레드시트로 간주합니다. 그 스프레드시트의 **각 탭이 하나의 언어**이며,
탭 이름이 언어 코드(`ko`, `en` …)가 됩니다. 각 언어 탭은 동일한 4행 규약 +
`LocalizeKey` / `LocalizeValue` 컬럼으로 번역 맵을 정의합니다.

데이터 시트의 `LocalizeString` 컬럼은 데이터 테이블에서 분리되어 이 맵을 통해
언어별 테이블로 출력되고, 발견된 언어 목록은 `_support_.txt`에 기록됩니다.

### 출력 (`output/TBL/`)

- `<Sheet>.txt` — 데이터 테이블 (AES128-CBC + gzip + base64 암호화)
- `<lang>/<Sheet>.txt` — 언어별 번역 테이블
- `proto/<Sheet>.proto` — 참고용 스키마
- `_version_.txt` — 버전/해시 정보 (암호화)
- `_support_.txt` — 지원 언어 목록 (평문 JSON)

암호화 파이프라인은 원본과 동일: `AES( base64( gzip( base64( protobuf_binary ) ) ) )`.
AES 키/IV 기본값은 원본 `gen_tbl.js`와 동일해 클라이언트 호환됩니다.

```bash
cp cmd/gentbl/config.json.example config.json
go run ./cmd/gentbl
```

#### 플래그

| 플래그 | 기본값 | 설명 |
|--------|--------|------|
| `-out` | (config의 `output_dir`) | 출력 디렉토리 지정. 주면 config보다 우선 |
| `-config` | `config.json` | config 파일 경로 |

```bash
go run ./cmd/gentbl -out ../client/Assets/Resources/TBL
go run ./cmd/gentbl -config prod.json -out /tmp/out
```

### 원본 대비 변경점

- FlatBuffers 전용 부분(`flatc`, C# `Sheet.cs`/`Reader.cs`/`Enum.cs` 생성)은 protobuf로 대체되어 제거됨
- `_version_`의 `hash`는 원본의 C# 소스 해시 대신 데이터 시트 스키마 해시로 계산
- 배열 입력은 원본의 `_N` 다중 컬럼 방식 대신 한 셀 인라인(`[a, b, c]`)만 지원

## 테스트

```bash
go test ./...
```
