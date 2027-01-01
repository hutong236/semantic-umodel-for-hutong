package audit

import (
	"regexp"
	"strings"
)

// redactedPlaceholder 替代一切敏感值。
const redactedPlaceholder = "[redacted]"

// sensitiveKeyFragments 命中即脱敏的键名片段（小写比较）。key_id 不含任何片段，不受影响。
var sensitiveKeyFragments = []string{
	"password", "passwd", "secret", "token", "authorization", "cookie", "credential", "session",
}

// truncationLimit 是单个字符串值的最大保留长度。
const truncationLimit = 2000

// sensitiveHeaderPatterns 匹配「键: 值」或「键=值」形态的敏感段落；替换时保留键与分隔符。
var sensitiveHeaderPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(authorization|cookie)\s*:\s*[^\s,;]+.*`),
	regexp.MustCompile(`(?i)(password|passwd|secret|token)\s*[=:]\s*[^\s&;]+`),
}

// sensitiveURLPattern 匹配 URL 内嵌 user:pass@ 的整个 URL，整体替换。
var sensitiveURLPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s/@:]+:[^\s/@]+@\S*`)

// RedactValue 深拷贝并脱敏任意值：map 键命中敏感片段替换为占位符；字符串超长截断。
// 返回结构不共享原 map/slice 的内存。
func RedactValue(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			if isSensitiveKey(k) {
				out[k] = redactedPlaceholder
				continue
			}
			out[k] = RedactValue(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = RedactValue(item)
		}
		return out
	case string:
		return truncate(RedactText(value))
	default:
		return v
	}
}

// RedactText 掩去日志文本中的凭据段落，供日志与错误消息使用。
func RedactText(s string) string {
	if s == "" {
		return s
	}
	out := sensitiveURLPattern.ReplaceAllString(s, redactedPlaceholder)
	for _, re := range sensitiveHeaderPatterns {
		out = re.ReplaceAllStringFunc(out, matchRedact)
	}
	return out
}

// matchRedact 保留键名与分隔符（含紧随的空格），只掩去值。
func matchRedact(match string) string {
	sep := strings.IndexAny(match, ":=")
	if sep < 0 {
		return redactedPlaceholder
	}
	end := sep + 1
	if end < len(match) && match[end] == ' ' {
		end++
	}
	return match[:end] + redactedPlaceholder
}

func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, frag := range sensitiveKeyFragments {
		if strings.Contains(lower, frag) {
			return true
		}
	}
	return false
}

func truncate(s string) string {
	if len(s) <= truncationLimit {
		return s
	}
	return s[:truncationLimit] + "...[truncated]"
}
