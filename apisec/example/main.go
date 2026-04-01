package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"gitlab.fx696.com/trade/kit/apisec"
)

const (
	defaultAddr      = ":18080"
	publicUserSecret = "public-demo-secret"
)

type jsonResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

type sessionReq struct {
	UID int64 `json:"uid"`
}

type memoryStore struct {
	mu      sync.Mutex
	secrets map[int64]apisec.UserSecretState
	signs   map[string]time.Time
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		secrets: make(map[int64]apisec.UserSecretState),
		signs:   make(map[string]time.Time),
	}
}

func (s *memoryStore) GetUserSecret(_ context.Context, uid int64) (apisec.UserSecretState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, ok := s.secrets[uid]
	if !ok {
		return apisec.UserSecretState{}, apisec.ErrSecretNotFound
	}
	return state, nil
}

func (s *memoryStore) SaveUserSecret(_ context.Context, state apisec.UserSecretState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[state.UID] = state
	return nil
}

func (s *memoryStore) MarkSignature(_ context.Context, signature string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for key, expireAt := range s.signs {
		if now.After(expireAt) {
			delete(s.signs, key)
		}
	}

	if _, ok := s.signs[signature]; ok {
		return false, nil
	}
	if ttl <= 0 {
		ttl = time.Second
	}
	s.signs[signature] = now.Add(ttl)
	return true, nil
}

type demoServer struct {
	defaultSvc *apisec.Service
	fullSvc    *apisec.Service
}

func main() {
	defaultSvc, err := apisec.New(
		apisec.WithStore(newMemoryStore()), // 默认配置示例
	)
	if err != nil {
		log.Fatalf("create default apisec service failed: %v", err)
	}
	defer defaultSvc.Close()

	fullSvc, err := apisec.New(
		apisec.WithStore(newMemoryStore()),
		apisec.WithTimestampWindow(2*time.Minute),
		apisec.WithSecretTTL(30*time.Minute),
		apisec.WithRotateBefore(5*time.Minute),
		apisec.WithOldSecretGrace(time.Minute),
		apisec.WithL1CacheTTL(5*time.Second),
		apisec.WithL1Cleanup(5*time.Second),
		apisec.WithPublicUserSecret(publicUserSecret),
	)
	if err != nil {
		log.Fatalf("create full apisec service failed: %v", err)
	}
	defer fullSvc.Close()

	s := &demoServer{
		defaultSvc: defaultSvc,
		fullSvc:    fullSvc,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/default/login", s.handleDefaultLogin)
	mux.HandleFunc("/default/protected/sign", s.handleDefaultSign)
	mux.HandleFunc("/full/login", s.handleFullLogin)
	mux.HandleFunc("/full/rotate", s.handleFullRotate)
	mux.HandleFunc("/full/protected/encrypt", s.handleFullEncrypt)
	mux.HandleFunc("/full/public/encrypt", s.handleFullPublic)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, jsonResp{Code: 0, Msg: "ok"})
	})
	mux.Handle("/", http.FileServer(http.Dir(webDir())))

	fmt.Println("闭环 demo 服务已启动")
	fmt.Println("后端(Go):   http://127.0.0.1" + defaultAddr)
	fmt.Println("前端(TS):   运行 apisec/example/web/frontend.ts")
	fmt.Println("公共密钥:   " + publicUserSecret)
	log.Fatal(http.ListenAndServe(defaultAddr, mux))
}

func webDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Join(filepath.Dir(file), "web")
}

func (s *demoServer) handleDefaultLogin(w http.ResponseWriter, r *http.Request) {
	if !methodJSON(w, r, http.MethodPost) {
		return
	}

	var req sessionReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	session, err := s.defaultSvc.IssueSecret(r.Context(), req.UID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, jsonResp{Code: 0, Msg: "ok", Data: sessionData(session)})
}

func (s *demoServer) handleDefaultSign(w http.ResponseWriter, r *http.Request) {
	s.handleProtectedSign(w, r, s.defaultSvc, "/default/protected/sign")
}

func (s *demoServer) handleFullLogin(w http.ResponseWriter, r *http.Request) {
	if !methodJSON(w, r, http.MethodPost) {
		return
	}

	var req sessionReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	session, err := s.fullSvc.IssueSecret(r.Context(), req.UID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, jsonResp{Code: 0, Msg: "ok", Data: sessionData(session)})
}

