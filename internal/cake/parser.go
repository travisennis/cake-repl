package cake

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	maxJSONNesting        = 10000
	ndjsonBufferSize      = 64 << 10
	maxRetainedLineBuffer = 256 << 10
)

var errStopJSONScan = errors.New("stop JSON scan")

func ParseLine(line []byte) (Event, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return nil, nil
	}
	typ, err := extractType(trimmed)
	if err != nil {
		return nil, fmt.Errorf("malformed stream line: %w", err)
	}
	if typ == "" {
		return nil, fmt.Errorf("malformed stream line: missing type")
	}
	ev, err := decodeStreamEvent(trimmed, typ, "malformed stream line")
	if err != nil || ev != nil {
		return ev, err
	}
	if err := scanJSONObject(trimmed, nil); err != nil {
		return nil, fmt.Errorf("malformed stream line: %w", err)
	}
	return Unknown{Type: typ}, nil
}

func decodeStreamEvent(data []byte, typ, malformed string) (Event, error) {
	switch typ {
	case "task_start":
		return decodeJSONEvent[TaskStart](data, typ, malformed, "event")
	case "message":
		return decodeJSONEvent[Message](data, typ, malformed, "event")
	case "message_delta":
		return decodeJSONEvent[MessageDelta](data, typ, malformed, "event")
	case "message_aborted":
		return decodeJSONEvent[MessageAborted](data, typ, malformed, "event")
	case "reasoning":
		return decodeJSONEvent[Reasoning](data, typ, malformed, "event")
	case "session_meta":
		return decodeJSONEvent[SessionMeta](data, typ, malformed, "event")
	case "prompt_context":
		return decodeJSONEvent[PromptContext](data, typ, malformed, "event")
	case "skill_activated":
		return decodeJSONEvent[SkillActivated](data, typ, malformed, "event")
	case "mcp_tools_activated":
		return decodeJSONEvent[McpToolsActivated](data, typ, malformed, "event")
	case "replay_error":
		return decodeJSONEvent[ReplayError](data, typ, malformed, "event")
	case "function_call":
		return decodeJSONEvent[FunctionCall](data, typ, malformed, "event")
	case "function_call_output":
		return decodeJSONEvent[FunctionCallOutput](data, typ, malformed, "event")
	case "hook_event":
		return decodeJSONEvent[HookEvent](data, typ, malformed, "event")
	case "compaction":
		var ev Compaction
		if err := ev.UnmarshalJSON(data); err != nil {
			return nil, classifyDecodeError(malformed, "event", typ, err)
		}
		return ev, nil
	case "compaction_start":
		var ev CompactionStart
		if err := ev.UnmarshalJSON(data); err != nil {
			return nil, classifyDecodeError(malformed, "event", typ, err)
		}
		return ev, nil
	case "compaction_end":
		var ev CompactionEnd
		if err := ev.UnmarshalJSON(data); err != nil {
			return nil, classifyDecodeError(malformed, "event", typ, err)
		}
		return ev, nil
	case "task_complete":
		return decodeJSONEvent[TaskComplete](data, typ, malformed, "event")
	case "turn_usage":
		return decodeJSONEvent[TurnUsage](data, typ, malformed, "event")
	default:
		return nil, nil
	}
}

func decodeJSONEvent[T Event](data []byte, typ, malformed, kind string) (Event, error) {
	var ev T
	if err := json.Unmarshal(data, &ev); err != nil {
		return nil, classifyDecodeError(malformed, kind, typ, err)
	}
	return ev, nil
}

func classifyDecodeError(malformed, kind, typ string, err error) error {
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return fmt.Errorf("decoding %q %s: %w", typ, kind, err)
	}
	return fmt.Errorf("%s: %w", malformed, err)
}

func extractType(data []byte) (string, error) {
	typ := ""
	err := scanJSONObject(data, func(key, raw []byte, _ int) error {
		if !bytes.EqualFold(key, []byte("type")) || bytes.Equal(raw, []byte("null")) {
			return nil
		}
		var next string
		if err := json.Unmarshal(raw, &next); err != nil {
			return err
		}
		typ = next
		return errStopJSONScan
	})
	if err != nil && !errors.Is(err, errStopJSONScan) {
		return "", err
	}
	return typ, nil
}

