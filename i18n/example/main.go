package main

import (
	"embed"
	"fmt"
	"net/http"

	"github.com/mtgnorton/k/i18n"
)

//go:embed locales/*/*.json
var localeFS embed.FS

// Server 持有静态依赖
type Server struct {
	translator *i18n.I18n
}

func main() {
	// 1. 初始化 i18n 实例 (静态资源)
	// 默认语言为英语
	translator := i18n.New(i18n.LangEn)

	// 2. 加载翻译文件 (使用 embed.FS，路径是 locales 目录)
	if err := translator.Load(localeFS, "locales"); err != nil {
		panic(err)
	}

	srv := &Server{
		translator: translator,
	}

	// 3. 设置路由和中间件
	http.HandleFunc("/", srv.I18nMiddleware(srv.HandleHello))

	fmt.Println("Server running on :8081")
	if err := http.ListenAndServe(":8081", nil); err != nil {
		panic(err)
	}
}

// Middleware: 解析 Accept-Language 并注入 Context
func (s *Server) I18nMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// 1. 获取用户语言偏好 (这里简单演示取 Query，实际可取 Header: Accept-Language)
		langStr := r.URL.Query().Get("lang")
		if langStr == "" {
			langStr = "en" // 或者不做处理，让 T 方法用 default
		}

		// 2. 注入 Context (关键步骤!)
		// 注意：这里使用的是 s.translator 提供的方法，保证 key 的一致性
		ctx := s.translator.WithLang(r.Context(), i18n.Lang(langStr))

		// 3. 传递新的 Context
		next(w, r.WithContext(ctx))
	}
}

// Handler: 业务逻辑
func (s *Server) HandleHello(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 1. 直接调用 T，不需要手动传 lang，它会自动从 ctx 拿
	// 假设 json 里有: {"welcome": "你好, %s"}
	msg := s.translator.T(ctx, "welcome", "Developer")

	w.Write([]byte(msg))
}
