package main

import (
	"testing"

	"github.com/Chillwinner/CineAlist/internal/alist"
)

func TestPipelineTrackerTransitions(t *testing.T) {
	emitted := 0
	tr := newPipelineTracker("cinealist", func(any) {
		emitted++
	})
	tr.SetScanning(true, 0)
	tr.InitItems(
		[]alist.MediaItem{
			{RefID: "r1", Name: "a.jpg", Size: 1024},
			{RefID: "r2", Name: "b.mp4", Size: 4096},
		},
		[]alist.MediaItem{
			{RefID: "r0", Name: "old.jpg", Size: 512},
		},
	)
	tr.UpdateItem("r1", "download", "running", "0.5 MB / 1.0 MB", 512, 1024, "", true)
	tr.UpdateItem("r1", "upload", "running", "uploading", 1024, 1024, "", true)
	tr.UpdateItem("r1", "done", "completed", "已入库", 1024, 1024, "", true)
	tr.UpdateItem("r2", "download", "failed", "网盘拉取失败", 0, 4096, "403 forbidden", true)

	snap := tr.Snapshot()
	if snap["total"].(int) != 3 {
		t.Fatalf("total=%v, want 3", snap["total"])
	}
	stages := snap["stages"].([]pipelineStageSnapshot)
	if len(stages) != 4 {
		t.Fatalf("stages=%d, want 4", len(stages))
	}
	if stages[3].Done != 1 || stages[3].Skipped != 1 || stages[3].Failed != 1 {
		t.Fatalf("unexpected done stage: %+v", stages[3])
	}
	if emitted < 5 {
		t.Fatalf("expected >=5 emissions, got %d", emitted)
	}
}
