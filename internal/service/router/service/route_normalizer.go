package service

import (
	"net/http"
	"strings"
	"sync"

	localConstant "github.com/rendau/spine/internal/service/router/service/constant"
)

type methodLimiter struct {
	limit    int
	mu       sync.RWMutex
	byTarget map[string]map[string]struct{}
}

func newMethodLimiter(limit int) *methodLimiter {
	if limit <= 0 {
		limit = localConstant.MaxTrackedMethodsPerTarget
	}
	return &methodLimiter{
		limit:    limit,
		byTarget: make(map[string]map[string]struct{}),
	}
}

func (l *methodLimiter) resolve(target, candidate string, isGRPC bool, httpVerb string) string {
	if target == "" || target == localConstant.TargetUnknown {
		if isGRPC {
			return "/OTHER"
		}
		if httpVerb == "" {
			return "OTHER"
		}
		return httpVerb
	}

	l.mu.RLock()
	if set, ok := l.byTarget[target]; ok {
		if _, exists := set[candidate]; exists {
			l.mu.RUnlock()
			return candidate
		}
		if len(set) >= l.limit {
			l.mu.RUnlock()
			return overflowMethodLabel(isGRPC, httpVerb)
		}
	}
	l.mu.RUnlock()

	l.mu.Lock()
	defer l.mu.Unlock()

	set, ok := l.byTarget[target]
	if !ok {
		set = make(map[string]struct{}, 16)
		l.byTarget[target] = set
	}
	if _, exists := set[candidate]; exists {
		return candidate
	}
	if len(set) >= l.limit {
		return overflowMethodLabel(isGRPC, httpVerb)
	}
	set[candidate] = struct{}{}
	return candidate
}

func overflowMethodLabel(isGRPC bool, httpVerb string) string {
	if isGRPC {
		return "/OTHER"
	}
	if httpVerb == "" || httpVerb == "OTHER" {
		return "OTHER"
	}
	return httpVerb + " /*"
}

// NormalizeRouteLabel приводит входящий HTTP или gRPC запрос к безопасному для метрик шаблону маршрута.
func NormalizeRouteLabel(httpMethod, urlPath string, isGRPC bool) (label string, verb string) {
	if isGRPC {
		p := strings.TrimSpace(urlPath)
		if isCleanGRPCPath(p) {
			return p, ""
		}
		return "/OTHER", ""
	}

	switch httpMethod {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodHead, http.MethodOptions:
		verb = httpMethod
	default:
		return "OTHER", "OTHER"
	}

	normPath := NormalizeHTTPPath(urlPath)
	return verb + " " + normPath, verb
}

func isCleanGRPCPath(p string) bool {
	if len(p) <= 1 || len(p) > 160 || p[0] != '/' || strings.Count(p, "/") != 2 {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c <= 0x20 || c >= 0x7f || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// NormalizeHTTPPath заменяет динамические сегменты пути (числовые ID, UUID, хэши, токены) на плейсхолдеры.
func NormalizeHTTPPath(rawPath string) string {
	trimmed := strings.Trim(rawPath, "/")
	if trimmed == "" {
		return "/"
	}

	var b strings.Builder
	b.Grow(min(len(trimmed)+2, 96))

	segCount := 0
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == "" {
			continue
		}
		if segCount >= localConstant.MaxNormalizedPathSegments {
			b.WriteString("/*")
			break
		}
		b.WriteByte('/')
		b.WriteString(classifyPathSegment(seg))
		segCount++
	}

	if b.Len() == 0 {
		return "/"
	}
	return b.String()
}

func classifyPathSegment(seg string) string {
	n := len(seg)
	if n > localConstant.MaxPathSegmentLen {
		return ":param"
	}

	if isUUIDSegment(seg) {
		return ":uuid"
	}

	allDigits := true
	allHex := true
	digits := 0
	letters := 0

	for i := 0; i < n; i++ {
		c := seg[i]
		// Не-ASCII или нестандартные символы в сегменте URL трактуем как параметр
		if c <= 0x20 || c >= 0x7f {
			return ":param"
		}
		switch {
		case c >= '0' && c <= '9':
			digits++
		case (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'):
			allDigits = false
			letters++
		case (c >= 'g' && c <= 'z') || (c >= 'G' && c <= 'Z'):
			allDigits = false
			allHex = false
			letters++
		case c == '-' || c == '_' || c == '.' || c == '~':
			allDigits = false
			allHex = false
		default:
			return ":param"
		}
	}

	if allDigits && digits > 0 {
		return ":id"
	}

	// Mongo ObjectId (24 hex), MD5 (32 hex), trace/commit хэши (>= 16 hex)
	if allHex && n >= 16 && digits > 0 {
		return ":id"
	}

	// Смешанные идентификаторы: даты 2026-12-18, заказы ORD-2026-991, NanoID/токены
	if digits >= 3 || (n >= 20 && digits >= 1 && letters >= 1) {
		return ":id"
	}

	return seg
}

func isUUIDSegment(s string) bool {
	if len(s) == 36 {
		for i := 0; i < 36; i++ {
			c := s[i]
			if i == 8 || i == 13 || i == 18 || i == 23 {
				if c != '-' {
					return false
				}
				continue
			}
			if !isHexByte(c) {
				return false
			}
		}
		return true
	}
	if len(s) == 32 {
		hasDigit := false
		for i := 0; i < 32; i++ {
			c := s[i]
			if !isHexByte(c) {
				return false
			}
			if c >= '0' && c <= '9' {
				hasDigit = true
			}
		}
		return hasDigit
	}
	return false
}

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
