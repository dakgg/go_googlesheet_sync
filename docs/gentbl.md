# gentbl 코드 흐름

`cmd/gentbl`은 Google Sheets에 있는 게임 테이블을 읽어서 **암호화된 Protocol Buffer 테이블 파일**로 변환하는 도구입니다.

이 문서는 한 번 실행했을 때 코드가 어떤 순서로 흐르는지를 파일/함수 단위로 따라갑니다.

---

## 0. 큰 그림

```
Google Sheets
   │  (internal/sheets: 인증 + 읽기)
   ▼
[][]string 원시 셀          ← reader.go
   │  (schema.go: 4행 규약 파싱)
   ▼
Sheet { Cols, Rows }         ← 타입이 입혀진 행 데이터
   │  (export.go: 데이터 / 언어 분리)
   ▼
직렬화 (proto.go)            ← dynamicpb 로 protobuf 바이너리 생성
   │
   ▼
암호화 (crypto.go)           ← AES(base64(gzip(base64(binary))))
   │
   ▼
output/TBL/*.txt + proto + _version_ + _support_
```

핵심 데이터 구조는 두 개입니다.

- **`Column`** (schema.go) — 컬럼 한 개의 메타데이터 (이름/타입/배열 여부/다국어 여부).
- **`Sheet`** (schema.go) — 컬럼 목록(`Cols`) + 타입이 입혀진 행들(`Rows []map[string]any`).

그리고 **`Generator`** (export.go)가 파싱된 모든 시트를 모았다가 마지막에 한꺼번에 내보냅니다.

---

## 1. 진입점 — `main.go`

`main()`의 흐름은 다음과 같습니다.

### 1-1. 플래그 파싱

```go
outDir     := flag.String("out", "", "...")      // config의 output_dir보다 우선
configPath := flag.String("config", "config.json", "...")
```

### 1-2. 설정 로드 — `loadConfig` (config.go)

```go
cfg, err := loadConfig(*configPath)
```

`loadConfig`는 먼저 **기본값**을 채웁니다 (config.go:26).

| 필드 | 기본값 | 의미 |
|------|--------|------|
| `CredentialsFile` | `credentials.json` | Google 인증 정보 |
| `TokenDir` | `token.json` | OAuth 토큰 파일/디렉토리 |
| `SheetFile` | `sheet.json` | 그룹명 → 스프레드시트 ID 매핑 |
| `OutputDir` | `output/TBL` | 출력 위치 |
| `AESKey` / `AESIV` | (하드코딩 hex) | 원본 `gen_tbl.js`와 동일 → 클라이언트 호환 |

그다음 `--config`로 지정된 파일이 **있으면** 그 값으로 덮어씁니다. 없으면 조용히 무시하고 기본값을 그대로 씁니다 (`os.ReadFile(path); err == nil` 체크, config.go:35).

마지막으로 `cfg.Tables`가 비어 있으면 `SheetFile`(=`sheet.json`)을 읽어 `{ "그룹명": "스프레드시트ID" }` 맵으로 채웁니다 (config.go:41).

> ⚠️ **실행 디렉토리 주의**: `sheet.json` / `credentials.json` / `token.json` / `output/`는 모두 **상대 경로**입니다. 실행 시 작업 디렉토리(cwd)가 이 파일들이 있는 위치(보통 저장소 루트)여야 합니다. VS Code 디버그의 경우 `.vscode/launch.json`의 `cwd`가 `${workspaceFolder}`로 맞춰져 있어야 합니다. 그렇지 않으면 `read sheet.json: no such file or directory`로 실패합니다.

### 1-3. Generator 생성 — `newGenerator` (export.go:23)

```go
gen, err := newGenerator(cfg)
```

`newGenerator`는 AES 키/IV로 `aes128` 객체를 만들고(`newAES128`, crypto.go:22), 빈 `langs` 맵을 가진 `Generator`를 반환합니다. 이 시점에는 아직 시트 데이터가 없습니다.

### 1-4. Sheets 클라이언트 생성 — `sheets.NewClient` (auth.go:24)

```go
svc, err := sheets.NewClient(ctx, cfg.CredentialsFile, cfg.TokenDir)
```

