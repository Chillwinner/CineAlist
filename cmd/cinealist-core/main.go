package main

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Chillwinner/CineAlist/internal/alist"
	"github.com/Chillwinner/CineAlist/internal/cinevec"
	"github.com/Chillwinner/CineAlist/internal/protocol"
)

func strField(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func boolField(m map[string]any, key string, def bool) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}

func intField(m map[string]any, key string, def int) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return def
}

func mergeFolderTags(base []string, remotePath string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, t := range base {
		add(t)
	}
	norm := strings.TrimPrefix(alist.NormalizeRemotePath(remotePath), "/")
	dir := path.Dir(norm)
	if dir != "." && dir != "/" && dir != "" {
		parts := strings.Split(dir, "/")
		if len(parts) > 0 {
			add(parts[0])
		}
		if len(parts) > 1 {
			add(parts[len(parts)-1])
		}
	}
	return out
}

func mergeTags(cfgTags []string, payload map[string]any) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || seen[strings.ToLower(t)] {
			return
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	for _, t := range cfgTags {
		add(t)
	}
	switch raw := payload["default_tags"].(type) {
	case string:
		for _, part := range strings.Split(raw, ",") {
			add(part)
		}
	case []any:
		for _, el := range raw {
			if s, ok := el.(string); ok {
				add(s)
			}
		}
	}
	return out
}

func main() {
	if len(os.Args) < 2 {
		protocol.EmitError("missing action argument")
		os.Exit(1)
	}
	action := os.Args[1]
	cfg := protocol.LoadConfig()
	payload := protocol.ReadPayload()

	switch action {
	case "status":
		handleStatus(cfg)
	case "connect":
		handleConnect(cfg, payload)
	case "disconnect":
		handleDisconnect(cfg)
	case "pin_favorite":
		handlePinFavorite(cfg, payload)
	case "list_dir":
		handleListDir(cfg, payload)
	case "fetch_thumbs":
		handleFetchThumbs(cfg, payload)
	case "import_media":
		handleImportMedia(cfg, payload)
	case "resolve":
		handleResolve(cfg, payload)
	case "verify_sources":
		handleVerifySources(cfg, payload)
	default:
		protocol.EmitError("unknown action: " + action)
		os.Exit(1)
	}
}

func handleStatus(cfg protocol.Config) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil {
		protocol.EmitResult(map[string]any{
			"connected":   false,
			"base_url":    "",
			"auth_mode":   "",
			"last_path":   "/",
			"favorites":   []alist.FavoriteDir{},
			"server_type": "unknown",
			"error":       err.Error(),
		})
		return
	}
	view := st.PublicView()
	view["error"] = ""
	protocol.EmitResult(view)
}

func handleConnect(cfg protocol.Config, payload map[string]any) {
	rawURL := strField(payload, "url")
	if rawURL == "" {
		rawURL = strField(payload, "base_url")
	}
	username := strField(payload, "username")
	password := strField(payload, "password")
	token := strField(payload, "token")

	st, _ := alist.LoadState(cfg.DataDir)
	cl := alist.NewClient(cfg.DataDir, st)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	initPath, needAuth, err := cl.Connect(ctx, rawURL, username, password, token)
	if needAuth {
		baseURL, parsedPath, parseErr := alist.ParseInputURL(rawURL)
		if parseErr == nil {
			initPath = parsedPath
		}
		msg := "该服务器需要登录，请输入账号和密码"
		if err != nil {
			msg = err.Error()
		}
		protocol.EmitResult(map[string]any{
			"connected":    false,
			"need_auth":    true,
			"base_url":     baseURL,
			"initial_path": initPath,
			"message":      msg,
		})
		return
	}
	if err != nil {
		protocol.EmitError(err.Error())
		os.Exit(1)
	}
	view := cl.State.PublicView()
	view["initial_path"] = initPath
	view["need_auth"] = false
	protocol.EmitResult(view)
}

func handleDisconnect(cfg protocol.Config) {
	if err := alist.ClearState(cfg.DataDir); err != nil {
		protocol.EmitError(err.Error())
		os.Exit(1)
	}
	protocol.EmitResult(map[string]any{
		"connected":   false,
		"base_url":    "",
		"auth_mode":   "",
		"last_path":   "/",
		"favorites":   []alist.FavoriteDir{},
		"server_type": "unknown",
	})
}