func scanJSONObject(data []byte, visit func(key, raw []byte, arrayCount int) error) error {
	i := skipJSONSpace(data, 0)
	if i >= len(data) {
		return fmt.Errorf("unexpected end of JSON input")
	}
	if data[i] == 'n' {
		if len(data)-i >= 4 && bytes.Equal(data[i:i+4], []byte("null")) {
			if end := skipJSONSpace(data, i+4); end != len(data) {
				return fmt.Errorf("invalid character after top-level value")
			}
			return nil
		}
		return fmt.Errorf("invalid character 'n' looking for beginning of object")
	}
	if data[i] != '{' {
		return fmt.Errorf("cannot unmarshal JSON value into object")
	}
	i = skipJSONSpace(data, i+1)
	if i >= len(data) {
		return fmt.Errorf("unexpected end of JSON input")
	}
	if data[i] == '}' {
		i = skipJSONSpace(data, i+1)
		if i != len(data) {
			return fmt.Errorf("invalid character after top-level value")
		}
		return nil
	}
	for {
		if i >= len(data) || data[i] != '"' {
			return fmt.Errorf("invalid character looking for beginning of object key string")
		}
		keyStart := i
		keyEnd, err := scanJSONString(data, i)
		if err != nil {
			return err
		}
		key := data[keyStart+1 : keyEnd-1]
		if bytes.IndexByte(key, '\\') >= 0 {
			var decoded string
			if decodeErr := json.Unmarshal(data[keyStart:keyEnd], &decoded); decodeErr != nil {
				return decodeErr
			}
			key = []byte(decoded)
		}
		i = skipJSONSpace(data, keyEnd)
		if i >= len(data) || data[i] != ':' {
			return fmt.Errorf("invalid character after object key")
		}
		i = skipJSONSpace(data, i+1)
		valueStart := i
		valueEnd, arrayCount, err := scanJSONValue(data, i, 1)
		if err != nil {
			return err
		}
		if visit != nil {
			if err := visit(key, data[valueStart:valueEnd], arrayCount); err != nil {
				return err
			}
		}
		i = skipJSONSpace(data, valueEnd)
		if i >= len(data) {
			return fmt.Errorf("unexpected end of JSON input")
		}
		if data[i] == '}' {
			i = skipJSONSpace(data, i+1)
			if i != len(data) {
				return fmt.Errorf("invalid character after top-level value")
			}
			return nil
		}
		if data[i] != ',' {
			return fmt.Errorf("invalid character after object key:value pair")
		}
		i = skipJSONSpace(data, i+1)
		if i >= len(data) {
			return fmt.Errorf("unexpected end of JSON input")
		}
	}
}

func scanJSONValue(data []byte, i, depth int) (int, int, error) {
	if depth > maxJSONNesting {
		return i, 0, fmt.Errorf("exceeded max depth")
	}
	i = skipJSONSpace(data, i)
	if i >= len(data) {
		return i, 0, fmt.Errorf("unexpected end of JSON input")
	}
	switch data[i] {
	case '{':
		i = skipJSONSpace(data, i+1)
		if i >= len(data) {
			return i, 0, fmt.Errorf("unexpected end of JSON input")
		}
		if data[i] == '}' {
			return i + 1, 0, nil
		}
		for {
			if i >= len(data) || data[i] != '"' {
				return i, 0, fmt.Errorf("invalid character looking for beginning of object key string")
			}
			end, err := scanJSONString(data, i)
			if err != nil {
				return end, 0, err
			}
			i = skipJSONSpace(data, end)
			if i >= len(data) || data[i] != ':' {
				return i, 0, fmt.Errorf("invalid character after object key")
			}
			end, _, err = scanJSONValue(data, i+1, depth+1)
			if err != nil {
				return end, 0, err
			}
			i = skipJSONSpace(data, end)
			if i >= len(data) {
				return i, 0, fmt.Errorf("unexpected end of JSON input")
			}
			if data[i] == '}' {
				return i + 1, 0, nil
			}
			if data[i] != ',' {
				return i, 0, fmt.Errorf("invalid character after object key:value pair")
			}
			i = skipJSONSpace(data, i+1)
			if i >= len(data) {
				return i, 0, fmt.Errorf("unexpected end of JSON input")
			}
		}
	case '[':
		i = skipJSONSpace(data, i+1)
		if i >= len(data) {
			return i, 0, fmt.Errorf("unexpected end of JSON input")
		}
		if data[i] == ']' {
			return i + 1, 0, nil
		}
		count := 0
		for {
			end, _, err := scanJSONValue(data, i, depth+1)
			if err != nil {
				return end, count, err
			}
			count++
			i = skipJSONSpace(data, end)
			if i >= len(data) {
				return i, count, fmt.Errorf("unexpected end of JSON input")
			}
			if data[i] == ']' {
				return i + 1, count, nil
			}
			if data[i] != ',' {
				return i, count, fmt.Errorf("invalid character after array element")
			}
			i = skipJSONSpace(data, i+1)
			if i >= len(data) {
				return i, count, fmt.Errorf("unexpected end of JSON input")
			}
		}
	case '"':
		end, err := scanJSONString(data, i)
		return end, 0, err
	case 't':
		end, err := scanJSONLiteral(data, i, "true")
		return end, 0, err
	case 'f':
		end, err := scanJSONLiteral(data, i, "false")
		return end, 0, err
	case 'n':
		end, err := scanJSONLiteral(data, i, "null")
		return end, 0, err
	default:
		if data[i] == '-' || (data[i] >= '0' && data[i] <= '9') {
			end, err := scanJSONNumber(data, i)
			return end, 0, err
		}
		return i, 0, fmt.Errorf("invalid character %q looking for beginning of value", data[i])
	}
}

