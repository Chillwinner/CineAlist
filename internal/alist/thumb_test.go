package alist

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func makeTestJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / w),
				G: uint8((y * 255) / h),
				B: 128,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	return buf.Bytes()
}

func TestFetchThumbDataURLDownscaleAndCache(t *testing.T) {
	bigJPG := makeTestJPEG(1600, 900)
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(bigJPG)
	}))
	defer srv.Close()

	c := NewClient(t.TempDir(), State{BaseURL: srv.URL, AuthMode: "guest"})
	req := ThumbRequest{
		RefID: "ref1",
		Path:  "/夸克网盘/photos/DSC001.JPG",
		URL:   srv.URL + "/p/%E5%A4%B8%E5%85%8B%E7%BD%91%E7%9B%98/photos/DSC001.JPG?sign=abc",
	}

	out1, err := c.FetchThumbDataURL(context.Background(), req)
	if err != nil {
		t.Fatalf("first FetchThumbDataURL failed: %v", err)
	}
	if !strings.HasPrefix(out1, "data:image/jpeg;base64,") {
		t.Fatalf("unexpected data url prefix")
	}

	// Second call must hit disk cache with no extra HTTP request.
	out2, err := c.FetchThumbDataURL(context.Background(), req)
	if err != nil || out2 != out1 {
		t.Fatalf("cached FetchThumbDataURL mismatch: err=%v", err)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 HTTP hit due to disk cache, got %d", hits)
	}
}

func TestIsAllowedProxyURLRejectsForeignOrigin(t *testing.T) {
	c := NewClient(t.TempDir(), State{BaseURL: "http://127.0.0.1:5244", AuthMode: "password"})
	if !c.isAllowedProxyURL("http://127.0.0.1:5244/p/a/b.jpg?sign=1") {
		t.Fatalf("expected same-origin /p/ URL allowed")
	}
	if c.isAllowedProxyURL("http://evil.example.com/p/a/b.jpg?sign=1") {
		t.Fatalf("expected foreign origin rejected")
	}
	if c.isAllowedProxyURL("http://127.0.0.1:5244/api/admin/storage/list") {
		t.Fatalf("expected non-media path rejected")
	}
}