func handlePinFavorite(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitError("尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	normPath := alist.NormalizeRemotePath(strField(payload, "path"))
	action := strings.ToLower(strField(payload, "action"))
	if action == "" {
		action = "add"
	}
	name := strField(payload, "name")
	if name == "" {
		if normPath == "/" {
			name = "根目录"
		} else {
			name = path.Base(normPath)
		}
	}

	switch action {
	case "add":
		found := false
		for i := range st.Favorites {
			if st.Favorites[i].Path == normPath {
				st.Favorites[i].Name = name
				found = true
				break
			}
		}
		if !found {
			st.Favorites = append(st.Favorites, alist.FavoriteDir{
				Path:    normPath,
				Name:    name,
				AddedAt: time.Now().UTC().Format(time.RFC3339),
			})
		}
	case "remove":
		filtered := make([]alist.FavoriteDir, 0, len(st.Favorites))
		for _, fav := range st.Favorites {
			if fav.Path != normPath {
				filtered = append(filtered, fav)
			}
		}
		st.Favorites = filtered
	default:
		protocol.EmitError("invalid favorite action: " + action)
		os.Exit(1)
	}

	if err := alist.SaveState(cfg.DataDir, st); err != nil {
		protocol.EmitError("保存常用目录失败：" + err.Error())
		os.Exit(1)
	}
	favs := st.Favorites
	if favs == nil {
		favs = []alist.FavoriteDir{}
	}
	protocol.EmitResult(map[string]any{"favorites": favs})
}

func handleListDir(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitError("尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	targetPath := strField(payload, "path")
	if targetPath == "" {
		targetPath = st.LastPath
	}
	targetPath = alist.NormalizeRemotePath(targetPath)
	page := intField(payload, "page", 1)
	perPage := intField(payload, "per_page", 100)
	mediaType := strings.ToLower(strField(payload, "media_type"))
	recursive := boolField(payload, "recursive", false)

	cl := alist.NewClient(cfg.DataDir, st)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var res alist.ListResult
	if recursive {
		files, werr := cl.WalkMedia(ctx, targetPath, true, mediaType, 300)
		if werr != nil {
			protocol.EmitError(werr.Error())
			os.Exit(1)
		}
		res = alist.ListResult{
			Path:    targetPath,
			Folders: []alist.FolderItem{},
			Files:   files,
			Total:   len(files),
			HasMore: len(files) >= 300,
		}
	} else {
		res, err = cl.ListDir(ctx, targetPath, page, perPage)
		if err != nil {
			protocol.EmitError(err.Error())
			os.Exit(1)
		}
	}

	// Filter files by media_type if requested.
	if mediaType != "" && mediaType != "all" {
		filtered := make([]alist.MediaItem, 0, len(res.Files))
		for _, f := range res.Files {
			if f.Kind == mediaType {
				filtered = append(filtered, f)
			}
		}
		res.Files = filtered
	}

	// Mark already imported items using CineVec check endpoint.
	if len(res.Files) > 0 && cfg.APIURL != "" {
		cv := cinevec.New(cfg.APIURL, cfg.APIToken)
		refIDs := make([]string, 0, len(res.Files))
		for _, f := range res.Files {
			refIDs = append(refIDs, f.RefID)
		}
		existing := cv.CheckExisting(refIDs)
		for i := range res.Files {
			if existing[res.Files[i].RefID] {
				res.Files[i].AlreadyImported = true
			}
		}
	}

	// Persist last browsed directory.
	cl.State.LastPath = targetPath
	_ = alist.SaveState(cfg.DataDir, cl.State)

	protocol.EmitResult(res)
}

func parseExplicitItems(baseURL string, payload map[string]any) []alist.MediaItem {
	rawItems, ok := payload["items"].([]any)
	if !ok || len(rawItems) == 0 {
		return nil
	}
	var out []alist.MediaItem
	for _, el := range rawItems {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		remotePath := strField(m, "path")
		if remotePath == "" {
			continue
		}
		normPath := alist.NormalizeRemotePath(remotePath)
		name := strField(m, "name")
		if name == "" {
			name = path.Base(normPath)
		}
		refID := strField(m, "ref_id")
		if refID == "" {
			refID = alist.RefID(baseURL, normPath)
		}
		webURL := strField(m, "web_url")
		if webURL == "" {
			webURL = alist.BuildWebPageURL(baseURL, normPath)
		}
		var subs []string
		if rawSubs, ok := m["subtitles"].([]any); ok {
			for _, s := range rawSubs {
				if ss, ok := s.(string); ok && strings.TrimSpace(ss) != "" {
					subs = append(subs, strings.TrimSpace(ss))
				}
			}
		}
		out = append(out, alist.MediaItem{
			RefID:     refID,
			Name:      name,
			Path:      normPath,
			Kind:      strField(m, "kind"),
			Thumb:     strField(m, "thumb"),
			WebURL:    webURL,
			Subtitles: subs,
		})
	}
	return out
}

func handleImportMedia(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitError("尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	if cfg.APIURL == "" {
		protocol.EmitError("CINEVEC_API_URL 未配置，无法导入媒体")
		os.Exit(1)
	}

	cl := alist.NewClient(cfg.DataDir, st)
	cv := cinevec.New(cfg.APIURL, cfg.APIToken)

	storeOriginal := boolField(payload, "store_original", false)
	fastThumbOnly := boolField(payload, "fast_thumb_only", cfg.FastThumbOnly)
	recursive := boolField(payload, "recursive", false)
	mediaType := strings.ToLower(strField(payload, "media_type"))
	tags := mergeTags(cfg.DefaultTags, payload)

	concurrency := cfg.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > 3 {
		concurrency = 3
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tracker := newPipelineTracker("cinealist", nil)
	tracker.SetScanning(true, 0)

	items := parseExplicitItems(st.BaseURL, payload)
	if len(items) == 0 {
		targetPath := strField(payload, "path")
		if targetPath == "" {
			targetPath = st.LastPath
		}
		protocol.EmitProgress(0.02, "正在扫描远程目录…")
		var walkErr error
		items, walkErr = cl.WalkMedia(ctx, targetPath, recursive, mediaType, 500)
		if walkErr != nil {
			protocol.EmitError(walkErr.Error())
			os.Exit(1)
		}
	}

	if len(items) == 0 {
		tracker.SetScanning(false, 0)
		protocol.EmitResult(map[string]any{
			"imported": 0,
			"skipped":  0,
			"failed":   0,
			"paused":   false,
			"pipeline": tracker.Snapshot(),
		})
		return
	}

	// Skip already imported items only during bulk directory imports (not explicit selection).
	explicitMode := len(parseExplicitItems(st.BaseURL, payload)) > 0
	var imported, skipped, failed int32
	var paused atomic.Bool
	var pauseReasonMu sync.Mutex
	pauseReason := ""
	setPaused := func(reason string) {
		if paused.CompareAndSwap(false, true) {
			pauseReasonMu.Lock()
			pauseReason = reason
			pauseReasonMu.Unlock()
			protocol.EmitLog("已触发保护暂停：" + reason)
			cancel()
		}
	}

	toProcess := items
	var skippedItems []alist.MediaItem
	if !explicitMode {
		refIDs := make([]string, 0, len(items))
		for _, it := range items {
			refIDs = append(refIDs, it.RefID)
		}
		existing := cv.CheckExisting(refIDs)
		filtered := make([]alist.MediaItem, 0, len(items))
		for _, it := range items {
			if existing[it.RefID] {
				atomic.AddInt32(&skipped, 1)
				skippedItems = append(skippedItems, it)
				continue
			}
			filtered = append(filtered, it)
		}
		toProcess = filtered
	}
	tracker.InitItems(toProcess, skippedItems)

	total := len(toProcess)
	if total == 0 {
		protocol.EmitProgress(1.0, "全部媒体均已导入")
		protocol.EmitResult(map[string]any{
			"imported": 0,
			"skipped":  skipped,
			"failed":   0,
			"paused":   false,
			"pipeline": tracker.Snapshot(),
		})
		return
	}

	var done int32
	jobs := make(chan alist.MediaItem, total)
	for _, it := range toProcess {
		jobs <- it
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				if paused.Load() {
					return
				}
				cur := atomic.AddInt32(&done, 1)
				pct := 0.05 + 0.90*(float64(cur-1)/float64(total))
				protocol.EmitProgress(pct, fmt.Sprintf("正在导入 (%d/%d)：%s", cur, total, item.Name))

				if len(item.Subtitles) > 0 {
					protocol.EmitLog(fmt.Sprintf("检测到同名字幕：%s -> %s", item.Name, strings.Join(item.Subtitles, ", ")))
				}

				relPath := strings.TrimPrefix(alist.NormalizeRemotePath(item.Path), "/")
				if relPath == "" {
					relPath = item.Name
				}
				webURL := item.WebURL
				if webURL == "" {
					webURL = alist.BuildWebPageURL(st.BaseURL, item.Path)
				}
				itemTags := mergeFolderTags(tags, item.Path)
				meta := cinevec.ImportMeta{
					RelativePath:  relPath,
					DisplayName:   item.Name,
					RefID:         item.RefID,
					SourceURL:     webURL,
					Description:   "文件: " + item.Name,
					Tags:          itemTags,
					PluginID:      cfg.PluginID,
					StoreOriginal: storeOriginal,
					Vectorize:     true,
					ForceReimport: explicitMode,
					IsPrivate:     cfg.DefaultPrivate,
				}
				if len(item.Subtitles) > 0 {
					meta.Description = fmt.Sprintf("文件: %s（附带字幕: %s）", item.Name, path.Base(item.Subtitles[0]))
				}

				// Fast thumbnail-only mode when not storing originals.
				if fastThumbOnly && !storeOriginal && item.Thumb != "" {
					tracker.UpdateItem(item.RefID, "download", "running", "正在拉取缩略图", 0, item.Size, "", true)
					thumbBytes, err := cl.DownloadBytes(ctx, item.Thumb, 20*1024*1024)
					if err != nil {
						tracker.UpdateItem(item.RefID, "download", "failed", "缩略图拉取失败", 0, item.Size, err.Error(), true)
						if alist.IsCircuitBreak(err) {
							setPaused(err.Error())
							atomic.AddInt32(&failed, 1)
							return
						}
						protocol.EmitLog(fmt.Sprintf("缩略图下载失败（%s）：%s", item.Name, err.Error()))
						atomic.AddInt32(&failed, 1)
						continue
					}
					meta.StoreOriginal = false
					thumbName := item.Name + ".thumb.jpg"
					tracker.UpdateItem(item.RefID, "upload", "running", "上传缩略图至 CineVec 建索引", int64(len(thumbBytes)), int64(len(thumbBytes)), "", true)
					if err := cv.UploadBytes(thumbBytes, thumbName, meta); err != nil {
						tracker.UpdateItem(item.RefID, "upload", "failed", "导入本体失败", int64(len(thumbBytes)), int64(len(thumbBytes)), err.Error(), true)
						protocol.EmitLog(fmt.Sprintf("上传失败（%s）：%s", item.Name, err.Error()))
						atomic.AddInt32(&failed, 1)
						continue
					}
					tracker.UpdateItem(item.RefID, "done", "completed", "已入库", int64(len(thumbBytes)), int64(len(thumbBytes)), "", true)
					atomic.AddInt32(&imported, 1)
					continue
				}

				tracker.UpdateItem(item.RefID, "download", "running", "获取代理直链…", 0, item.Size, "", true)
				info, err := cl.GetFile(ctx, item.Path, cfg.PreferProxy)
				if err != nil {
					tracker.UpdateItem(item.RefID, "download", "failed", "获取直链失败", 0, item.Size, err.Error(), true)
					if alist.IsCircuitBreak(err) {
						setPaused(err.Error())
						atomic.AddInt32(&failed, 1)
						return
					}
					protocol.EmitLog(fmt.Sprintf("获取直链失败（%s）：%s", item.Name, err.Error()))
					atomic.AddInt32(&failed, 1)
					continue
				}
				if info.PlayURL == "" {
					tracker.UpdateItem(item.RefID, "download", "failed", "无可用播放地址", 0, item.Size, "未获取到播放地址", true)
					protocol.EmitLog(fmt.Sprintf("跳过（无可用播放地址）：%s", item.Name))
					atomic.AddInt32(&failed, 1)
					continue
				}

				dlStart := time.Now()
				tmpPath, dlBytes, err := cl.DownloadToTempWithProgress(ctx, info.PlayURL, item.Name, func(written, dlTotal int64) {
					tot := dlTotal
					if tot <= 0 {
						tot = item.Size
					}
					elapsed := time.Since(dlStart).Seconds()
					speed := ""
					if elapsed > 0.2 {
						mbps := float64(written) / (1024.0 * 1024.0) / elapsed
						speed = fmt.Sprintf(" · %.1f MB/s", mbps)
					}
					detail := fmt.Sprintf("%s / %s%s", fmtPipelineMB(written), fmtPipelineMB(tot), speed)
					tracker.UpdateItem(item.RefID, "download", "running", detail, written, tot, "", false)
				})
				if err != nil {
					tracker.UpdateItem(item.RefID, "download", "failed", "网盘拉取失败", 0, item.Size, err.Error(), true)
					if alist.IsCircuitBreak(err) {
						setPaused(err.Error())
						atomic.AddInt32(&failed, 1)
						return
					}
					protocol.EmitLog(fmt.Sprintf("下载失败（%s）：%s", item.Name, err.Error()))
					atomic.AddInt32(&failed, 1)
					continue
				}
				tracker.UpdateItem(item.RefID, "upload", "running", "上传至 CineVec 并触发预处理/向量索引…", dlBytes, dlBytes, "", true)
				uploadErr := func() error {
					defer os.Remove(tmpPath)
					return cv.UploadImport(tmpPath, meta)
				}()
				if uploadErr != nil {
					tracker.UpdateItem(item.RefID, "upload", "failed", "导入本体失败", dlBytes, dlBytes, uploadErr.Error(), true)
					protocol.EmitLog(fmt.Sprintf("上传 CineVec 失败（%s）：%s", item.Name, uploadErr.Error()))
					atomic.AddInt32(&failed, 1)
					continue
				}
				tracker.UpdateItem(item.RefID, "done", "completed", "已入库", dlBytes, dlBytes, "", true)
				atomic.AddInt32(&imported, 1)
			}
		}()
	}
	wg.Wait()

	pauseReasonMu.Lock()
	reason := pauseReason
	pauseReasonMu.Unlock()

	if paused.Load() {
		protocol.EmitProgress(1.0, "已因限流/权限保护暂停")
	} else {
		protocol.EmitProgress(1.0, "导入完成")
	}
	snap := tracker.Snapshot()
	protocol.EmitPipeline(snap)
	protocol.EmitResult(map[string]any{
		"imported":     atomic.LoadInt32(&imported),
		"skipped":      atomic.LoadInt32(&skipped),
		"failed":       atomic.LoadInt32(&failed),
		"paused":       paused.Load(),
		"pause_reason": reason,
		"pipeline":     snap,
	})
}

func handleResolve(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitError("尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	locator := strField(payload, "locator")
	if locator == "" {
		protocol.EmitError("缺少资源定位地址 (locator)")
		os.Exit(1)
	}
	remotePath, ok := alist.ExtractRemotePathFromURL(st.BaseURL, locator)
	if !ok {
		protocol.EmitError("该资源地址与当前已连接的 OpenList/Alist 服务器不匹配")
		os.Exit(1)
	}

	cl := alist.NewClient(cfg.DataDir, st)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	info, err := cl.GetFile(ctx, remotePath, cfg.PreferProxy)
	if err != nil {
		if alist.IsNotFound(err) && cl.ProbeMount(ctx, remotePath) == nil {
			protocol.EmitStructuredError("not_found", true, err.Error())
			os.Exit(1)
		}
		protocol.EmitError(err.Error())
		os.Exit(1)
	}
	if info.PlayURL == "" {
		protocol.EmitError("未获取到可用的播放地址")
		os.Exit(1)
	}
	protocol.EmitResult(map[string]any{
		"play_url":     info.PlayURL,
		"external_url": alist.BuildWebPageURL(st.BaseURL, remotePath),
		"ttl":          300,
	})
}

func handleVerifySources(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitStructuredError("auth_error", false, "尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	rawItems, _ := payload["items"].([]any)
	items := make([]alist.VerifyItemInput, 0, len(rawItems))
	for _, el := range rawItems {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		aid := strField(m, "asset_id")
		loc := strField(m, "locator")
		if aid == "" || loc == "" {
			continue
		}
		items = append(items, alist.VerifyItemInput{
			AssetID: aid,
			RefID:   strField(m, "ref_id"),
			Locator: loc,
			Name:    strField(m, "name"),
		})
	}
	cl := alist.NewClient(cfg.DataDir, st)
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	res := cl.VerifySources(ctx, items)
	protocol.EmitResult(res)
}

type pipelineStageSnapshot struct {
	ID      string `json:"id"`
	Waiting int    `json:"waiting"`
	Running int    `json:"running"`
	Done    int    `json:"done"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped,omitempty"`
}

type pipelineItemState struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Stage      string `json:"stage"`  // scan | download | upload | done
	Status     string `json:"status"` // waiting | running | completed | skipped | failed
	Detail     string `json:"detail,omitempty"`
	BytesDone  int64  `json:"bytes_done,omitempty"`
	BytesTotal int64  `json:"bytes_total,omitempty"`
	Error      string `json:"error,omitempty"`
	seq        int
}

type pipelineTracker struct {
	mu       sync.Mutex
	source   string
	total    int
	scanDone int
	scanRun  int
	items    map[string]*pipelineItemState
	order    []string
	seq      int
	lastEmit time.Time
	emitFn   func(any)
}

func newPipelineTracker(source string, emitFn func(any)) *pipelineTracker {
	if emitFn == nil {
		emitFn = protocol.EmitPipeline
	}
	return &pipelineTracker{
		source: source,
		items:  make(map[string]*pipelineItemState),
		emitFn: emitFn,
	}
}

func fmtPipelineMB(b int64) string {
	if b <= 0 {
		return "0 MB"
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.0f KB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024.0*1024.0))
}

func (p *pipelineTracker) SetScanning(running bool, total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if running {
		p.scanRun = 1
	} else {
		p.scanRun = 0
		p.scanDone = total
	}
	p.total = total
	p.emitLocked(true)
}

func (p *pipelineTracker) InitItems(todo []alist.MediaItem, skipped []alist.MediaItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.scanRun = 0
	p.total = len(todo) + len(skipped)
	p.scanDone = p.total
	for _, it := range skipped {
		p.seq++
		p.order = append(p.order, it.RefID)
		p.items[it.RefID] = &pipelineItemState{
			ID:     it.RefID,
			Name:   it.Name,
			Stage:  "done",
			Status: "skipped",
			Detail: "已存在，跳过",
			seq:    p.seq,
		}
	}
	for _, it := range todo {
		p.seq++
		p.order = append(p.order, it.RefID)
		p.items[it.RefID] = &pipelineItemState{
			ID:         it.RefID,
			Name:       it.Name,
			Stage:      "download",
			Status:     "waiting",
			Detail:     "等待拉取",
			BytesTotal: it.Size,
			seq:        p.seq,
		}
	}
	p.emitLocked(true)
}

func (p *pipelineTracker) UpdateItem(id, stage, status, detail string, bytesDone, bytesTotal int64, errMsg string, force bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	it, ok := p.items[id]
	if !ok {
		return
	}
	p.seq++
	it.Stage = stage
	it.Status = status
	it.Detail = detail
	if bytesDone >= 0 {
		it.BytesDone = bytesDone
	}
	if bytesTotal > 0 {
		it.BytesTotal = bytesTotal
	}
	it.Error = errMsg
	it.seq = p.seq
	p.emitLocked(force)
}

func (p *pipelineTracker) Snapshot() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buildSnapshotLocked()
}

