package alist

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	stateFileName        = "state.json"
	resolveCacheFileName = "resolve_cache.json"
	resolveCacheTTL      = 5 * time.Minute
	recursiveDirDelay    = 300 * time.Millisecond
)

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".gif": true, ".bmp": true, ".avif": true, ".heic": true,
	".heif": true, ".tif": true, ".tiff": true,
}

var browserImageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".gif": true, ".bmp": true, ".avif": true,
}

const maxProxyThumbBytes int64 = 20 * 1024 * 1024

var videoExts = map[string]bool{
	".mp4": true, ".mov": true, ".mkv": true, ".avi": true,
	".webm": true, ".m4v": true, ".flv": true, ".ts": true,
	".wmv": true, ".mpg": true, ".mpeg": true,
}

var subtitleExts = map[string]bool{
	".srt": true, ".vtt": true, ".ass": true,
}

// APIError carries user-facing Chinese messages and HTTP/Alist status classification.
type APIError struct {
	StatusCode int
	NeedAuth   bool
	RateLimit  bool
	Message    string
}

func (e *APIError) Error() string {
	return e.Message
}

func IsNeedAuth(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.NeedAuth
}

func IsCircuitBreak(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.RateLimit || ae.StatusCode == http.StatusForbidden || ae.StatusCode == http.StatusTooManyRequests
}

func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.StatusCode == http.StatusNotFound
}

type FavoriteDir struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	AddedAt string `json:"added_at,omitempty"`
}

type State struct {
	BaseURL    string        `json:"base_url"`
	Username   string        `json:"username,omitempty"`
	Password   string        `json:"password,omitempty"`
	Token      string        `json:"token,omitempty"`
	AuthMode   string        `json:"auth_mode,omitempty"` // guest | password | token
	Favorites  []FavoriteDir `json:"favorites,omitempty"`
	LastPath   string        `json:"last_path,omitempty"`
	ServerType string        `json:"server_type,omitempty"` // openlist | alist | unknown
}

// PublicView returns a safe copy without raw token or password.
func (s State) PublicView() map[string]any {
	favs := s.Favorites
	if favs == nil {
		favs = []FavoriteDir{}
	}
	serverType := s.ServerType
	if serverType == "" {
		serverType = "unknown"
	}
	lastPath := s.LastPath
	if lastPath == "" {
		lastPath = "/"
	}
	return map[string]any{
		"connected":   s.BaseURL != "",
		"base_url":    s.BaseURL,
		"auth_mode":   s.AuthMode,
		"last_path":   lastPath,
		"favorites":   favs,
		"server_type": serverType,
	}
}

func statePath(dataDir string) string {
	return filepath.Join(dataDir, stateFileName)
}

func cachePath(dataDir string) string {
	return filepath.Join(dataDir, resolveCacheFileName)
}

func LoadState(dataDir string) (State, error) {
	var st State
	raw, err := os.ReadFile(statePath(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return st, nil
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, fmt.Errorf("无法读取连接状态，请重新连接服务器")
	}
	if st.BaseURL != "" {
		st.BaseURL = strings.TrimRight(st.BaseURL, "/")
	}
	if st.LastPath != "" {
		st.LastPath = NormalizeRemotePath(st.LastPath)
	}
	return st, nil
}

func SaveState(dataDir string, st State) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	st.BaseURL = strings.TrimRight(st.BaseURL, "/")
	if st.LastPath != "" {
		st.LastPath = NormalizeRemotePath(st.LastPath)
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(dataDir))
}

func ClearState(dataDir string) error {
	_ = os.Remove(cachePath(dataDir))
	err := os.Remove(statePath(dataDir))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ParseInputURL parses a full OpenList/Alist browser URL or bare host:port address
// into normalized baseURL (no trailing slash) and unescaped directory path (leading slash).
func ParseInputURL(raw string) (baseURL, dirPath string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", &APIError{Message: "请输入 OpenList/Alist 服务器地址"}
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", "", &APIError{Message: "地址格式不正确，请粘贴完整的 OpenList/Alist 链接"}
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", &APIError{Message: "仅支持 http:// 或 https:// 地址"}
	}
	if strings.TrimSpace(u.Host) == "" {
		return "", "", &APIError{Message: "地址缺少主机名或端口，例如 http://192.168.1.10:5244"}
	}
	baseURL = scheme + "://" + u.Host

	escapedPath := u.EscapedPath()
	if escapedPath == "" || escapedPath == "/" {
		return baseURL, "/", nil
	}
	parts := strings.Split(escapedPath, "/")
	cleaned := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		unescaped, err := url.PathUnescape(seg)
		if err != nil {
			unescaped = seg
		}
		if unescaped == "" || unescaped == "." {
			continue
		}
		if unescaped == ".." {
			if len(cleaned) > 0 {
				cleaned = cleaned[:len(cleaned)-1]
			}
			continue
		}
		cleaned = append(cleaned, unescaped)
	}
	if len(cleaned) == 0 {
		return baseURL, "/", nil
	}
	return baseURL, "/" + strings.Join(cleaned, "/"), nil
}