인증 상세는 [3. 인증](#3-인증--internalsheetsauthgo) 참고. 결과는 `*sheets.Service` (Google API 클라이언트).

### 1-5. 그룹 × 탭 순회 (main.go:40~79)

```go
for group, spreadsheetID := range cfg.Tables {
    isLang := strings.Contains(strings.ToLower(group), "localization")
    tabs, _ := sheets.ListTabs(svc, spreadsheetID)
    for _, tab := range tabs {
        if strings.HasPrefix(tab, "#") { continue }   // 주석 탭 제외
        raw, _ := sheets.ReadTab(svc, spreadsheetID, tab)
        sheet, err := newSheet(tab, raw)              // 파싱 (schema.go)
        // 빈 시트는 건너뜀
        if isLang { gen.addLangSheet(tab, sheet) }    // 언어 탭
        else      { gen.addDataSheet(sheet) }         // 데이터 탭
    }
}
```

여기서 두 갈래가 갈립니다.

- **그룹명에 `localization`이 포함** → 그 스프레드시트의 **각 탭이 하나의 언어**입니다. 탭 이름이 언어 코드(`ko`, `en` …)가 되고, `addLangSheet`로 번역 맵에 모읍니다.
- **그 외** → 일반 데이터 시트. `addDataSheet`로 모읍니다.

`#`로 시작하는 탭은 건너뜁니다. 빈 시트(`errEmptySheet`)도 로그만 남기고 건너뜁니다. 개별 탭 읽기/파싱 실패는 `log.Printf`로 기록하고 `continue` — 한 탭이 실패해도 전체는 계속됩니다.

### 1-6. 내보내기 — `gen.Export()` (export.go:67)

순회가 끝나면 모아둔 시트 전체를 한 번에 출력합니다. [5. Export](#5-export--exportgo) 참고.

---

## 2. 시트 읽기 — `internal/sheets/reader.go`

### `ListTabs` (reader.go:10)

`Spreadsheets.Get`으로 스프레드시트 메타데이터를 가져와 각 탭의 `Properties.Title`를 리스트로 반환합니다.

### `ReadTab` (reader.go:25)

`Spreadsheets.Values.Get(spreadsheetID, tabName)`로 탭 전체 셀을 받아 `[][]string`으로 변환합니다.

> ⚠️ Sheets API는 **행 끝의 빈 셀을 생략**할 수 있습니다. 따라서 행마다 길이가 다를 수 있고, 컬럼 인덱스 접근 시 항상 범위 체크가 필요합니다 — 이래서 schema.go에 `cellAt()` 헬퍼가 있습니다.

---

## 3. 인증 — `internal/sheets/auth.go`

`NewClient`는 `credentials.json`의 `type` 필드를 보고 두 방식 중 하나로 분기합니다 (auth.go:34, `credentialType`).

### 3-1. 서비스 계정 (`"type": "service_account"`)

`credentials.DetectDefault` + `option.WithAuthCredentials`로 바로 클라이언트를 만듭니다. 사용자 상호작용이 필요 없습니다.

### 3-2. OAuth2 (설치형 앱) — 그 외

1. `google.ConfigFromJSON`으로 OAuth 설정 파싱.
2. `oauthClient` → `loadToken(tokenDir)`로 저장된 토큰을 찾음.
3. 토큰이 없으면 `authorizeInteractive`로 **브라우저 인증 URL을 출력**하고, 사용자가 붙여넣은 코드를 `Exchange`해서 토큰 획득 → `saveToken`으로 저장.

`loadToken`은 두 가지 토큰 포맷을 지원합니다 (auth.go:87).

- **파일**: Go `oauth2.Token` JSON.
- **디렉토리**: C# `Google.Apis.Auth` 토큰 포맷(`goapisToken`). 디렉토리 안 첫 파일을 읽어 `access_token`/`refresh_token`/`IssuedUtc`/`expires_in`을 Go `oauth2.Token`으로 변환합니다. 만료 시각은 `IssuedUtc + expires_in`으로 계산하며, 비어 있으면 zero 값 → oauth2가 `refresh_token`으로 자동 갱신합니다.

---

## 4. 파싱 — `cmd/gentbl/schema.go`

`newSheet(name, raw)` (schema.go:76)가 원시 셀(`[][]string`)을 타입이 입혀진 `Sheet`로 변환합니다.

### 4-1. 4행 규약

| 행 | 의미 |
|----|------|
| `raw[0]` | 컬럼명 (`#` 시작 컬럼은 무시) |
| `raw[1]` | 타입 |
| `raw[2]` | 설명 |
| `raw[3:]` | 데이터 행 |

행이 4개 미만이면 `errEmptySheet` (데이터가 한 줄도 없음).

### 4-2. 컬럼 구성 — `buildCols` (schema.go:112)

`raw[0]`의 각 이름에 대해:

- 빈 이름이거나 `#`로 시작하면 건너뜀.
- 아니면 `newColumn(name, type, desc, i)`로 `Column` 생성.

`newColumn` → `convertTo` (schema.go:39)가 타입 문자열을 해석합니다.

| 입력 타입 | 결과 |
|-----------|------|
| `int` / `long` / `float` / `double` / `string` | 그대로 |
| `LocalizeString` | `Type="string"`, `Localized=true` |
| `array<T>` | `IsArray=true`, `Type=T` (`array<LocalizeString>`면 string+Localized) |
| 그 외 | 에러 (`invalid_type`) |

이름 정규화: 언더스코어 제거 후 첫 글자 대문자 (`item_id` → `ItemId`). 이건 protobuf 필드명/메시지명 규칙에 맞추기 위함입니다. `srcIndex`에 원본 컬럼 인덱스를 보관해, 뒤에서 데이터 행을 읽을 때 헤더 위치와 정렬합니다.

### 4-3. 데이터 행 파싱 (schema.go:90~108)

```go
firstIdx := s.Cols[0].srcIndex
for _, row := range raw[3:] {
    first := cellAt(row, firstIdx)
    if first == "" || EqualFold(first, "eof") { break }  // 종료 조건
    ...
}
```

- **종료 조건**: 첫 번째 컬럼 셀이 비었거나 `eof`면 그 행에서 멈춥니다. (그래서 `eof` 아래에 데이터가 더 있어도 무시됩니다.)
- 각 행은 `map[string]any`로, 컬럼명 → 값. 배열 컬럼은 `toArrayValues`, 일반 컬럼은 `toValue`로 변환.

### 4-4. 값 변환

**`toValue(typ, raw)`** (schema.go:128):
- `int`/`long` → `int64` (천 단위 콤마 제거 후 파싱, 실패 시 0)
- `float`/`double` → `float64` (콤마 제거, 실패 시 0)
- 그 외 → 문자열 그대로

**`toArrayValues(typ, cell)`** (schema.go:150): 한 셀 안의 인라인 배열을 분해.
- `[a, b, c]` 형태면 콤마로 split → 각 요소를 `toValue`. 빈 요소·후행 콤마는 건너뜀.
- `[]`면 `nil` (빈 배열).
- 대괄호가 없으면 단일 요소 `[toValue(cell)]`.

> ⚠️ 콤마가 배열 구분자이므로 **배열 요소 안에 천 단위 콤마는 쓸 수 없습니다** (`1200` O, `1,200` X). 단일 숫자 셀에서는 콤마 제거가 동작합니다.

---

## 5. Export — `export.go`

`Generator.Export()` (export.go:67)가 모아둔 모든 데이터 시트를 순회하며 파일을 씁니다.

### 5-1. 데이터/언어 컬럼 분리 — `splitLocalized` (export.go:174)

각 데이터 시트의 컬럼을 두 그룹으로 나눕니다.
- **dataCols**: `Localized == false` → 데이터 테이블로.
- **locCols**: `Localized == true` → 언어별 테이블로.

### 5-2. 데이터 테이블 출력

비-다국어 컬럼만 가진 `Sheet`를 만들어 `writeTable`로 직렬화+암호화+저장:
```
output/TBL/<Sheet>.txt
```
스키마 텍스트는 `proto/<Sheet>.proto`에도 저장하고(`writeSchema`), 버전 정보(`ver.Sheets`)에 크기/해시를 기록합니다.

### 5-3. 언어 테이블 출력 (export.go:96~115)

다국어 컬럼이 있으면, **각 언어마다** `[기본키 + 다국어 컬럼]` 테이블을 만듭니다 (`buildLangSheet`, export.go:187).

`buildLangSheet`는 각 행의 다국어 컬럼 값을 **번역 맵으로 치환**합니다 (`translate`, export.go:211). 즉 데이터 시트에는 `ITEM_SWORD` 같은 **키**가 들어 있고, 언어 맵(`addLangSheet`로 모은 `LocalizeKey → LocalizeValue`)을 통해 실제 번역 문자열로 바뀝니다. 맵에 없으면 키를 그대로 둡니다.

```
output/TBL/<lang>/<Sheet>.txt
```

### 5-4. 버전 파일 — `writeVersionFiles` (export.go:149)

- **`_version_.txt`**: `{ date, sheets{size,hash}, langs{...}, hash }`를 JSON으로 만들어 **암호화**해서 저장. `date`는 KST(`kstNow`, UTC+9), 전체 `hash`는 모든 데이터 시트의 **스키마(.proto 텍스트)를 정렬·연결한 MD5**입니다 (export.go:118).
- **`_support_.txt`**: 발견된 언어 목록(`langOrder`)을 **평문 JSON 배열**로 저장.

각 `size`/`hash`는 `hashKey`(crypto.go:104)로 계산 — 공백/개행/탭을 제거한 뒤 MD5 hex.

---

## 6. 직렬화 — `proto.go`

`serializeSheet(s)` (proto.go:63)가 시트를 protobuf 바이너리로 만듭니다. 사전 생성된 `.pb.go` 없이 **런타임에 동적으로** 디스크립터를 만드는 게 핵심입니다.

### 6-1. 컬럼 중복 제거 — `uniqueCols` (proto.go:17)

이름이 같은 컬럼을 순서 유지하며 dedup (원본 `toFlat`의 `pMap` 재현).

### 6-2. 디스크립터 구성 — `buildFileDescriptor` (proto.go:107)

시트 `Item`에 대해 두 개의 메시지를 가진 `FileDescriptorProto`를 만듭니다.

```proto
syntax = "proto3";
package tbl;

message CItem {            // 행 한 개
  int32  ItemID = 1;
  repeated int32 Reward = 2;
  float  Price = 3;
}
message Item {             // 테이블 전체
  repeated CItem Rows = 1;
}
```

- 컬럼 타입 → protobuf 타입은 `protoTypeEnum` 매핑 (`int→INT32`, `long→INT64`, `float→FLOAT`, `double→DOUBLE`, 그 외 `STRING`).
- `IsArray`면 `LABEL_REPEATED`, 아니면 `LABEL_OPTIONAL`.
- 필드 번호는 컬럼 순서대로 `i+1`.

### 6-3. 동적 메시지 채우기 (proto.go:67~98)

`protodesc.NewFile`로 디스크립터를 컴파일한 뒤, `dynamicpb.NewMessage`로 빈 메시지를 만들고 행을 채웁니다.

```go
list := tableMsg.Mutable("Rows").List()
for _, row := range s.Rows {
    rowMsg := dynamicpb.NewMessage(rowDesc)
    for _, col := range cols {
        if col.IsArray { /* List에 Append */ }
        else           { /* Set */ }
    }
    list.Append(rowMsg)
}
data, _ := proto.Marshal(tableMsg)
```

값 변환은 `protoValue`(proto.go:171)가 컬럼 타입에 맞는 `protoreflect.Value`로 캐스팅합니다. `toInt64`/`toFloat64`는 파싱 단계에서 들어온 `int64`/`float64`를 안전하게 변환합니다.

반환값은 **(스키마 텍스트, 바이너리)** 쌍 — 스키마 텍스트는 `buildProtoText`(proto.go:156)가 사람이 읽을 `.proto` 형태로 별도 생성합니다(참고/버전 해시용).

---

## 7. 암호화 — `crypto.go`

`writeTable`이 직렬화된 바이너리를 `aes.encodeAndEncrypt`로 암호화합니다.

### 파이프라인 (crypto.go:94)

```
AES-128-CBC( base64( gzip( base64( protobuf_binary ) ) ) )
```

원본 `gen_tbl.js`와 바이트 단위로 동일합니다:
1. 바이너리를 base64 인코딩.
2. 그 문자열을 gzip 압축.
3. gzip 결과를 다시 base64.
4. AES-128-CBC(PKCS#7 패딩, hex 키/iv) 암호화 → 결과를 base64 문자열로.

### 키/IV

`newAES128`(crypto.go:22)이 hex 문자열을 디코드, 둘 다 정확히 16바이트여야 합니다. 기본값은 config의 하드코딩 값(원본과 동일)이라 **클라이언트가 같은 키로 복호화**할 수 있습니다.

`decrypt`(crypto.go:55)는 역방향으로, 테스트(`TestCryptoPipelineRoundTrip`)에서 라운드트립을 검증합니다.

---

## 8. 출력물 정리

| 파일 | 내용 | 암호화 |
|------|------|:---:|
| `output/TBL/<Sheet>.txt` | 데이터 테이블 (protobuf) | O |
| `output/TBL/<lang>/<Sheet>.txt` | 언어별 번역 테이블 | O |
| `output/TBL/proto/<Sheet>.proto` | 참고용 스키마 | X |
| `output/TBL/_version_.txt` | 버전/해시 정보 | O |
| `output/TBL/_support_.txt` | 지원 언어 목록 | X (평문 JSON) |

---

## 9. 한눈에 보는 호출 그래프

```
main()                                  main.go
├─ loadConfig()                         config.go
├─ newGenerator()                       export.go → newAES128()      crypto.go
├─ sheets.NewClient()                   auth.go
│   ├─ credentialType()
│   ├─ [service account] DetectDefault
│   └─ [oauth2] oauthClient → loadToken / authorizeInteractive / saveToken
└─ for 그룹 × 탭:
    ├─ sheets.ListTabs()                reader.go
    ├─ sheets.ReadTab()                 reader.go
    ├─ newSheet()                       schema.go
    │   ├─ buildCols → newColumn → convertTo
    │   └─ toValue / toArrayValues
    ├─ gen.addLangSheet() | addDataSheet()   export.go
    └─ (순회 끝) gen.Export()           export.go
        ├─ splitLocalized()
        ├─ writeTable()
        │   ├─ serializeSheet()         proto.go
        │   │   ├─ uniqueCols / buildFileDescriptor / buildProtoText
        │   │   └─ protoValue
        │   └─ aes.encodeAndEncrypt()   crypto.go
        ├─ buildLangSheet() → translate()
        ├─ writeSchema()
        └─ writeVersionFiles()          → hashKey()  crypto.go
```