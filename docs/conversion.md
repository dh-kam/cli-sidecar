# CLI Sidecar - API Format Conversion Reference

## Overview

cli-sidecar acts as a universal proxy that accepts requests in Gemini, OpenAI, or Anthropic API format,
converts them to a canonical intermediate representation, and relays them to the underlying CLI tool
(which uses its own auth - e.g., Gemini CLI with OAuth).

The canonical model is the union of all three API formats. Each format-specific transformer converts to/from this model.

## Architecture

```
SDK Request (Gemini/OpenAI/Anthropic)
    │
    ▼
┌──────────────────┐
│ Format-specific  │  Parse wire format → canonical.Request
│ Transformer      │
└────────┬─────────┘
         │
         ▼
┌──────────────────┐
│ Canonical Model  │  Format-agnostic intermediate representation
└────────┬─────────┘
         │
         ▼
┌──────────────────┐
│ Format-specific  │  canonical.Response → wire format
│ Transformer      │
└──────────────────┘
    │
    ▼
SDK Response (Gemini/OpenAI/Anthropic)
```

---

## 1. Authentication Header Conversion

|            | Gemini                              | OpenAI                        | Anthropic                       |
|------------|-------------------------------------|-------------------------------|---------------------------------|
| **Header** | `x-goog-api-key: KEY`              | `Authorization: Bearer KEY`   | `x-api-key: KEY`               |
| **Extra**  | OAuth: `Authorization: Bearer <token>` | —                           | `anthropic-version: 2023-06-01` |

### Conversion Rules

| From → To      | Header Transform                                        |
|-----------------|---------------------------------------------------------|
| Gemini → API    | Sidecar accepts `x-goog-api-key` or `?key=` param      |
| OpenAI → API    | Sidecar accepts `Authorization: Bearer <sidecar-key>`   |
| Anthropic → API | Sidecar accepts `x-api-key: <sidecar-key>`              |

> **Note**: The sidecar uses its own auth token. The actual upstream API auth is handled by the CLI tool (e.g., Gemini CLI OAuth).

---

## 2. Request Structure Conversion

| Item              | Gemini                                        | OpenAI                                       | Anthropic                          |
|-------------------|-----------------------------------------------|----------------------------------------------|------------------------------------|
| **Endpoint**      | `/v1beta/models/{model}:generateContent`     | `/v1/chat/completions`                       | `/v1/messages`                     |
| **Message array** | `contents` (role: user/model)                | `messages` (role: system/user/assistant/tool) | `messages` (role: user/assistant)  |
| **System prompt** | `systemInstruction.parts[].text`             | `messages[0].role="system"`                  | Top-level `system` parameter       |
| **Role mapping**  | `model` ↔ `assistant`                        | `assistant` ↔ `model`                        | `assistant` (same)                 |

### Role Mapping Table

| Canonical    | Gemini   | OpenAI       | Anthropic   |
|-------------|----------|--------------|-------------|
| `system`    | systemInstruction | system/developer | `system` param (not in messages) |
| `user`      | user     | user         | user        |
| `assistant` | model    | assistant    | assistant   |
| (tool result) | user role, functionResponse part | `tool` role | user message, tool_result block |

### Request Body Mapping

```
Gemini                          Canonical                       OpenAI                          Anthropic
─────────                       ─────────                       ──────                          ─────────
contents[]                      messages[]                      messages[]                      messages[]
  .role                           .role                           .role                           .role
  .parts[]                        .content[]                      .content (string|array)         .content (array)
systemInstruction               system                          messages[0].role="system"       system (top-level)
generationConfig.temperature    temperature                     temperature                     temperature
generationConfig.topP           top_p                           top_p                           top_p
generationConfig.maxOutputTokens max_tokens                     max_completion_tokens           max_tokens
generationConfig.stopSequences  stop_sequences                  stop                            stop_sequences
tools[].functionDeclarations[]  tools[]                         tools[].function{}              tools[].input_schema
toolConfig                      tool_choice                     tool_choice                     tool_choice
```

---

## 3. Content Part Conversion

### Text

| Format    | Wire                                    | Canonical                    |
|-----------|-----------------------------------------|------------------------------|
| Gemini    | `{"text": "hello"}`                    | `{type:"text", text:"hello"}`|
| OpenAI    | `{"type":"text", "text":"hello"}`      | `{type:"text", text:"hello"}`|
| Anthropic | `{"type":"text", "text":"hello"}`      | `{type:"text", text:"hello"}`|

### Image