// NormalizeRemotePath normalizes remote Alist paths to forward slashes with a leading slash
// and no trailing slash (except root "/").
func NormalizeRemotePath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if s == "" || s == "/" {
		return "/"
	}
	parts := strings.Split(s, "/")
	cleaned := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(cleaned) > 0 {
				cleaned = cleaned[:len(cleaned)-1]
			}
			continue
		}
		cleaned = append(cleaned, seg)
	}
	if len(cleaned) == 0 {
		return "/"
	}
	return "/" + strings.Join(cleaned, "/")
}

func escapeSegments(remotePath string) string {
	norm := NormalizeRemotePath(remotePath)
	if norm == "/" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(norm, "/"), "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		escaped = append(escaped, url.PathEscape(seg))
	}
	return strings.Join(escaped, "/")
}

// BuildWebPageURL joins baseURL with segment-by-segment PathEscape (never escaping '/').
func BuildWebPageURL(baseURL, remotePath string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	esc := escapeSegments(remotePath)
	if esc == "" {
		return base + "/"
	}
	return base + "/" + esc
}

// BuildMediaPathURL builds a /p/ or /d/ stream URL with optional ?sign=.
func BuildMediaPathURL(baseURL, prefix, remotePath, sign string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	pref := strings.Trim(strings.TrimSpace(prefix), "/")
	if pref == "" {
		pref = "p"
	}
	esc := escapeSegments(remotePath)
	var out string
	if esc == "" {
		out = base + "/" + pref + "/"
	} else {
		out = base + "/" + pref + "/" + esc
	}
	if sign != "" {
		out += "?sign=" + url.QueryEscape(sign)
	}
	return out
}

// ExtractRemotePathFromURL extracts a remote Alist path from a locator matching baseURL.
func ExtractRemotePathFromURL(baseURL, locator string) (string, bool) {
	loc := strings.TrimSpace(locator)
	if loc == "" {
		return "", false
	}
	if strings.HasPrefix(loc, "/") {
		return NormalizeRemotePath(loc), true
	}
	locBase, locPath, err := ParseInputURL(loc)
	if err != nil {
		return "", false
	}
	normBase, _, err := ParseInputURL(baseURL)
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(locBase, normBase) {
		return "", false
	}
	// Strip /p/ or /d/ prefix if someone stored a proxy/direct link as locator.
	if strings.HasPrefix(locPath, "/p/") {
		locPath = strings.TrimPrefix(locPath, "/p")
	} else if strings.HasPrefix(locPath, "/d/") {
		locPath = strings.TrimPrefix(locPath, "/d")
	}
	return NormalizeRemotePath(locPath), true
}

func shortSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}

// RefID builds a deterministic deduplication key for an Alist/OpenList remote file.
func RefID(baseURL, remotePath string) string {
	b := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	p := NormalizeRemotePath(remotePath)
	return fmt.Sprintf("cinealist:%s:%s", shortSHA256(b), shortSHA256(p))
}

func classifyMediaKind(fileName string) string {
	ext := strings.ToLower(filepath.Ext(fileName))
	if imageExts[ext] {
		return "image"
	}
	if videoExts[ext] {
		return "video"
	}
	return ""
}

func isSubtitleFile(fileName string) bool {
	return subtitleExts[strings.ToLower(filepath.Ext(fileName))]
}

func baseNoExtLower(fileName string) string {
	ext := filepath.Ext(fileName)
	return strings.ToLower(strings.TrimSuffix(fileName, ext))
}

type FolderItem struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified,omitempty"`
	IsDir    bool   `json:"is_dir"`
}

type MediaItem struct {
	RefID           string   `json:"ref_id"`
	Name            string   `json:"name"`
	Path            string   `json:"path"`
	Kind            string   `json:"kind"` // image | video
	Size            int64    `json:"size"`
	Modified        string   `json:"modified,omitempty"`
	Thumb           string   `json:"thumb,omitempty"`
	ThumbIsProxy    bool     `json:"thumb_is_proxy,omitempty"`
	IsDir           bool     `json:"is_dir"`
	WebURL          string   `json:"web_url"`
	Subtitles       []string `json:"subtitles,omitempty"`
	AlreadyImported bool     `json:"already_imported"`
}

type ListResult struct {
	Path      string       `json:"path"`
	Folders   []FolderItem `json:"folders"`
	Files     []MediaItem  `json:"files"`
	Subtitles []string     `json:"subtitles,omitempty"`
	Total     int          `json:"total"`
	Page      int          `json:"page"`
	PerPage   int          `json:"per_page"`
	HasMore   bool         `json:"has_more"`
	Write     bool         `json:"write"`
	Provider  string       `json:"provider,omitempty"`
}

type FileInfo struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	RawURL    string `json:"raw_url"`
	ProxyURL  string `json:"proxy_url"`
	DirectURL string `json:"direct_url"`
	PlayURL   string `json:"play_url"`
	Sign      string `json:"sign"`
	Thumb     string `json:"thumb"`
	Provider  string `json:"provider"`
	Size      int64  `json:"size"`
}