func (p *pipelineTracker) emitLocked(force bool) {
	if !force && time.Since(p.lastEmit) < 250*time.Millisecond {
		return
	}
	p.lastEmit = time.Now()
	p.emitFn(p.buildSnapshotLocked())
}

func (p *pipelineTracker) buildSnapshotLocked() map[string]any {
	dlWait, dlRun, dlDone, dlFail := 0, 0, 0, 0
	upWait, upRun, upDone, upFail := 0, 0, 0, 0
	doneOK, doneSkip, doneFail := 0, 0, 0

	var runningItems, failedItems, doneItems, waitingItems []pipelineItemState
	for _, id := range p.order {
		it := p.items[id]
		if it == nil {
			continue
		}
		switch it.Stage {
		case "download":
			switch it.Status {
			case "waiting":
				dlWait++
				waitingItems = append(waitingItems, *it)
			case "running":
				dlRun++
				runningItems = append(runningItems, *it)
			case "failed":
				dlFail++
				doneFail++
				failedItems = append(failedItems, *it)
			}
		case "upload":
			dlDone++
			switch it.Status {
			case "waiting":
				upWait++
				waitingItems = append(waitingItems, *it)
			case "running":
				upRun++
				runningItems = append(runningItems, *it)
			case "failed":
				upFail++
				doneFail++
				failedItems = append(failedItems, *it)
			}
		case "done":
			if it.Status == "completed" {
				dlDone++
				upDone++
				doneOK++
				doneItems = append(doneItems, *it)
			} else if it.Status == "skipped" {
				doneSkip++
				doneItems = append(doneItems, *it)
			} else if it.Status == "failed" {
				doneFail++
				failedItems = append(failedItems, *it)
			}
		}
	}

	const maxItems = 80
	capped := make([]pipelineItemState, 0, maxItems)
	appendSlice := func(src []pipelineItemState) {
		for _, el := range src {
			if len(capped) >= maxItems {
				return
			}
			capped = append(capped, el)
		}
	}
	appendSlice(runningItems)
	appendSlice(failedItems)
	if len(doneItems) > 25 && len(capped)+len(doneItems)+len(waitingItems) > maxItems {
		doneItems = doneItems[len(doneItems)-25:]
	}
	appendSlice(doneItems)
	appendSlice(waitingItems)

	stages := []pipelineStageSnapshot{
		{ID: "scan", Waiting: 0, Running: p.scanRun, Done: p.scanDone, Failed: 0},
		{ID: "download", Waiting: dlWait, Running: dlRun, Done: dlDone, Failed: dlFail},
		{ID: "upload", Waiting: upWait, Running: upRun, Done: upDone, Failed: upFail},
		{ID: "done", Waiting: 0, Running: 0, Done: doneOK, Failed: doneFail, Skipped: doneSkip},
	}
	return map[string]any{
		"source":     p.source,
		"total":      p.total,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
		"stages":     stages,
		"items":      capped,
	}
}

