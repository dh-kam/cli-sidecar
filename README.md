# cli-sidecar

CLI 기반 AI 코딩 어시스턴트(Claude CLI, Codex CLI, Gemini CLI 등)를 웹 API로 조종하는 사이드카 프로그램.

웹 요청을 받아서 CLI 도구에 텍스트를 입력하고, 결과를 다시 웹 응답으로 돌려줍니다.

## 동작 방식

```
웹 클라이언트 → HTTP 요청 → cli-sidecar → CLI 도구 실행 → 응답 캡처 → HTTP 응답
```

- 각 CLI 도구를 설정에 따라 `generic`, `tmux`, `pty` backend 중 하나로 제어
- 동기 실행(`/api/run`)과 SSE 스트리밍(`/api/stream`) 모두 지원
- 여러 세션을 동시에 관리 가능

## 설치

```bash
go install github.com/Bhattisahb121/cli-sidecar/cmd/cli-sidecar@latest
```

또는 소스에서 빌드:

```bash
git clone https://github.com/Bhattisahb121/cli-sidecar.git
cd cli-sidecar
make build
```

## 빠른 시작

```bash
# 설정 파일 생성
cli-sidecar init

# 서버 시작
cli-sidecar

# 다른 터미널에서 테스트
curl -X POST http://localhost:8830/api/run \
  -H "Content-Type: application/json" \
  -d '{"tool": "claude", "prompt": "explain goroutines in Go"}'
```

## API

### `GET /health`
헬스 체크

### `GET /api/tools`
등록된 도구 목록과 사용 가능 여부 확인

```json
[
  {"name": "claude", "available": true},
  {"name": "codex", "available": true},
  {"name": "gemini", "available": false}
]
```

### `POST /api/run`
프롬프트를 동기적으로 실행 (완료될 때까지 대기)

```bash
curl -X POST http://localhost:8830/api/run \
  -H "Content-Type: application/json" \
  -d '{"tool": "claude", "prompt": "hello world를 Go로 작성해줘"}'
```

응답:
```json
{
  "session_id": "sess_1234_1",
  "tool": "claude",
  "output": "package main\n\nimport \"fmt\"\n\nfunc main() {\n    fmt.Println(\"Hello, World!\")\n}"
}
```

### `POST /api/stream`
SSE 스트리밍으로 실시간 응답 수신

```bash
curl -N -X POST http://localhost:8830/api/stream \
  -H "Content-Type: application/json" \
  -d '{"tool": "claude", "prompt": "explain concurrency"}'
```

이벤트 형식:
```
event: session
data: sess_1234_1

event: token
data: {"text": "Concurrency is..."}

event: token
data: {"text": " the ability to..."}

event: done
data: complete
```

### Gemini 호환 API

Gemini SDK/REST 클라이언트가 쓰는 `generateContent` 형식을 `/gemini` 아래에서 제공합니다.

```bash
curl -X POST "http://localhost:8830/gemini/v1beta/models/gemini-2.5-flash:generateContent?key=your-token" \
  -H "Content-Type: application/json" \
  -d '{
    "contents": [
      {"parts": [{"text": "hello"}]}
    ]
  }'
```

응답은 Gemini `GenerateContentResponse`와 같은 형태의 `candidates[].content.parts[].text`에 담깁니다.

```json
{
  "candidates": [
    {
      "content": {
        "role": "model",
        "parts": [{"text": "hello"}]
      },
      "finishReason": "STOP",
      "index": 0
    }
  ]
}
```

스트리밍은 SSE로 동작합니다.

```bash
curl -N -X POST "http://localhost:8830/gemini/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse&key=your-token" \
  -H "Content-Type: application/json" \
  -d '{"contents":[{"parts":[{"text":"hello"}]}]}'
```

`/gemini/v1beta/models/{model}:generateContent`에서 `{model}`이 등록된 adapter 이름과 일치하면 해당 adapter를 사용합니다. 일치하지 않으면 available한 `gemini`, `gemini-tmux`, `gemini-pty` 순서로 선택합니다.

`auth_token`이 설정되어 있으면 기존 `Authorization: Bearer <token>` 방식과 Gemini API 스타일의 `?key=<token>` 방식을 모두 허용합니다.

### Gemini CLI HTTP Hook

Gemini CLI 소스나 설치된 bundle을 수정하지 않고, Node preload hook으로 Gemini CLI 내부 HTTP 흐름을 sidecar에 기록할 수 있습니다.

```bash
NODE_OPTIONS="--require /workspace/cli-sidecar/hooks/gemini-http-hook.cjs" \
CLI_SIDECAR_HOOK_URL="http://127.0.0.1:8830/api/hooks/http" \
CLI_SIDECAR_HOOK_AUTH="your-token" \
gemini
```

hook은 다음 계층을 관찰합니다.

- `globalThis.fetch`
- `undici` diagnostics channel
- `http.request`
- `https.request`

hook은 Gemini CLI 소스를 고치지 않으며, 요청/응답을 관찰해 sidecar에 POST만 합니다. 민감정보 redaction은 sidecar가 저장 전에 중앙 처리합니다.

최근 이벤트 조회:

```bash
curl -H "Authorization: Bearer your-token" \
  http://127.0.0.1:8830/api/hooks/http
```

이벤트 삭제:

```bash
curl -X DELETE -H "Authorization: Bearer your-token" \
  http://127.0.0.1:8830/api/hooks/http
```