type resolveCacheEntry struct {
	RawURL    string `json:"raw_url"`
	ProxyURL  string `json:"proxy_url"`
	DirectURL string `json:"direct_url"`
	Sign      string `json:"sign"`
	Thumb     string `json:"thumb"`
	Provider  string `json:"provider"`
	Size      int64  `json:"size"`
	ExpiresAt int64  `json:"expires_at"`
}

type Client struct {
	DataDir  string
	State    State
	HTTP     *http.Client
	Download *http.Client
	stateMu  sync.Mutex
	cacheMu  sync.Mutex
	Now      func() time.Time
}

func NewClient(dataDir string, st State) *Client {
	return &Client{
		DataDir:  dataDir,
		State:    st,
		HTTP:     &http.Client{Timeout: 20 * time.Second},
		Download: &http.Client{Timeout: 10 * time.Minute},
		Now:      time.Now,
	}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

type apiEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func isExactObjectNotFound(msgLower string) bool {
	if !(strings.Contains(msgLower, "object not found") || strings.Contains(msgLower, "file not found") || strings.Contains(msgLower, "path not found")) {
		return false
	}
	for _, bad := range []string{"storage not found", "failed get storage", "cookie", "token", "driver", "limit", "unauthorized", "forbidden"} {
		if strings.Contains(msgLower, bad) {
			return false
		}
	}
	return true
}

func translateHTTPError(status int, apiMsg string) error {
	msgLower := strings.ToLower(apiMsg)
	if isExactObjectNotFound(msgLower) {
		return &APIError{
			StatusCode: http.StatusNotFound,
			Message:    "找不到该文件夹或文件，请检查路径是否已被移动或删除",
		}
	}
	switch {
	case status == http.StatusUnauthorized || strings.Contains(msgLower, "password") || strings.Contains(msgLower, "token") || strings.Contains(msgLower, "unauthorized") || strings.Contains(msgLower, "need login"):
		return &APIError{
			StatusCode: http.StatusUnauthorized,
			NeedAuth:   true,
			Message:    "账号或密码不对，请核对平时登录 OpenList/Alist 的密码",
		}
	case status == http.StatusForbidden:
		return &APIError{
			StatusCode: http.StatusForbidden,
			Message:    "已连上，但该账号没有查看此文件夹的权限",
		}
	case status == http.StatusTooManyRequests:
		return &APIError{
			StatusCode: http.StatusTooManyRequests,
			RateLimit:  true,
			Message:    "触发网盘或服务器限流/验证，已自动暂停，请稍后再试",
		}
	case status == http.StatusNotFound:
		return &APIError{
			StatusCode: http.StatusNotFound,
			Message:    "找不到该文件夹或文件，请检查路径是否已被移动或删除",
		}
	case status >= 500:
		return &APIError{
			StatusCode: status,
			Message:    "服务器暂时无法响应，请稍后重试或检查 OpenList/Alist 日志",
		}
	default:
		if strings.Contains(msgLower, "forbidden") || strings.Contains(msgLower, "permission") || strings.Contains(msgLower, "guest user is disabled") {
			if strings.Contains(msgLower, "guest") {
				return &APIError{
					StatusCode: http.StatusUnauthorized,
					NeedAuth:   true,
					Message:    "该服务器已关闭访客访问，请输入账号和密码",
				}
			}
			return &APIError{
				StatusCode: http.StatusForbidden,
				Message:    "已连上，但该账号没有查看此文件夹的权限",
			}
		}
		if strings.Contains(msgLower, "not found") || strings.Contains(msgLower, "object not found") {
			return &APIError{
				StatusCode: http.StatusNotFound,
				Message:    "找不到该文件夹或文件，请检查路径是否已被移动或删除",
			}
		}
		if strings.TrimSpace(apiMsg) != "" && len(apiMsg) <= 120 {
			return &APIError{
				StatusCode: status,
				Message:    "请求失败：" + strings.TrimSpace(apiMsg),
			}
		}
		return &APIError{
			StatusCode: status,
			Message:    "服务器返回异常，请确认 OpenList/Alist 运行正常",
		}
	}
}

func (c *Client) postJSON(ctx context.Context, baseURL, endpoint string, body any, token string) (apiEnvelope, int, error) {
	var env apiEnvelope
	payload, err := json.Marshal(body)
	if err != nil {
		return env, 0, err
	}
	reqURL := strings.TrimRight(baseURL, "/") + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return env, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return env, 0, &APIError{
			Message: "连不上服务器，请确认 OpenList/Alist 已启动且地址正确",
		}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return env, resp.StatusCode, &APIError{Message: "读取服务器响应失败，请稍后重试"}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		_ = json.Unmarshal(raw, &env)
		return env, resp.StatusCode, translateHTTPError(resp.StatusCode, env.Message)
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return env, resp.StatusCode, &APIError{
			StatusCode: resp.StatusCode,
			Message:    "服务器返回格式不是 OpenList/Alist API，请检查地址和端口",
		}
	}
	if env.Code == http.StatusOK && resp.StatusCode == http.StatusOK {
		return env, resp.StatusCode, nil
	}
	code := env.Code
	if code == 0 {
		code = resp.StatusCode
	}
	return env, code, translateHTTPError(code, env.Message)
}