func scanJSONLiteral(data []byte, i int, literal string) (int, error) {
	if len(data)-i < len(literal) || !bytes.Equal(data[i:i+len(literal)], []byte(literal)) {
		return i, fmt.Errorf("invalid literal looking for beginning of value")
	}
	return i + len(literal), nil
}

func scanJSONNumber(data []byte, i int) (int, error) {
	if data[i] == '-' {
		i++
		if i >= len(data) {
			return i, fmt.Errorf("unexpected end of JSON input")
		}
	}
	switch {
	case data[i] == '0':
		i++
	case data[i] >= '1' && data[i] <= '9':
		i++
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
	default:
		return i, fmt.Errorf("invalid character in numeric literal")
	}
	if i < len(data) && data[i] == '.' {
		i++
		fraction := i
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
		if i == fraction {
			return i, fmt.Errorf("invalid character after decimal point")
		}
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		exponent := i
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
		if i == exponent {
			return i, fmt.Errorf("invalid character in exponent")
		}
	}
	return i, nil
}

func scanJSONString(data []byte, i int) (int, error) {
	if i >= len(data) || data[i] != '"' {
		return i, fmt.Errorf("invalid character looking for beginning of string")
	}
	i++
	for i < len(data) {
		if len(data)-i >= 8 && !hasStringSpecial(binary.LittleEndian.Uint64(data[i:i+8])) {
			i += 8
			continue
		}
		c := data[i]
		switch {
		case c == '"':
			return i + 1, nil
		case c == '\\':
			i++
			if i >= len(data) {
				return i, fmt.Errorf("unexpected end of JSON input")
			}
			switch data[i] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				i++
			case 'u':
				if i+4 >= len(data) {
					return i, fmt.Errorf("invalid character in unicode escape")
				}
				for j := 1; j <= 4; j++ {
					if !isHexDigit(data[i+j]) {
						return i, fmt.Errorf("invalid character in unicode escape")
					}
				}
				i += 5
			default:
				return i, fmt.Errorf("invalid character %q in string escape code", data[i])
			}
		case c < 0x20:
			return i, fmt.Errorf("invalid character %q in string literal", c)
		default:
			i++
		}
	}
	return i, fmt.Errorf("unexpected end of JSON input")
}

func hasStringSpecial(w uint64) bool {
	const (
		low  = 0x0101010101010101
		high = 0x8080808080808080
	)
	control := (w - low*0x20) & ^w & high
	quote := w ^ (low * 0x22)
	quoteZero := (quote - low) & ^quote & high
	slash := w ^ (low * 0x5c)
	slashZero := (slash - low) & ^slash & high
	return control|quoteZero|slashZero != 0
}

func skipJSONSpace(data []byte, i int) int {
	for i < len(data) {
		switch data[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			return i
		}
	}
	return i
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

type ndjsonReader struct {
	reader *bufio.Reader
	line   []byte
}

func newNDJSONReader(r io.Reader) *ndjsonReader {
	return &ndjsonReader{reader: bufio.NewReaderSize(r, ndjsonBufferSize)}
}

func (r *ndjsonReader) next() ([]byte, error) {
	if cap(r.line) > maxRetainedLineBuffer {
		r.line = nil
	} else {
		r.line = r.line[:0]
	}
	for {
		fragment, err := r.reader.ReadSlice('\n')
		if len(fragment) > 0 {
			if len(r.line) == 0 && err == nil {
				return fragment, nil
			}
			r.line = append(r.line, fragment...)
		}
		if err == nil {
			return r.line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(r.line) > 0 {
			return r.line, err
		}
		return nil, err
	}
}
