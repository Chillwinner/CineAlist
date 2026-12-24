package alist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseInputURL(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantBase string
		wantPath string
		wantErr  bool
	}{
		{
			name:     "full browser url with encoded cjk and query",
			input:    "http://192.168.1.10:5244/115/%E7%94%B5%E5%BD%B1?page=1#top",
			wantBase: "http://192.168.1.10:5244",
			wantPath: "/115/电影",
		},
		{
			name:     "missing scheme and trailing slash",
			input:    "192.168.1.10:5244/Movies/2026/",
			wantBase: "http://192.168.1.10:5244",
			wantPath: "/Movies/2026",
		},
		{
			name:     "https root",
			input:    "https://alist.example.com/",
			wantBase: "https://alist.example.com",
			wantPath: "/",
		},
		{
			name:     "spaces and plus preserved",
			input:    "http://localhost:5244/dir/a%20b+c/",
			wantBase: "http://localhost:5244",
			wantPath: "/dir/a b+c",
		},
		{
			name:    "empty",
			input:   "   ",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base, p, err := ParseInputURL(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if base != tc.wantBase || p != tc.wantPath {
				t.Fatalf("got (%q, %q), want (%q, %q)", base, p, tc.wantBase, tc.wantPath)
			}
		})
	}
}

func TestBuildWebPageURL(t *testing.T) {
	got := BuildWebPageURL("http://192.168.1.10:5244/", "/115/电影/My Clip #1.mp4")
	want := "http://192.168.1.10:5244/115/%E7%94%B5%E5%BD%B1/My%20Clip%20%231.mp4"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if root := BuildWebPageURL("http://192.168.1.10:5244", "/"); root != "http://192.168.1.10:5244/" {
		t.Fatalf("root got %q", root)
	}
}

func TestExtractRemotePathFromURL(t *testing.T) {
	base := "http://192.168.1.10:5244"
	p, ok := ExtractRemotePathFromURL(base, "http://192.168.1.10:5244/115/%E7%94%B5%E5%BD%B1/a.mp4")
	if !ok || p != "/115/电影/a.mp4" {
		t.Fatalf("got (%q, %v)", p, ok)
	}
	p2, ok2 := ExtractRemotePathFromURL(base, "http://192.168.1.10:5244/p/115/%E7%94%B5%E5%BD%B1/a.mp4?sign=abc")
	if !ok2 || p2 != "/115/电影/a.mp4" {
		t.Fatalf("proxy strip got (%q, %v)", p2, ok2)
	}
	if _, ok := ExtractRemotePathFromURL(base, "http://other-host:5244/115/a.mp4"); ok {
		t.Fatalf("expected mismatch origin to fail")
	}
}

func TestConnectGuestAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/fs/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"message": "success",
				"data":    map[string]any{"content": []any{}, "total": 0},
			})
		case "/api/public/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200,
				"data": map[string]any{"site_title": "OpenList Home"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := NewClient(dir, State{})
	initPath, needAuth, err := c.Connect(context.Background(), srv.URL+"/115/%E7%94%B5%E5%BD%B1?page=1", "", "", "")
	if err != nil || needAuth {
		t.Fatalf("unexpected err=%v needAuth=%v", err, needAuth)
	}
	if initPath != "/115/电影" {
		t.Fatalf("initPath=%q", initPath)
	}
	if c.State.AuthMode != "guest" {
		t.Fatalf("auth_mode=%q, want guest", c.State.AuthMode)
	}
	if c.State.ServerType != "openlist" {
		t.Fatalf("server_type=%q, want openlist", c.State.ServerType)
	}
	pub := c.State.PublicView()
	if _, hasTok := pub["token"]; hasTok {
		t.Fatalf("PublicView must not leak token")
	}
	if _, hasPass := pub["password"]; hasPass {
		t.Fatalf("PublicView must not leak password")
	}
}