func (c *Client) login(ctx context.Context, baseURL, username, password string) (string, error) {
	env, _, err := c.postJSON(ctx, baseURL, "/api/auth/login", map[string]any{
		"username": username,
		"password": password,
	}, "")
	if err != nil {
		return "", err
	}
	var data struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || strings.TrimSpace(data.Token) == "" {
		return "", &APIError{
			StatusCode: http.StatusUnauthorized,
			NeedAuth:   true,
			Message:    "账号或密码不对，请核对平时登录 OpenList/Alist 的密码",
		}
	}
	return strings.TrimSpace(data.Token), nil
}

func (c *Client) detectServerType(ctx context.Context, baseURL string) string {
	reqURL := strings.TrimRight(baseURL, "/") + "/api/public/settings"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "unknown"
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "unknown"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "alist"
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "alist"
	}
	lower := strings.ToLower(string(raw))
	if strings.Contains(lower, "openlist") {
		return "openlist"
	}
	if strings.Contains(lower, "alist") {
		return "alist"
	}
	return "unknown"
}

func (c *Client) callAuthed(ctx context.Context, endpoint string, body any) (apiEnvelope, error) {
	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	token := c.State.Token
	authMode := c.State.AuthMode
	username := c.State.Username
	password := c.State.Password
	c.stateMu.Unlock()

	if baseURL == "" {
		return apiEnvelope{}, &APIError{NeedAuth: true, Message: "尚未连接 OpenList/Alist 服务器"}
	}

	env, status, err := c.postJSON(ctx, baseURL, endpoint, body, token)
	if err == nil {
		return env, nil
	}

	// Auto re-login once on HTTP 401 or Alist code 401 when password credentials are saved.
	if (status == http.StatusUnauthorized || IsNeedAuth(err)) && authMode == "password" && username != "" && password != "" {
		newToken, loginErr := c.login(ctx, baseURL, username, password)
		if loginErr != nil {
			return apiEnvelope{}, loginErr
		}
		c.stateMu.Lock()
		c.State.Token = newToken
		updated := c.State
		c.stateMu.Unlock()
		_ = SaveState(c.DataDir, updated)

		env, _, retryErr := c.postJSON(ctx, baseURL, endpoint, body, newToken)
		if retryErr != nil {
			return apiEnvelope{}, retryErr
		}
		return env, nil
	}
	return apiEnvelope{}, err
}

// Connect authenticates against baseURL using guest -> token -> username/password flow.
// Returns (initialPath, needAuth, err).
func (c *Client) Connect(ctx context.Context, rawURL, username, password, token string) (string, bool, error) {
	baseURL, dirPath, err := ParseInputURL(rawURL)
	if err != nil {
		return "", false, err
	}
	username = strings.TrimSpace(username)
	token = strings.TrimSpace(token)

	probeBody := map[string]any{
		"path":     dirPath,
		"page":     1,
		"per_page": 20,
		"refresh":  false,
	}

	var chosenAuthMode string
	var chosenToken string
	var chosenUser string
	var chosenPass string

	// 1. Always try guest first when no credentials were explicitly provided.
	if token == "" && username == "" && password == "" {
		_, status, guestErr := c.postJSON(ctx, baseURL, "/api/fs/list", probeBody, "")
		if guestErr == nil {
			chosenAuthMode = "guest"
		} else {
			if status == http.StatusUnauthorized || IsNeedAuth(guestErr) {
				return dirPath, true, guestErr
			}
			return dirPath, false, guestErr
		}
	} else if token != "" {
		// 2. Token auth.
		_, status, tokErr := c.postJSON(ctx, baseURL, "/api/fs/list", probeBody, token)
		if tokErr != nil {
			if status == http.StatusUnauthorized || IsNeedAuth(tokErr) {
				return dirPath, true, &APIError{
					StatusCode: http.StatusUnauthorized,
					NeedAuth:   true,
					Message:    "令牌无效或已过期，请重新填写 Token 或账号密码",
				}
			}
			return dirPath, false, tokErr
		}
		chosenAuthMode = "token"
		chosenToken = token
	} else {
		// 3. Username + password auth.
		if username == "" || password == "" {
			return dirPath, true, &APIError{
				StatusCode: http.StatusUnauthorized,
				NeedAuth:   true,
				Message:    "请同时填写账号和密码",
			}
		}
		jwt, loginErr := c.login(ctx, baseURL, username, password)
		if loginErr != nil {
			return dirPath, IsNeedAuth(loginErr), loginErr
		}
		_, status, listErr := c.postJSON(ctx, baseURL, "/api/fs/list", probeBody, jwt)
		if listErr != nil {
			if status == http.StatusUnauthorized || IsNeedAuth(listErr) {
				return dirPath, true, listErr
			}
			return dirPath, false, listErr
		}
		chosenAuthMode = "password"
		chosenToken = jwt
		chosenUser = username
		chosenPass = password
	}

	serverType := c.detectServerType(ctx, baseURL)

	c.stateMu.Lock()
	favorites := c.State.Favorites
	if c.State.BaseURL != "" && !strings.EqualFold(c.State.BaseURL, baseURL) {
		favorites = nil
		_ = os.Remove(cachePath(c.DataDir))
	}
	c.State = State{
		BaseURL:    baseURL,
		Username:   chosenUser,
		Password:   chosenPass,
		Token:      chosenToken,
		AuthMode:   chosenAuthMode,
		Favorites:  favorites,
		LastPath:   dirPath,
		ServerType: serverType,
	}
	saved := c.State
	c.stateMu.Unlock()

	if err := SaveState(c.DataDir, saved); err != nil {
		return dirPath, false, fmt.Errorf("连接成功，但保存状态失败：%w", err)
	}
	return dirPath, false, nil
}