config의 `max_hook_events`로 메모리에 보관할 최근 HTTP hook 이벤트 수를 제한할 수 있습니다.

### `GET /api/sessions`
모든 세션 목록

### `GET /api/sessions/:id`
특정 세션 조회

### `POST /api/sessions/:id/cancel`
실행 중인 세션 취소

### `DELETE /api/sessions/:id`
세션 삭제

## 설정

설정 파일: `~/.config/cli-sidecar/config.json`

```json
{
  "host": "127.0.0.1",
  "port": 8830,
  "auth_token": "",
  "max_request_bytes": 1048576,
  "max_prompt_bytes": 524288,
  "max_concurrent_runs": 4,
  "session_ttl_seconds": 3600,
  "tools": [
    {
      "name": "claude",
      "type": "generic",
      "command": "claude",
      "args": ["-p"],
      "enabled": true,
      "max_output_bytes": 10485760
    },
    {
      "name": "codex",
      "type": "generic",
      "command": "codex",
      "args": ["exec"],
      "enabled": true,
      "max_output_bytes": 10485760
    },
    {
      "name": "gemini",
      "type": "generic",
      "command": "gemini",
      "args": ["-p"],
      "enabled": true,
      "max_output_bytes": 10485760
    }
  ]
}
```

### 보안 및 제한

- `host` 기본값은 `127.0.0.1`입니다. `0.0.0.0` 등 외부 주소로 열면 로컬 CLI 실행 API가 네트워크에 노출됩니다.
- `auth_token`을 설정하면 `/api/*` 요청에 `Authorization: Bearer <token>` 헤더가 필요합니다. `/health`와 CORS preflight는 제외됩니다.
- 브라우저 CORS 요청은 `localhost`, `127.0.0.1`, `::1` origin만 허용됩니다.
- `max_request_bytes`는 HTTP 요청 body 크기 제한입니다.
- `max_prompt_bytes`는 prompt 문자열 크기 제한입니다.
- `max_concurrent_runs`는 동시에 실행 가능한 `/api/run`, `/api/stream` 작업 수입니다.
- `session_ttl_seconds`는 완료된 세션을 메모리에 보관하는 시간입니다. 실행 중인 세션은 TTL cleanup 대상이 아닙니다.
- `max_output_bytes`는 도구별 stdout/stderr 캡처 제한입니다.
- 도구별 `type`으로 backend를 선택합니다. 생략하면 `generic`입니다.

### Backend 선택

`generic`은 비대화형 CLI를 매 요청마다 실행하고 프롬프트를 마지막 인자로 전달합니다.

```json
{
  "name": "gemini",
  "type": "generic",
  "command": "gemini",
  "args": ["-p"],
  "enabled": true
}
```

`tmux`는 이미 떠 있는 tmux pane을 조작합니다. 로그인된 장기 실행 CLI 세션을 재사용할 때 적합합니다.

```json
{
  "name": "gemini-tmux",
  "type": "tmux",
  "tmux_target": "llm-gemini:0.0",
  "enabled": true,
  "capture_lines": 300,
  "settle_ms": 1000,
  "request_timeout_seconds": 60
}
```

`pty`는 sidecar가 직접 pseudo-terminal을 띄워 interactive CLI를 실행합니다. 매 요청마다 새 PTY 프로세스를 만들고, 완료 마커를 기준으로 응답을 회수합니다.

```json
{
  "name": "gemini-pty",
  "type": "pty",
  "command": "gemini",
  "args": [],
  "enabled": true,
  "pty_rows": 40,
  "pty_cols": 120,
  "submit": "\r",
  "cancel_sequence": "\u0003",
  "bracketed_paste": true,
  "capture_ansi": false,
  "request_timeout_seconds": 60,
  "startup_timeout_seconds": 30,
  "max_output_bytes": 10485760
}
```

토큰 사용 예:

```bash
curl -X POST http://localhost:8830/api/run \
  -H "Authorization: Bearer your-token" \
  -H "Content-Type: application/json" \
  -d '{"tool": "claude", "prompt": "explain goroutines"}'
```

에러 응답은 다음 형태입니다:

```json
{
  "error": "tool and prompt are required",
  "code": "missing_required_field",
  "status": 400
}
```

### 커스텀 도구 추가

어떤 CLI 도구든 추가할 수 있습니다. 프롬프트가 마지막 인자로 전달됩니다:

```json
{
  "name": "my-ai",
  "command": "/usr/local/bin/my-ai-tool",
  "args": ["--mode", "chat", "--query"],
  "env": {
    "MY_AI_KEY": "..."
  },
  "enabled": true,
  "max_output_bytes": 10485760
}
```

실행 시: `/usr/local/bin/my-ai-tool --mode chat --query "사용자 프롬프트"`

## 기본 도구별 CLI 명령

| 도구 | 실행 명령 | 비고 |
|------|-----------|------|
| Claude | `claude -p "prompt"` | 비대화형 모드, stdout 출력 |
| Codex | `codex exec "prompt"` | 비대화형, stderr에 진행 상황, stdout에 최종 결과 |
| Gemini | `gemini -p "prompt"` | 비대화형 모드, stdout 출력 |

## 환경 변수

| 변수 | 설명 |
|------|------|
| `CLI_SIDECAR_CONFIG` | 설정 파일 경로 (기본: `~/.config/cli-sidecar/config.json`) |

## 요구 사항

- Go 1.23+
- 사용하려는 CLI 도구가 PATH에 설치되어 있어야 함

## 라이선스

MIT