| Format    | Wire                                                                              | Canonical                                              |
|-----------|-----------------------------------------------------------------------------------|--------------------------------------------------------|
| Gemini    | `{"inlineData": {"mimeType":"image/png", "data":"base64..."}}`                   | `{type:"image", image:{source_type:"base64", data, mime_type}}` |
| OpenAI    | `{"type":"image_url", "image_url":{"url":"data:image/png;base64,..."}}`          | `{type:"image", image:{source_type:"base64", data, mime_type}}` |
| Anthropic | `{"type":"image", "source":{"type":"base64", "media_type":"image/png", "data":"..."}}` | `{type:"image", image:{source_type:"base64", data, mime_type}}` |

### File Reference

| Format    | Wire                                                          | Canonical                                    |
|-----------|---------------------------------------------------------------|----------------------------------------------|
| Gemini    | `{"fileData": {"fileUri":"https://...", "mimeType":"..."}}`  | `{type:"image", image:{source_type:"url", url}}` |
| OpenAI    | `{"type":"image_url", "image_url":{"url":"https://..."}}`    | `{type:"image", image:{source_type:"url", url}}` |
| Anthropic | `{"type":"image", "source":{"type":"url", "url":"https://..."}}` | `{type:"image", image:{source_type:"url", url}}` |

---

## 4. Tool Calling Conversion (Most Complex)

### Tool Definition

```
Gemini                                    OpenAI                                 Anthropic
──────                                    ──────                                 ─────────
tools: [{                                 tools: [{                              tools: [{
  functionDeclarations: [{                  type: "function",                      name: "get_weather",
    name: "get_weather",                    function: {                            description: "Get weather",
    description: "Get weather",               name: "get_weather",                 input_schema: {
    parameters: {                             description: "Get weather",            type: "object",
      type: "object",                         parameters: {                          properties: {
      properties: {                             type: "object",                        location: {type: "string"}
        location: {type: "string"}              properties: {                        },
      },                                          location: {type: "string"}         required: ["location"]
      required: ["location"]                    },                                  }
    }                                           required: ["location"]
  }]                                          }]
}]                                        }]
```

### Tool Call (Assistant Response)

```
Gemini                                    OpenAI                                 Anthropic
──────                                    ──────                                 ─────────
parts: [{                                 message: {                             content: [{
  functionCall: {                           tool_calls: [{                         type: "tool_use",
    name: "get_weather",                      id: "call_abc123",                    id: "toolu_01D7...",
    args: {location: "Tokyo"},                type: "function",                     name: "get_weather",
    id: "call_xyz789"                         function: {                           input: {location: "Tokyo"}
  }                                             name: "get_weather",              }]
}]                                              arguments: "{\"location\":\"Tokyo\"}"
                                              }]
                                          }]
```

Key differences:
- **Gemini**: `args` is a parsed JSON object; `id` is optional
- **OpenAI**: `arguments` is a JSON **string** (not parsed); `id` is required
- **Anthropic**: `input` is a parsed JSON object; `id` is required (format: `toolu_...`)

### Tool Result (User Message)

```
Gemini                                    OpenAI                                 Anthropic
──────                                    ──────                                 ─────────
contents: [{                              messages: [{                           messages: [{
  role: "user",                             role: "tool",                          role: "user",
  parts: [{                                 tool_call_id: "call_abc123",           content: [{
    functionResponse: {                      content: "{\"temp\":\"22C\"}"           type: "tool_result",
      name: "get_weather",                 }]                                       tool_use_id: "toolu_01D7...",
      id: "call_xyz789",                                                           content: "{\"temp\":\"22C\"}"
      response: {temp: "22C"}                                                    }]
    }                                                                           }]
  }]
}]
```

Key differences:
- **Gemini**: Result is a parsed JSON object in `response` field, sent as `user` role
- **OpenAI**: Result is a JSON **string** in `content`, uses separate `tool` role with `tool_call_id`
- **Anthropic**: Result is a string in `content`, sent as `user` role with `tool_use_id`

### Tool Choice Mapping

| Canonical     | Gemini (`toolConfig.functionCallingConfig.mode`) | OpenAI (`tool_choice`)       | Anthropic (`tool_choice.type`) |
|---------------|--------------------------------------------------|------------------------------|--------------------------------|
| `auto`        | AUTO                                             | "auto"                       | auto                           |
| `required`    | ANY                                              | "required"                   | any                            |
| `none`        | NONE                                             | "none"                       | none                           |
| `tool:{name}` | AUTO + allowedFunctionNames:[name]               | {type:"function",name}       | {type:"tool",name}            |

---

## 5. Streaming Conversion

### Protocol Comparison