func (c *Client) ListDir(ctx context.Context, remotePath string, page, perPage int) (ListResult, error) {
	normPath := NormalizeRemotePath(remotePath)
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 100
	}
	if perPage > 500 {
		perPage = 500
	}

	env, err := c.callAuthed(ctx, "/api/fs/list", map[string]any{
		"path":     normPath,
		"page":     page,
		"per_page": perPage,
		"refresh":  false,
	})
	if err != nil {
		return ListResult{}, err
	}

	var data struct {
		Content []struct {
			Name     string `json:"name"`
			Size     int64  `json:"size"`
			IsDir    bool   `json:"is_dir"`
			Modified string `json:"modified"`
			Thumb    string `json:"thumb"`
			Sign     string `json:"sign"`
		} `json:"content"`
		Total    int    `json:"total"`
		Write    bool   `json:"write"`
		Provider string `json:"provider"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return ListResult{}, &APIError{Message: "解析目录列表失败，请确认服务器版本为 OpenList 或 Alist V3"}
	}

	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	authMode := c.State.AuthMode
	c.stateMu.Unlock()

	folders := make([]FolderItem, 0)
	files := make([]MediaItem, 0)
	subsByBase := make(map[string][]string)
	allSubs := make([]string, 0)

	// First pass: collect folders and sibling subtitle files.
	for _, entry := range data.Content {
		childPath := path.Join(normPath, entry.Name)
		if !strings.HasPrefix(childPath, "/") {
			childPath = "/" + childPath
		}
		if entry.IsDir {
			folders = append(folders, FolderItem{
				Name:     entry.Name,
				Path:     childPath,
				Size:     entry.Size,
				Modified: entry.Modified,
				IsDir:    true,
			})
			continue
		}
		if isSubtitleFile(entry.Name) {
			key := baseNoExtLower(entry.Name)
			subsByBase[key] = append(subsByBase[key], childPath)
			allSubs = append(allSubs, childPath)
		}
	}

	// Second pass: classify media files and attach matching sibling subtitles.
	for _, entry := range data.Content {
		if entry.IsDir {
			continue
		}
		kind := classifyMediaKind(entry.Name)
		if kind == "" {
			continue
		}
		childPath := path.Join(normPath, entry.Name)
		if !strings.HasPrefix(childPath, "/") {
			childPath = "/" + childPath
		}
		var matchedSubs []string
		if kind == "video" {
			if subs := subsByBase[baseNoExtLower(entry.Name)]; len(subs) > 0 {
				matchedSubs = append([]string(nil), subs...)
				sort.Strings(matchedSubs)
			}
		}
		thumb := strings.TrimSpace(entry.Thumb)
		thumbIsProxy := false
		sign := strings.TrimSpace(entry.Sign)
		if thumb == "" && kind == "image" &&
			browserImageExts[strings.ToLower(filepath.Ext(entry.Name))] &&
			(sign != "" || authMode == "guest") &&
			(entry.Size <= 0 || entry.Size <= maxProxyThumbBytes) {
			thumb = BuildMediaPathURL(baseURL, "p", childPath, sign)
			thumbIsProxy = true
		}
		files = append(files, MediaItem{
			RefID:        RefID(baseURL, childPath),
			Name:         entry.Name,
			Path:         childPath,
			Kind:         kind,
			Size:         entry.Size,
			Modified:     entry.Modified,
			Thumb:        thumb,
			ThumbIsProxy: thumbIsProxy,
			IsDir:        false,
			WebURL:       BuildWebPageURL(baseURL, childPath),
			Subtitles:    matchedSubs,
		})
	}

	sort.Slice(folders, func(i, j int) bool {
		return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
	})
	sort.Strings(allSubs)

	hasMore := page*perPage < data.Total
	return ListResult{
		Path:      normPath,
		Folders:   folders,
		Files:     files,
		Subtitles: allSubs,
		Total:     data.Total,
		Page:      page,
		PerPage:   perPage,
		HasMore:   hasMore,
		Write:     data.Write,
		Provider:  data.Provider,
	}, nil
}

// WalkMedia traverses rootPath (optionally recursively) with a gentle delay between directory calls.
func (c *Client) WalkMedia(ctx context.Context, rootPath string, recursive bool, mediaType string, maxFiles int) ([]MediaItem, error) {
	if maxFiles <= 0 {
		maxFiles = 500
	}
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	queue := []string{NormalizeRemotePath(rootPath)}
	visited := map[string]bool{}
	var collected []MediaItem
	dirCount := 0

	for len(queue) > 0 && len(collected) < maxFiles {
		select {
		case <-ctx.Done():
			return collected, ctx.Err()
		default:
		}
		dir := queue[0]
		queue = queue[1:]
		if visited[dir] {
			continue
		}
		visited[dir] = true

		if dirCount > 0 {
			timer := time.NewTimer(recursiveDirDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return collected, ctx.Err()
			case <-timer.C:
			}
		}
		dirCount++

		page := 1
		for {
			res, err := c.ListDir(ctx, dir, page, 200)
			if err != nil {
				return collected, err
			}
			for _, f := range res.Files {
				if mt != "" && mt != "all" && f.Kind != mt {
					continue
				}
				collected = append(collected, f)
				if len(collected) >= maxFiles {
					return collected, nil
				}
			}
			if recursive {
				for _, folder := range res.Folders {
					if !visited[folder.Path] {
						queue = append(queue, folder.Path)
					}
				}
			}
			if !res.HasMore {
				break
			}
			page++
		}
	}
	return collected, nil
}

func (c *Client) readResolveCache() map[string]resolveCacheEntry {
	out := make(map[string]resolveCacheEntry)
	raw, err := os.ReadFile(cachePath(c.DataDir))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (c *Client) writeResolveCache(entries map[string]resolveCacheEntry) {
	nowUnix := c.now().Unix()
	for k, v := range entries {
		if v.ExpiresAt <= nowUnix {
			delete(entries, k)
		}
	}
	_ = os.MkdirAll(c.DataDir, 0o755)
	raw, err := json.Marshal(entries)
	if err != nil {
		return
	}
	tmp := cachePath(c.DataDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err == nil {
		_ = os.Rename(tmp, cachePath(c.DataDir))
	}
}

func (c *Client) choosePlayURL(authMode, rawURL, proxyURL, directURL, sign string, preferProxy bool) string {
	if preferProxy {
		if proxyURL != "" && (sign != "" || authMode == "guest") {
			return proxyURL
		}
		if rawURL != "" {
			return rawURL
		}
		if proxyURL != "" {
			return proxyURL
		}
		return directURL
	}
	if rawURL != "" {
		return rawURL
	}
	if directURL != "" {
		return directURL
	}
	return proxyURL
}

func (c *Client) GetFile(ctx context.Context, remotePath string, preferProxy bool) (FileInfo, error) {
	normPath := NormalizeRemotePath(remotePath)

	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	authMode := c.State.AuthMode
	c.stateMu.Unlock()

	cacheKey := strings.ToLower(strings.TrimRight(baseURL, "/")) + "|" + normPath
	nowUnix := c.now().Unix()

	c.cacheMu.Lock()
	cache := c.readResolveCache()
	if hit, ok := cache[cacheKey]; ok && hit.ExpiresAt > nowUnix {
		c.cacheMu.Unlock()
		return FileInfo{
			Path:      normPath,
			Name:      path.Base(normPath),
			RawURL:    hit.RawURL,
			ProxyURL:  hit.ProxyURL,
			DirectURL: hit.DirectURL,
			PlayURL:   c.choosePlayURL(authMode, hit.RawURL, hit.ProxyURL, hit.DirectURL, hit.Sign, preferProxy),
			Sign:      hit.Sign,
			Thumb:     hit.Thumb,
			Provider:  hit.Provider,
			Size:      hit.Size,
		}, nil
	}
	c.cacheMu.Unlock()

	env, err := c.callAuthed(ctx, "/api/fs/get", map[string]any{
		"path": normPath,
	})
	if err != nil {
		return FileInfo{}, err
	}

	var data struct {
		Name     string `json:"name"`
		RawURL   string `json:"raw_url"`
		Sign     string `json:"sign"`
		Thumb    string `json:"thumb"`
		Provider string `json:"provider"`
		Size     int64  `json:"size"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return FileInfo{}, &APIError{Message: "解析文件直链失败，请稍后重试"}
	}

	proxyURL := BuildMediaPathURL(baseURL, "p", normPath, data.Sign)
	directURL := BuildMediaPathURL(baseURL, "d", normPath, data.Sign)
	entry := resolveCacheEntry{
		RawURL:    strings.TrimSpace(data.RawURL),
		ProxyURL:  proxyURL,
		DirectURL: directURL,
		Sign:      strings.TrimSpace(data.Sign),
		Thumb:     strings.TrimSpace(data.Thumb),
		Provider:  strings.TrimSpace(data.Provider),
		Size:      data.Size,
		ExpiresAt: c.now().Add(resolveCacheTTL).Unix(),
	}

	c.cacheMu.Lock()
	cache = c.readResolveCache()
	cache[cacheKey] = entry
	c.writeResolveCache(cache)
	c.cacheMu.Unlock()

	name := data.Name
	if name == "" {
		name = path.Base(normPath)
	}
	return FileInfo{
		Path:      normPath,
		Name:      name,
		RawURL:    entry.RawURL,
		ProxyURL:  entry.ProxyURL,
		DirectURL: entry.DirectURL,
		PlayURL:   c.choosePlayURL(authMode, entry.RawURL, entry.ProxyURL, entry.DirectURL, entry.Sign, preferProxy),
		Sign:      entry.Sign,
		Thumb:     entry.Thumb,
		Provider:  entry.Provider,
		Size:      entry.Size,
	}, nil
}