func TestConnectNeedAuthPasswordAndAutoRelogin(t *testing.T) {
	var loginCalls int32
	var currentValidToken atomic.Value
	currentValidToken.Store("tok-1")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			var req struct {
				Username string `json:"username"`
				Password string `json:"password"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Username != "admin" || req.Password != "secret" {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "password is incorrect"})
				return
			}
			n := atomic.AddInt32(&loginCalls, 1)
			tok := "tok-1"
			if n >= 2 {
				tok = "tok-2"
			}
			currentValidToken.Store(tok)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"message": "success",
				"data":    map[string]any{"token": tok},
			})
		case "/api/fs/list":
			auth := r.Header.Get("Authorization")
			valid := currentValidToken.Load().(string)
			if auth == "" || auth != valid {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 401, "message": "token is invalidated"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    200,
				"message": "success",
				"data":    map[string]any{"content": []any{}, "total": 0},
			})
		case "/api/public/settings":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"site_title": "AList"}})
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := NewClient(dir, State{})

	// Guest probe should signal need_auth.
	_, needAuth, err := c.Connect(context.Background(), srv.URL, "", "", "")
	if !needAuth || err == nil {
		t.Fatalf("expected needAuth=true, got needAuth=%v err=%v", needAuth, err)
	}

	// Wrong password translates to clear Chinese message.
	_, needAuth, err = c.Connect(context.Background(), srv.URL, "admin", "wrong", "")
	if !needAuth || !strings.Contains(err.Error(), "账号或密码不对") {
		t.Fatalf("unexpected wrong password error: needAuth=%v err=%v", needAuth, err)
	}

	// Right password succeeds.
	_, needAuth, err = c.Connect(context.Background(), srv.URL, "admin", "secret", "")
	if err != nil || needAuth {
		t.Fatalf("login failed: needAuth=%v err=%v", needAuth, err)
	}
	if c.State.AuthMode != "password" || c.State.Token != "tok-1" {
		t.Fatalf("unexpected state: %+v", c.State)
	}

	// Expire token server-side; ListDir should auto re-login once and succeed.
	currentValidToken.Store("tok-2")
	if _, err := c.ListDir(context.Background(), "/", 1, 20); err != nil {
		t.Fatalf("auto re-login ListDir failed: %v", err)
	}
	if c.State.Token != "tok-2" {
		t.Fatalf("expected refreshed token tok-2, got %q", c.State.Token)
	}
	if atomic.LoadInt32(&loginCalls) != 2 {
		t.Fatalf("expected 2 login calls, got %d", loginCalls)
	}
}

func TestConnectForbiddenAndUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "message": "forbidden"})
	}))
	defer srv.Close()

	c := NewClient(t.TempDir(), State{})
	_, needAuth, err := c.Connect(context.Background(), srv.URL+"/secret", "", "", "")
	if err == nil || needAuth {
		t.Fatalf("expected forbidden non-needAuth error, got needAuth=%v err=%v", needAuth, err)
	}
	if !strings.Contains(err.Error(), "没有查看此文件夹的权限") {
		t.Fatalf("unexpected 403 message: %v", err)
	}

	// Closed local port -> unreachable message.
	srv.Close()
	_, _, err = c.Connect(context.Background(), srv.URL, "", "", "")
	if err == nil || !strings.Contains(err.Error(), "连不上服务器") {
		t.Fatalf("unexpected unreachable message: %v", err)
	}
}

func TestListDirClassification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    200,
			"message": "success",
			"data": map[string]any{
				"total":    5,
				"provider": "115 Cloud",
				"content": []any{
					map[string]any{"name": "SubFolder", "is_dir": true, "size": 0},
					map[string]any{"name": "movie.mp4", "is_dir": false, "size": 1024, "thumb": "http://t/1.jpg"},
					map[string]any{"name": "movie.srt", "is_dir": false, "size": 120},
					map[string]any{"name": "photo.png", "is_dir": false, "size": 512},
					map[string]any{"name": "notes.txt", "is_dir": false, "size": 42},
				},
			},
		})
	}))
	defer srv.Close()

	c := NewClient(t.TempDir(), State{BaseURL: srv.URL, AuthMode: "guest"})
	res, err := c.ListDir(context.Background(), "/电影", 1, 50)
	if err != nil {
		t.Fatalf("ListDir failed: %v", err)
	}
	if len(res.Folders) != 1 || res.Folders[0].Path != "/电影/SubFolder" {
		t.Fatalf("unexpected folders: %+v", res.Folders)
	}
	if len(res.Files) != 2 {
		t.Fatalf("expected 2 media files, got %d: %+v", len(res.Files), res.Files)
	}
	var movie *MediaItem
	for i := range res.Files {
		if res.Files[i].Name == "movie.mp4" {
			movie = &res.Files[i]
		}
	}
	if movie == nil || movie.Kind != "video" {
		t.Fatalf("missing classified video: %+v", res.Files)
	}
	if !strings.HasPrefix(movie.RefID, "cinealist:") || len(strings.Split(movie.RefID, ":")) != 3 {
		t.Fatalf("unexpected ref_id format: %q", movie.RefID)
	}
	if len(movie.Subtitles) != 1 || movie.Subtitles[0] != "/电影/movie.srt" {
		t.Fatalf("expected sibling subtitle attached, got %+v", movie.Subtitles)
	}
}

func TestListDirImageThumbProxyFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    200,
			"message": "success",
			"data": map[string]any{
				"total":    6,
				"provider": "Quark",
				"content": []any{
					map[string]any{"name": "has_thumb.jpg", "is_dir": false, "size": 1024, "thumb": "https://cdn/t.jpg", "sign": "s1"},
					map[string]any{"name": "DSC 001.JPG", "is_dir": false, "size": 5_000_000, "thumb": "", "sign": "sig=1:0"},
					map[string]any{"name": "no_sign.png", "is_dir": false, "size": 1024, "thumb": "", "sign": ""},
					map[string]any{"name": "clip.mp4", "is_dir": false, "size": 10_000_000, "thumb": "", "sign": "sv1"},
					map[string]any{"name": "raw.heic", "is_dir": false, "size": 2_000_000, "thumb": "", "sign": "sh1"},
					map[string]any{"name": "huge.png", "is_dir": false, "size": 25 * 1024 * 1024, "thumb": "", "sign": "sbig"},
				},
			},
		})
	}))
	defer srv.Close()

	// Password mode: requires sign for fallback.
	c := NewClient(t.TempDir(), State{BaseURL: srv.URL, AuthMode: "password"})
	res, err := c.ListDir(context.Background(), "/夸克网盘/照片", 1, 50)
	if err != nil {
		t.Fatalf("ListDir failed: %v", err)
	}
	byName := map[string]MediaItem{}
	for _, f := range res.Files {
		byName[f.Name] = f
	}
	if got := byName["has_thumb.jpg"].Thumb; got != "https://cdn/t.jpg" {
		t.Fatalf("explicit thumb overwritten: %q", got)
	}
	if byName["has_thumb.jpg"].ThumbIsProxy {
		t.Fatalf("explicit thumb must not be marked proxy")
	}
	wantFallback := srv.URL + "/p/%E5%A4%B8%E5%85%8B%E7%BD%91%E7%9B%98/%E7%85%A7%E7%89%87/DSC%20001.JPG?sign=sig%3D1%3A0"
	if got := byName["DSC 001.JPG"].Thumb; got != wantFallback {
		t.Fatalf("fallback thumb=%q, want %q", got, wantFallback)
	}
	if !byName["DSC 001.JPG"].ThumbIsProxy {
		t.Fatalf("fallback thumb must be marked ThumbIsProxy=true")
	}
	if got := byName["no_sign.png"].Thumb; got != "" {
		t.Fatalf("password mode without sign should stay empty, got %q", got)
	}
	if got := byName["clip.mp4"].Thumb; got != "" {
		t.Fatalf("video should not fall back to /p/, got %q", got)
	}
	if got := byName["raw.heic"].Thumb; got != "" {
		t.Fatalf("non-browser image should not fall back to /p/, got %q", got)
	}
	if got := byName["huge.png"].Thumb; got != "" {
		t.Fatalf("oversized image should not fall back to /p/, got %q", got)
	}

	// Guest mode: allows fallback without sign.
	g := NewClient(t.TempDir(), State{BaseURL: srv.URL, AuthMode: "guest"})
	gres, err := g.ListDir(context.Background(), "/夸克网盘/照片", 1, 50)
	if err != nil {
		t.Fatalf("guest ListDir failed: %v", err)
	}
	for _, f := range gres.Files {
		if f.Name == "no_sign.png" {
			want := srv.URL + "/p/%E5%A4%B8%E5%85%8B%E7%BD%91%E7%9B%98/%E7%85%A7%E7%89%87/no_sign.png"
			if f.Thumb != want {
				t.Fatalf("guest fallback thumb=%q, want %q", f.Thumb, want)
			}
		}
	}
}

func TestResolveURLPreferenceAndCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":    200,
			"message": "success",
			"data": map[string]any{
				"name":     "clip.mp4",
				"raw_url":  "https://cdn.example.com/clip.mp4?expires=1",
				"sign":     "sig123",
				"thumb":    "https://cdn.example.com/thumb.jpg",
				"provider": "115",
				"size":     999,
			},
		})
	}))
	defer srv.Close()

	now := time.Now()
	c := NewClient(t.TempDir(), State{BaseURL: srv.URL, AuthMode: "password"})
	c.Now = func() time.Time { return now }

	// prefer_proxy = true -> /p/ URL with ?sign=
	info, err := c.GetFile(context.Background(), "/电影/clip.mp4", true)
	if err != nil {
		t.Fatalf("GetFile failed: %v", err)
	}
	wantProxy := srv.URL + "/p/%E7%94%B5%E5%BD%B1/clip.mp4?sign=sig123"
	if info.PlayURL != wantProxy {
		t.Fatalf("prefer_proxy=true got %q, want %q", info.PlayURL, wantProxy)
	}

	// Second call with prefer_proxy=false must hit cache (hits == 1) and return raw_url.
	info2, err := c.GetFile(context.Background(), "/电影/clip.mp4", false)
	if err != nil {
		t.Fatalf("cached GetFile failed: %v", err)
	}
	if info2.PlayURL != "https://cdn.example.com/clip.mp4?expires=1" {
		t.Fatalf("prefer_proxy=false got %q", info2.PlayURL)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 server hit due to cache, got %d", hits)
	}
}