func (s *demoServer) handleFullRotate(w http.ResponseWriter, r *http.Request) {
	if !methodJSON(w, r, http.MethodPost) {
		return
	}

	var req sessionReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	session, err := s.fullSvc.RotateSecret(r.Context(), req.UID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, jsonResp{Code: 0, Msg: "ok", Data: sessionData(session)})
}

func (s *demoServer) handleFullEncrypt(w http.ResponseWriter, r *http.Request) {
	s.handleProtected(w, r, s.fullSvc, "/full/protected/encrypt", apisec.ModeEncrypt)
}

func (s *demoServer) handleFullPublic(w http.ResponseWriter, r *http.Request) {
	s.handleProtected(w, r, s.fullSvc, "/full/public/encrypt", apisec.ModeEncrypt)
}

func (s *demoServer) handleProtected(
	w http.ResponseWriter,
	r *http.Request,
	svc *apisec.Service,
	expectedEndpoint string,
	expectedMode apisec.Mode,
) {
	if !methodJSON(w, r, http.MethodPost) {
		return
	}

	var req apisec.Request
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Endpoint != expectedEndpoint {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("endpoint mismatch: got=%s want=%s", req.Endpoint, expectedEndpoint))
		return
	}
	if req.Mode != expectedMode {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("mode mismatch: got=%s want=%s", req.Mode, expectedMode))
		return
	}

	result, err := svc.VerifyAndDecode(r.Context(), &req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, jsonResp{
		Code: 0,
		Msg:  "ok",
		Data: map[string]any{
			"uid":                  result.UID,
			"endpoint":             result.Endpoint,
			"params":               result.Params,
			"used_previous_secret": result.UsedPreviousSecret,
			"need_rotate_secret":   result.NeedRotateSecret,
		},
	})
}

func (s *demoServer) handleProtectedSign(
	w http.ResponseWriter,
	r *http.Request,
	svc *apisec.Service,
	expectedEndpoint string,
) {
	if !methodJSON(w, r, http.MethodPost) {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	req, err := apisec.ParseRequestFromHTTPHeaders(r, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Endpoint != expectedEndpoint {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("endpoint mismatch: got=%s want=%s", req.Endpoint, expectedEndpoint))
		return
	}
	if req.Mode != apisec.ModeSign {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("mode mismatch: got=%s want=%s", req.Mode, apisec.ModeSign))
		return
	}

	result, err := svc.VerifyAndDecode(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, jsonResp{
		Code: 0,
		Msg:  "ok",
		Data: map[string]any{
			"uid":                  result.UID,
			"endpoint":             result.Endpoint,
			"params":               result.Params,
			"used_previous_secret": result.UsedPreviousSecret,
			"need_rotate_secret":   result.NeedRotateSecret,
		},
	})
}

func methodJSON(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		writeJSON(w, http.StatusMethodNotAllowed, jsonResp{Code: 1, Msg: "method not allowed"})
		return false
	}
	if r.Body == nil {
		writeJSON(w, http.StatusBadRequest, jsonResp{Code: 1, Msg: "empty request body"})
		return false
	}
	return true
}

func readJSON(r *http.Request, out any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	return nil
}

func writeErr(w http.ResponseWriter, status int, err error) {
	msg := err.Error()
	switch {
	case errors.Is(err, apisec.ErrDuplicateRequest):
		msg = "duplicate request"
	case errors.Is(err, apisec.ErrTimestampExpired):
		msg = "timestamp expired"
	case errors.Is(err, apisec.ErrInvalidSign):
		msg = "invalid sign"
	case errors.Is(err, apisec.ErrInvalidCiphertext):
		msg = "invalid ciphertext"
	}
	writeJSON(w, status, jsonResp{Code: 1, Msg: msg})
}

func writeJSON(w http.ResponseWriter, status int, body jsonResp) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func sessionData(s *apisec.Session) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	return map[string]any{
		"uid":          s.UID,
		"user_secret":  s.UserSecret,
		"expires_at":   s.ExpiresAt.Unix(),
		"rotate_after": s.RotateAfter.Unix(),
		"need_rotate":  s.NeedRotate,
	}
}