func handleFetchThumbs(cfg protocol.Config, payload map[string]any) {
	st, err := alist.LoadState(cfg.DataDir)
	if err != nil || st.BaseURL == "" {
		protocol.EmitError("尚未连接 OpenList/Alist 服务器")
		os.Exit(1)
	}
	rawItems, ok := payload["items"].([]any)
	if !ok || len(rawItems) == 0 {
		protocol.EmitResult(map[string]any{"thumbs": map[string]string{}})
		return
	}
	const maxBatch = 4
	reqs := make([]alist.ThumbRequest, 0, maxBatch)
	for _, el := range rawItems {
		if len(reqs) >= maxBatch {
			break
		}
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		refID := strField(m, "ref_id")
		remotePath := strField(m, "path")
		rawURL := strField(m, "url")
		if refID == "" || remotePath == "" {
			continue
		}
		reqs = append(reqs, alist.ThumbRequest{
			RefID: refID,
			Path:  remotePath,
			URL:   rawURL,
		})
	}

	cl := alist.NewClient(cfg.DataDir, st)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	var mu sync.Mutex
	thumbs := make(map[string]string, len(reqs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for _, r := range reqs {
		wg.Add(1)
		go func(tr alist.ThumbRequest) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dataURL, err := cl.FetchThumbDataURL(ctx, tr)
			if err != nil || dataURL == "" {
				return
			}
			mu.Lock()
			thumbs[tr.RefID] = dataURL
			mu.Unlock()
		}(r)
	}
	wg.Wait()
	protocol.EmitResult(map[string]any{"thumbs": thumbs})
}
