package alist

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	thumbCacheDirName = "thumb_cache"
	thumbMaxWidth     = 480
	thumbMaxHeight    = 360
	thumbJPEGQuality  = 74
	thumbCacheMaxFiles = 400
)

type ThumbRequest struct {
	RefID string `json:"ref_id"`
	Path  string `json:"path"`
	URL   string `json:"url"`
}

func thumbCacheDir(dataDir string) string {
	return filepath.Join(dataDir, thumbCacheDirName)
}

func thumbCacheFile(dataDir, baseURL, remotePath string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimRight(baseURL, "/")) + "|" + NormalizeRemotePath(remotePath)))
	return filepath.Join(thumbCacheDir(dataDir), hex.EncodeToString(sum[:])[:20]+".jpg")
}

func (c *Client) isAllowedProxyURL(raw string) bool {
	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	c.stateMu.Unlock()
	if baseURL == "" || strings.TrimSpace(raw) == "" {
		return false
	}
	tu, err1 := url.Parse(strings.TrimSpace(raw))
	bu, err2 := url.Parse(strings.TrimSpace(baseURL))
	if err1 != nil || err2 != nil {
		return false
	}
	if !strings.EqualFold(tu.Scheme, bu.Scheme) || !strings.EqualFold(tu.Host, bu.Host) {
		return false
	}
	return strings.HasPrefix(tu.Path, "/p/") || strings.HasPrefix(tu.Path, "/d/")
}

// downsampleArea shrinks src into dst using box-area averaging for crisp thumbnails with zero external deps.
func downsampleArea(src image.Image, maxW, maxH int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if sw <= maxW && sh <= maxH {
		return src
	}
	scaleW := float64(maxW) / float64(sw)
	scaleH := float64(maxH) / float64(sh)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	dw := int(float64(sw)*scale + 0.5)
	dh := int(float64(sh)*scale + 0.5)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// Fast path for YCbCr (standard JPEG decode output) using direct pixel sampling/averaging.
	ycbcr, isYCbCr := src.(*image.YCbCr)

	for y := 0; y < dh; y++ {
		sy0 := b.Min.Y + y*sh/dh
		sy1 := b.Min.Y + (y+1)*sh/dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > b.Max.Y {
			sy1 = b.Max.Y
		}
		// Cap sample stride on very large camera images (e.g. 6000x4000) to stay fast.
		stepY := 1
		if sy1-sy0 > 4 {
			stepY = (sy1 - sy0) / 3
		}
		for x := 0; x < dw; x++ {
			sx0 := b.Min.X + x*sw/dw
			sx1 := b.Min.X + (x+1)*sw/dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > b.Max.X {
				sx1 = b.Max.X
			}
			stepX := 1
			if sx1-sx0 > 4 {
				stepX = (sx1 - sx0) / 3
			}
			var sr, sg, sb, count uint32
			if isYCbCr {
				for sy := sy0; sy < sy1; sy += stepY {
					yOff := (sy - ycbcr.Rect.Min.Y) * ycbcr.YStride
					for sx := sx0; sx < sx1; sx += stepX {
						yi := yOff + (sx - ycbcr.Rect.Min.X)
						ci := ycbcr.COffset(sx, sy)
						r, g, bl := color.YCbCrToRGB(ycbcr.Y[yi], ycbcr.Cb[ci], ycbcr.Cr[ci])
						sr += uint32(r)
						sg += uint32(g)
						sb += uint32(bl)
						count++
					}
				}
				if count > 0 {
					dst.SetRGBA(x, y, color.RGBA{
						R: uint8(sr / count),
						G: uint8(sg / count),
						B: uint8(sb / count),
						A: 255,
					})
				}
			} else {
				for sy := sy0; sy < sy1; sy += stepY {
					for sx := sx0; sx < sx1; sx += stepX {
						r, g, bl, _ := src.At(sx, sy).RGBA()
						sr += r >> 8
						sg += g >> 8
						sb += bl >> 8
						count++
					}
				}
				if count > 0 {
					dst.SetRGBA(x, y, color.RGBA{
						R: uint8(sr / count),
						G: uint8(sg / count),
						B: uint8(sb / count),
						A: 255,
					})
				}
			}
		}
	}
	return dst
}

func encodeThumbJPEG(data []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	resized := downsampleArea(img, thumbMaxWidth, thumbMaxHeight)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: thumbJPEGQuality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pruneThumbCache(dir string, maxFiles int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= maxFiles {
		return
	}
	type fileAge struct {
		path string
		mod  time.Time
	}
	files := make([]fileAge, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, fileAge{path: filepath.Join(dir, e.Name()), mod: info.ModTime()})
	}
	if len(files) <= maxFiles {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	removeCount := len(files) - maxFiles
	for i := 0; i < removeCount; i++ {
		_ = os.Remove(files[i].path)
	}
}

// FetchThumbDataURL returns a small cached data:image/jpeg;base64,... thumbnail for an Alist /p/ or /d/ image URL.
func (c *Client) FetchThumbDataURL(ctx context.Context, req ThumbRequest) (string, error) {
	c.stateMu.Lock()
	baseURL := c.State.BaseURL
	c.stateMu.Unlock()
	if baseURL == "" {
		return "", &APIError{NeedAuth: true, Message: "尚未连接 OpenList/Alist 服务器"}
	}
	cacheFile := thumbCacheFile(c.DataDir, baseURL, req.Path)
	if cached, err := os.ReadFile(cacheFile); err == nil && len(cached) > 0 {
		return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(cached), nil
	}

	targetURL := strings.TrimSpace(req.URL)
	if !c.isAllowedProxyURL(targetURL) {
		info, err := c.GetFile(ctx, req.Path, true)
		if err != nil {
			return "", err
		}
		targetURL = info.ProxyURL
		if !c.isAllowedProxyURL(targetURL) {
			return "", &APIError{Message: "不支持的缩略图地址"}
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	c.maybeAttachAuth(httpReq, targetURL)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return "", translateHTTPError(resp.StatusCode, "")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("thumbnail http %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxProxyThumbBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(raw)) > maxProxyThumbBytes {
		return "", fmt.Errorf("image exceeds thumbnail limit")
	}

	jpgBytes, err := encodeThumbJPEG(raw)
	if err != nil {
		return "", err
	}

	dir := thumbCacheDir(c.DataDir)
	if err := os.MkdirAll(dir, 0o755); err == nil {
		tmp := cacheFile + ".tmp"
		if err := os.WriteFile(tmp, jpgBytes, 0o600); err == nil {
			_ = os.Rename(tmp, cacheFile)
		}
		pruneThumbCache(dir, thumbCacheMaxFiles)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBytes), nil
}