func (c *Client) maybeAttachAuth(req *http.Request, targetURL string) {
	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	token := c.State.Token
	c.stateMu.Unlock()

	if token == "" || baseURL == "" {
		return
	}
	tu, err1 := url.Parse(targetURL)
	bu, err2 := url.Parse(baseURL)
	if err1 != nil || err2 != nil {
		return
	}
	if !strings.EqualFold(tu.Scheme, bu.Scheme) || !strings.EqualFold(tu.Host, bu.Host) {
		return
	}
	if tu.Query().Get("sign") != "" {
		return
	}
	req.Header.Set("Authorization", token)
}

type progressReader struct {
	r        io.Reader
	total    int64
	written  int64
	lastEmit time.Time
	onProg   func(written, total int64)
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.r.Read(p)
	if n > 0 {
		pr.written += int64(n)
		if pr.onProg != nil && time.Since(pr.lastEmit) >= 300*time.Millisecond {
			pr.lastEmit = time.Now()
			pr.onProg(pr.written, pr.total)
		}
	}
	if err == io.EOF && pr.onProg != nil {
		pr.onProg(pr.written, pr.total)
	}
	return n, err
}

// DownloadToTemp streams fileURL to a temporary file under os.TempDir()/cinealist-*.
// Caller is responsible for removing the returned file path.
func (c *Client) DownloadToTemp(ctx context.Context, fileURL, nameHint string) (string, int64, error) {
	return c.DownloadToTempWithProgress(ctx, fileURL, nameHint, nil)
}

