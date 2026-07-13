package langspec

import (
	"strings"
)

// NormalizeTypeName 全局通用类型标准化工具，
// 剔除泛型、数组、空值标记、指针、命名空间前缀，仅保留末尾裸类型名
func NormalizeTypeName(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	for {
		switch {
		case strings.HasPrefix(t, "&"), strings.HasPrefix(t, "*"):
			t = strings.TrimSpace(t[1:])
			continue
		case strings.HasPrefix(t, "mut "):
			t = strings.TrimSpace(t[4:])
			continue
		case strings.HasPrefix(t, "dyn "):
			t = strings.TrimSpace(t[4:])
			continue
		case strings.HasPrefix(t, "impl "):
			t = strings.TrimSpace(t[5:])
			continue
		}
		break
	}
	if i := strings.IndexAny(t, "<(["); i >= 0 {
		t = t[:i]
	}
	t = strings.TrimSuffix(strings.TrimSuffix(t, "?"), "!")
	if i := strings.LastIndex(t, "::"); i >= 0 {
		t = t[i+2:]
	}
	if i := strings.LastIndex(t, "."); i >= 0 {
		t = t[i+1:]
	}
	return strings.TrimSpace(t)
}

// Normalize 调用当前语言自定义类型标准化函数，未自定义则使用全局默认标准化逻辑
func (s *LangSpec) Normalize(t string) string {
	if s.NormalizeType != nil {
		return s.NormalizeType(t)
	}
	return NormalizeTypeName(t)
}

// Handles 判断当前语言配置是否支持指定语言标识
func (s *LangSpec) Handles(lang string) bool {
	for _, l := range s.Languages {
		if l == lang {
			return true
		}
	}
	return false
}
