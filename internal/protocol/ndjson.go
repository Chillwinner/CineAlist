package protocol

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Config struct {
	APIURL         string
	APIToken       string
	PluginID       string
	DataDir        string
	FFmpegPath     string
	PreferProxy    bool
	Concurrency    int
	FastThumbOnly  bool
	DefaultTags    []string
	DefaultPrivate bool
}

func LoadConfig() Config {
	cfg := Config{
		APIURL:      strings.TrimRight(os.Getenv("CINEVEC_API_URL"), "/"),
		APIToken:    os.Getenv("CINEVEC_API_TOKEN"),
		PluginID:    os.Getenv("CINEVEC_PLUGIN_ID"),
		DataDir:     os.Getenv("CINEVEC_PLUGIN_DATA_DIR"),
		FFmpegPath:  strings.TrimSpace(os.Getenv("CINEVEC_FFMPEG_PATH")),
		PreferProxy: true,
		Concurrency: 1,
	}
	if cfg.PluginID == "" {
		cfg.PluginID = "cinealist"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = filepath.Join(".", ".data")
	}
	_ = os.MkdirAll(cfg.DataDir, 0o755)

	raw := os.Getenv("CINEVEC_PLUGIN_CONFIG")
	if raw != "" {
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			if v, ok := m["prefer_proxy"].(bool); ok {
				cfg.PreferProxy = v
			}
			if v, ok := m["concurrency"].(float64); ok {
				c := int(v)
				if c < 1 {
					c = 1
				}
				if c > 3 {
					c = 3
				}
				cfg.Concurrency = c
			}
			if v, ok := m["fast_thumb_only"].(bool); ok {
				cfg.FastThumbOnly = v
			}
			if v, ok := m["default_private"].(bool); ok {
				cfg.DefaultPrivate = v
			}
			if v, ok := m["default_tags"].(string); ok && strings.TrimSpace(v) != "" {
				for _, part := range strings.Split(v, ",") {
					if t := strings.TrimSpace(part); t != "" {
						cfg.DefaultTags = append(cfg.DefaultTags, t)
					}
				}
			}
		}
	}
	return cfg
}

func ReadPayload() map[string]any {
	data, err := io.ReadAll(os.Stdin)
	if err != nil || len(data) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]any{}
	}
	return out
}

var emitMu sync.Mutex

func Emit(obj map[string]any) {
	b, err := json.Marshal(obj)
	if err != nil {
		return
	}
	emitMu.Lock()
	defer emitMu.Unlock()
	_, _ = fmt.Fprintln(os.Stdout, string(b))
}

func EmitProgress(pct float64, step string) {
	Emit(map[string]any{"type": "progress", "progress": pct, "step": step})
}

func EmitPipeline(data any) {
	Emit(map[string]any{"type": "pipeline", "data": data})
}

func EmitLog(line string) {
	Emit(map[string]any{"type": "log", "message": line})
}

func EmitResult(data any) {
	Emit(map[string]any{"type": "result", "data": data})
}

func EmitError(msg string) {
	Emit(map[string]any{"type": "error", "message": msg})
}

func EmitStructuredError(code string, permanent bool, msg string) {
	Emit(map[string]any{
		"type":      "error",
		"code":      code,
		"permanent": permanent,
		"message":   msg,
	})
}