// DownloadToTempWithProgress streams fileURL to a temporary file and reports throttled byte progress.
func (c *Client) DownloadToTempWithProgress(ctx context.Context, fileURL, nameHint string, onProgress func(written, total int64)) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return "", 0, err
	}
	c.maybeAttachAuth(req, fileURL)

	resp, err := c.Download.Do(req)
	if err != nil {
		return "", 0, &APIError{Message: "下载文件失败，请检查网络连接"}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return "", 0, translateHTTPError(resp.StatusCode, "")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, translateHTTPError(resp.StatusCode, "")
	}

	ext := filepath.Ext(nameHint)
	if len(ext) > 10 {
		ext = ""
	}
	tmp, err := os.CreateTemp("", "cinealist-*"+ext)
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmp.Name()
	var reader io.Reader = resp.Body
	if onProgress != nil {
		reader = &progressReader{
			r:        resp.Body,
			total:    resp.ContentLength,
			lastEmit: time.Now(),
			onProg:   onProgress,
		}
	}
	written, copyErr := io.Copy(tmp, reader)
	closeErr := tmp.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", 0, fmt.Errorf("写入临时文件失败：%w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", 0, closeErr
	}
	return tmpPath, written, nil
}

// DownloadBytes fetches small assets (e.g. thumbnails) into memory with a size cap.
func (c *Client) DownloadBytes(ctx context.Context, fileURL string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 20 * 1024 * 1024
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, err
	}
	c.maybeAttachAuth(req, fileURL)

	resp, err := c.Download.Do(req)
	if err != nil {
		return nil, &APIError{Message: "下载缩略图失败，请检查网络连接"}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, translateHTTPError(resp.StatusCode, "")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, translateHTTPError(resp.StatusCode, "")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("缩略图超过大小限制")
	}
	return data, nil
}

type VerifyItemInput struct {
	AssetID string `json:"asset_id"`
	RefID   string `json:"ref_id"`
	Locator string `json:"locator"`
	Name    string `json:"name"`
}

type VerifyMissingItem struct {
	AssetID string `json:"asset_id"`
	RefID   string `json:"ref_id"`
	Reason  string `json:"reason"`
}

