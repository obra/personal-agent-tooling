package fastmail

import (
	"strings"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// ParseSearchQuery maps the CLI's small query language onto an RFC 8621
// EmailFilterCondition. Free words match anywhere (text); from:, to:,
// subject: map to their fields; after:/before: take YYYY-MM-DD or a full
// ISO timestamp and become UTCDate bounds. Multiple conditions AND.
func ParseSearchQuery(q string) (any, error) {
	var conditions []any
	var words []string
	for _, tok := range strings.Fields(q) {
		var field, value string
		switch {
		case strings.HasPrefix(tok, "from:"):
			field, value = "from", strings.TrimPrefix(tok, "from:")
		case strings.HasPrefix(tok, "to:"):
			field, value = "to", strings.TrimPrefix(tok, "to:")
		case strings.HasPrefix(tok, "subject:"):
			field, value = "subject", strings.TrimPrefix(tok, "subject:")
		case strings.HasPrefix(tok, "after:"):
			d, err := parseUTCDate(strings.TrimPrefix(tok, "after:"))
			if err != nil {
				return nil, coscore.UsageError("after: needs YYYY-MM-DD or an ISO timestamp, got " + strings.TrimPrefix(tok, "after:"))
			}
			conditions = append(conditions, map[string]any{"after": d})
			continue
		case strings.HasPrefix(tok, "before:"):
			d, err := parseUTCDate(strings.TrimPrefix(tok, "before:"))
			if err != nil {
				return nil, coscore.UsageError("before: needs YYYY-MM-DD or an ISO timestamp, got " + strings.TrimPrefix(tok, "before:"))
			}
			conditions = append(conditions, map[string]any{"before": d})
			continue
		default:
			words = append(words, tok)
			continue
		}
		if value == "" {
			return nil, coscore.UsageError(tok + " needs a value")
		}
		conditions = append(conditions, map[string]any{field: value})
	}
	if len(words) > 0 {
		conditions = append(conditions, map[string]any{"text": strings.Join(words, " ")})
	}
	if len(conditions) == 0 {
		return nil, coscore.UsageError("empty query")
	}
	if len(conditions) == 1 {
		return conditions[0], nil
	}
	return map[string]any{"operator": "AND", "conditions": conditions}, nil
}

// parseUTCDate accepts YYYY-MM-DD or a full RFC 3339 timestamp and renders
// a JMAP UTCDate.
func parseUTCDate(v string) (string, error) {
	if t, err := time.Parse("2006-01-02", v); err == nil {
		return t.UTC().Format("2006-01-02T15:04:05Z"), nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC().Format("2006-01-02T15:04:05Z"), nil
	}
	return "", coscore.UsageError("unparseable date: " + v)
}