|              | Gemini                        | OpenAI                          | Anthropic                              |
|--------------|-------------------------------|---------------------------------|----------------------------------------|
| **Protocol** | SSE (`data: {json}\n\n`)     | SSE + `data: [DONE]`           | SSE typed events                       |
| **Chunk**    | Full response per chunk       | Delta incremental              | content_block_delta                    |
| **Events**   | None                          | `chat.completion.chunk`        | message_start, content_block_start,   |
|              |                               |                                 | content_block_delta, content_block_stop, |
|              |                               |                                 | message_delta, message_stop            |

### Gemini Stream Format
```
data: {"candidates":[{"content":{"role":"model","parts":[{"text":"Hello"}]},"finishReason":"","index":0}]}

data: {"candidates":[{"content":{"role":"model","parts":[{"text":" world"}]},"finishReason":"","index":0}]}

data: {"candidates":[{"content":{"role":"model","parts":[{"text":""}]},"finishReason":"STOP","index":0}]}
```

### OpenAI Stream Format
```
data: {"id":"chatcmpl-xxx","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}

data: {"id":"chatcmpl-xxx","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}

data: {"id":"chatcmpl-xxx","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]
```

### Anthropic Stream Format
```
event: message_start
data: {"type":"message_start","message":{"id":"msg_xxx","role":"assistant","content":[],"model":"claude-sonnet-4"}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}

event: message_stop
data: {"type":"message_stop"}
```

### Tool Call Streaming

**OpenAI** (arguments streamed incrementally):
```
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_abc","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"loc"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ation\":\"Tokyo\"}"}}]}}]}
```

**Anthropic** (partial JSON in input_json_delta):
```
event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_xxx","name":"get_weather","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"location\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Tokyo\"}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}
```

---

## 6. Response Conversion

### Finish Reason Mapping

| Canonical   | Gemini      | OpenAI           | Anthropic      |
|-------------|-------------|------------------|----------------|
| `stop`      | STOP        | stop             | end_turn       |
| `length`    | MAX_TOKENS  | length           | max_tokens     |
| `tool_call` | STOP        | tool_calls       | tool_use       |
| `safety`    | SAFETY      | content_filter   | refusal        |

### Usage Mapping

| Canonical       | Gemini                   | OpenAI              | Anthropic          |
|-----------------|--------------------------|---------------------|--------------------|
| input_tokens    | promptTokenCount         | prompt_tokens       | input_tokens       |
| output_tokens   | candidatesTokenCount     | completion_tokens   | output_tokens      |

---

## 7. Anthropic-Specific Features

### Extended Thinking

Anthropic supports `thinking` content blocks that expose reasoning:

```json
// Request
{"thinking": {"type": "enabled", "budget_tokens": 16000}}

// Response
{"content": [
  {"type": "thinking", "thinking": "Let me reason...", "signature": "EqQBCg..."},
  {"type": "text", "text": "The answer is..."}
]}
```

- **Gemini equivalent**: `thinkingConfig.includeThoughts: true` → parts with `thought: true`
- **OpenAI equivalent**: Reasoning models (o3/o4) count reasoning tokens but don't expose content

### Prefilled Assistant Response

Anthropic allows ending messages with an assistant message to constrain output.
- **Gemini**: No direct equivalent
- **OpenAI**: No direct equivalent (but can use `response_format` for structured output)

---

## 8. Implementation Files

| File                          | Purpose                                      |
|-------------------------------|----------------------------------------------|
| `internal/transformer/canonical.go` | Canonical types (Message, ContentBlock, etc.) |
| `internal/transformer/gemini.go`    | Gemini ↔ Canonical converters               |
| `internal/transformer/openai.go`    | OpenAI ↔ Canonical converters               |
| `internal/transformer/anthropic.go` | Anthropic ↔ Canonical converters            |
| `internal/server/openai.go`         | OpenAI `/openai/v1/chat/completions` handler |
| `internal/server/anthropic.go`      | Anthropic `/anthropic/v1/messages` handler   |
| `internal/server/compat_utils.go`   | Shared utils (canonicalToPrompt, selectToolForModel, writeSSE) |
| `docs/conversion.md`          | This reference document                      |

---

## 9. API Endpoint Summary

| Endpoint | Method | Auth | Format |
|----------|--------|------|--------|
| `/gemini/{version}/models/{model}:generateContent` | POST | `x-goog-api-key` or `?key=` | Gemini |
| `/gemini/{version}/models/{model}:streamGenerateContent` | POST | same | Gemini SSE |
| `/openai/v1/chat/completions` | POST | `Authorization: Bearer` | OpenAI |
| `/openai/v1/models` | GET | same | OpenAI |
| `/anthropic/v1/messages` | POST | `x-api-key` | Anthropic |

All endpoints accept the sidecar's auth token regardless of format-specific header name.