type VerifyUncertainItem struct {
	AssetID string `json:"asset_id"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Reason  string `json:"reason"`
}

type VerifyResult struct {
	Checked     int                   `json:"checked"`
	Alive       []string              `json:"alive"`
	Missing     []VerifyMissingItem   `json:"missing"`
	Uncertain   []VerifyUncertainItem `json:"uncertain"`
	Aborted     bool                  `json:"aborted"`
	AbortReason string                `json:"abort_reason,omitempty"`
}

func mountRootOf(remotePath string) string {
	norm := strings.TrimPrefix(NormalizeRemotePath(remotePath), "/")
	if norm == "" {
		return "/"
	}
	parts := strings.SplitN(norm, "/", 2)
	return "/" + parts[0]
}

// ProbeMount checks whether the top-level mount (e.g. /夸克网盘) is healthy and reachable.
func (c *Client) ProbeMount(ctx context.Context, remotePath string) error {
	root := mountRootOf(remotePath)
	_, err := c.callAuthed(ctx, "/api/fs/list", map[string]any{
		"path":     root,
		"page":     1,
		"per_page": 1,
		"refresh":  false,
	})
	return err
}

func classifyUncertainCode(err error) string {
	if IsNeedAuth(err) {
		return "auth_error"
	}
	if IsCircuitBreak(err) {
		return "rate_limited"
	}
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "storage") {
		return "mount_error"
	}
	return "unreachable"
}

// VerifySources checks remote files grouped by parent folder (1 list call per folder) with mount-root health verification.
func (c *Client) VerifySources(ctx context.Context, items []VerifyItemInput) VerifyResult {
	res := VerifyResult{
		Alive:     []string{},
		Missing:   []VerifyMissingItem{},
		Uncertain: []VerifyUncertainItem{},
	}
	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	c.stateMu.Unlock()
	if baseURL == "" {
		res.Aborted = true
		res.AbortReason = "尚未连接 OpenList/Alist 服务器"
		for _, it := range items {
			res.Uncertain = append(res.Uncertain, VerifyUncertainItem{
				AssetID: it.AssetID, Name: it.Name, Code: "auth_error", Reason: res.AbortReason,
			})
		}
		return res
	}

	type resolvedEntry struct {
		item       VerifyItemInput
		remotePath string
		parentDir  string
		baseName   string
	}
	byDir := make(map[string][]resolvedEntry)
	var dirOrder []string

	for _, it := range items {
		rp, ok := ExtractRemotePathFromURL(baseURL, it.Locator)
		if !ok {
			res.Uncertain = append(res.Uncertain, VerifyUncertainItem{
				AssetID: it.AssetID,
				Name:    it.Name,
				Code:    "mismatch",
				Reason:  "资源地址与当前已连接的 OpenList/Alist 服务器不一致",
			})
			continue
		}
		parent := NormalizeRemotePath(path.Dir(rp))
		if _, exists := byDir[parent]; !exists {
			dirOrder = append(dirOrder, parent)
		}
		byDir[parent] = append(byDir[parent], resolvedEntry{
			item:       it,
			remotePath: rp,
			parentDir:  parent,
			baseName:   path.Base(rp),
		})
	}

	mountOK := make(map[string]error)
	checkMount := func(rp string) error {
		root := mountRootOf(rp)
		if err, seen := mountOK[root]; seen {
			return err
		}
		err := c.ProbeMount(ctx, rp)
		mountOK[root] = err
		return err
	}

	for idx, dir := range dirOrder {
		entries := byDir[dir]
		if idx > 0 {
			select {
			case <-ctx.Done():
				res.Aborted = true
				res.AbortReason = "检测超时或已取消"
				for _, remDir := range dirOrder[idx:] {
					for _, e := range byDir[remDir] {
						res.Uncertain = append(res.Uncertain, VerifyUncertainItem{
							AssetID: e.item.AssetID, Name: e.item.Name, Code: "timeout", Reason: res.AbortReason,
						})
					}
				}
				return res
			case <-time.After(350 * time.Millisecond):
			}
		}

		// List directory (page 1..N up to 5 pages) to collect all filenames in this folder.
		nameSet := make(map[string]bool)
		var listErr error
		for page := 1; page <= 5; page++ {
			lr, err := c.ListDir(ctx, dir, page, 200)
			if err != nil {
				listErr = err
				break
			}
			for _, f := range lr.Files {
				nameSet[f.Name] = true
			}
			if !lr.HasMore {
				break
			}
		}

		if listErr != nil {
			if IsNotFound(listErr) {
				// Confirm mount root is healthy before marking missing!
				if mErr := checkMount(dir); mErr == nil {
					for _, e := range entries {
						res.Checked++
						res.Missing = append(res.Missing, VerifyMissingItem{
							AssetID: e.item.AssetID,
							RefID:   e.item.RefID,
							Reason:  "网盘所在目录已删除或移动",
						})
					}
					continue
				} else {
					listErr = mErr
				}
			}
			// Transient / auth / rate-limit / mount error: mark uncertain and abort safely!
			code := classifyUncertainCode(listErr)
			res.Aborted = true
			res.AbortReason = listErr.Error()
			for _, remDir := range dirOrder[idx:] {
				for _, e := range byDir[remDir] {
					res.Uncertain = append(res.Uncertain, VerifyUncertainItem{
						AssetID: e.item.AssetID, Name: e.item.Name, Code: code, Reason: listErr.Error(),
					})
				}
			}
			return res
		}

		for _, e := range entries {
			res.Checked++
			if nameSet[e.baseName] {
				res.Alive = append(res.Alive, e.item.AssetID)
				continue
			}
			// File not in folder listing -> double-check mount root health before marking missing.
			if mErr := checkMount(e.remotePath); mErr != nil {
				code := classifyUncertainCode(mErr)
				res.Aborted = true
				res.AbortReason = mErr.Error()
				res.Uncertain = append(res.Uncertain, VerifyUncertainItem{
					AssetID: e.item.AssetID, Name: e.item.Name, Code: code, Reason: mErr.Error(),
				})
				return res
			}
			res.Missing = append(res.Missing, VerifyMissingItem{
				AssetID: e.item.AssetID,
				RefID:   e.item.RefID,
				Reason:  "网盘文件已删除或重命名",
			})
		}
	}
	return res
}
