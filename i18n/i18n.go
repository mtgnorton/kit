package i18n

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
)

// contextKey 私有类型，防止 key 冲突
type contextKey struct{}

var langCtxKey = contextKey{}

// I18n 是核心容器
type I18n struct {
	// data 结构: map[Language]map[Key]Message
	data        map[Lang]map[string]string
	defaultLang Lang
	mu          sync.RWMutex
}

// New 创建一个新的 I18n 实例
// defaultLang: 当找不到对应语言时的兜底语言
func New(defaultLang Lang) *I18n {
	return &I18n{
		data:        make(map[Lang]map[string]string),
		defaultLang: defaultLang,
	}
}

// Load 从 fs.FS 加载语言文件
// 目录结构为 "lang/lang.json"，例如 "zh/zh.json", "en/en.json"
func (s *I18n) Load(sys fs.FS, dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return fs.WalkDir(sys, dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".json" {
			return nil
		}

		// 解析语言代码：从目录名提取，例如 "zh/zh.json" -> lang = "zh"
		// 使用父目录名作为语言代码
		langStr := filepath.Base(filepath.Dir(path))
		lang := Lang(langStr)

		// 读取文件
		content, err := fs.ReadFile(sys, path)
		if err != nil {
			return err
		}

		// 解析 JSON
		var messages map[string]string
		if err := json.Unmarshal(content, &messages); err != nil {
			return fmt.Errorf("failed to unmarshal %s: %w", path, err)
		}

		// 存入内存
		if _, ok := s.data[lang]; !ok {
			s.data[lang] = make(map[string]string)
		}
		for k, v := range messages {
			s.data[lang][k] = v
		}

		return nil
	})
}

// Add 手动添加单条翻译 (方便测试或动态更新)
func (s *I18n) Add(lang Lang, key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.data[lang]; !ok {
		s.data[lang] = make(map[string]string)
	}
	s.data[lang][key] = value
}

// T (Translate) 核心翻译方法
// 从 Context 获取语言，如果 Context 没有，使用 defaultLang
func (s *I18n) T(ctx context.Context, key string, args ...any) string {
	// 1. 从 Context 获取当前请求的语言
	lang := s.GetLangFromContext(ctx)
	if lang == "" {
		lang = s.defaultLang
	}

	return s.Translate(lang, key, args...)
}

// Translate 指定语言进行翻译 (底层方法)
// 如果指定语言没有对应翻译，会尝试 fallback 到 defaultLang
func (s *I18n) Translate(lang Lang, key string, args ...any) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// 1. 尝试获取指定语言的翻译
	if msgMap, ok := s.data[lang]; ok {
		if val, ok := msgMap[key]; ok {
			return format(val, args...)
		}
	}

	// 2. 如果指定语言没找到，尝试 fallback 到 defaultLang
	if lang != s.defaultLang {
		if msgMap, ok := s.data[s.defaultLang]; ok {
			if val, ok := msgMap[key]; ok {
				return format(val, args...)
			}
		}
	}

	// 3. 都没找到，返回 key 本身
	return format(key, args...)
}

// HasKey 检查指定语言是否包含某个翻译键
func (s *I18n) HasKey(lang Lang, key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if msgMap, ok := s.data[lang]; ok {
		_, exists := msgMap[key]
		return exists
	}
	return false
}

// Languages 返回所有已加载的语言列表
func (s *I18n) Languages() []Lang {
	s.mu.RLock()
	defer s.mu.RUnlock()
	langs := make([]Lang, 0, len(s.data))
	for lang := range s.data {
		langs = append(langs, lang)
	}
	return langs
}

// WithLang 将语言注入 Context
func (s *I18n) WithLang(ctx context.Context, lang Lang) context.Context {
	return context.WithValue(ctx, langCtxKey, lang)
}

// GetLangFromContext 从 Context 提取语言
func (s *I18n) GetLangFromContext(ctx context.Context) Lang {
	if val, ok := ctx.Value(langCtxKey).(Lang); ok {
		return val
	}
	return ""
}

func format(format string, args ...any) string {
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}
