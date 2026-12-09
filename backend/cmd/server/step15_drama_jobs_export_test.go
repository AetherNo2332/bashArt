package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"yingce/backend/internal/database"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
)

// Exercise the real domain and cmd adapters against persisted rows and local
// resource bytes. No scheduler, upstream provider, ffmpeg or network is started.
func newDramaExportTestRuntime(t *testing.T) (*drama.Runtime, *gorm.DB, string) {
	t.Helper()
	svc, db, dataDir := newDramaExportTestService(t)
	repo := repository.New(db)
	creationRun, err := newStep15CreationApplication(repo, svc, svc.Canvas().ValidateCanvasMediaAssets)
	if err != nil {
		t.Fatal(err)
	}
	creation, err := newStep15CreationRuntime(repo, svc, creationRun)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := newStep15DramaRuntime(step15DramaOptions{
		Service: svc, Repository: repo, Coordinator: svc.PlatformCoordinator(),
		Generation: creation.Gateway, Skills: skills.New(repo, dataDir, nil),
		Jobs: dramaExportTestJobOptions(svc, repo),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.DramaApplication = runtime
	return runtime, db, dataDir
}

func newDramaExportTestService(t *testing.T) (*service.Service, *gorm.DB, string) {
	t.Helper()
	t.Setenv("REDIS_URL", "")
	dataDir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, "drama-export.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	svc := service.New(repo, dataDir)
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := svc.ValidateRuntime(); err != nil {
		t.Fatal(err)
	}
	configureDramaExportTestService(t, repo, svc, dataDir)
	return svc, db, dataDir
}

func dramaExportTestJobOptions(svc *service.Service, repo *repository.Repository) dramaJobsOptions {
	return dramaJobsOptions{
		Service: svc, Repository: repo, Coordinator: svc.PlatformCoordinator(),
		Worker:              &dramaWorker{worker: svc.WorkerRuntime(), wake: make(chan struct{}, 1), dispatch: svc.WakeTaskDispatcher},
		FFmpegBinary:        func() (string, error) { return "", errors.New("export must not execute ffmpeg") },
		ProbeAudio:          func(context.Context, string) (bool, error) { return false, errors.New("export must not probe audio") },
		ResolveVoiceProfile: svc.ProjectRuntime.ResolveVoiceProfile,
	}
}

func configureDramaExportTestService(t *testing.T, repo *repository.Repository, svc *service.Service, dataDir string) {
	t.Helper()
	settings, err := newStep14SettingsRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.SettingsSecrets, svc.OSSSettings, svc.AgentSearchSettings = settings.Secrets, settings.OSS, settings.Search
	svc.AnalyticsApplication, err = newStep14AnalyticsRuntime(repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	svc.AppearanceRuntime, svc.DrawingRuntime, err = newStep15AppearanceRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.PlaybackRuntime, svc.VideoProcessingRuntime, svc.MediaBillingRuntime, err = newStep15MediaRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	products := newProductSupportRuntime(repo, svc)
	svc.AnnouncementSupport, svc.FeedbackSupport, svc.ReferralSupport = products.Announcement, products.Feedback, products.Referral
	svc.StorageApplication, err = newStorageRuntime(repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	svc.ResourceService, err = newResourceRuntime(repo, svc, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.ProjectRuntime, err = newStep15ProjectRuntime(repo, svc)
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareStep14ModelDomain(repo, svc); err != nil {
		t.Fatal(err)
	}
}

func seedDramaJianyingProject(t *testing.T, db *gorm.DB) (string, string) {
	t.Helper()
	const userID = "user-jianying"
	const projectID = "project-jianying"
	const episodeID = "episode-jianying"
	if err := db.Create(&model.Project{ID: projectID, UserID: userID, Name: "斗破", Type: "drama", AspectRatio: "9:16"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaProduction{ProjectID: projectID, UserID: userID, SettingsJSON: `{"aspectRatio":"9:16"}`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaEpisode{ID: episodeID, ProjectID: projectID, Number: 2, Title: "退婚"}).Error; err != nil {
		t.Fatal(err)
	}
	return projectID, episodeID
}

func seedDramaJianyingVideo(t *testing.T, db *gorm.DB, dataDir string, episodeID string) {
	t.Helper()
	const userID = "user-jianying"
	videoData := []byte("fake-mp4")
	objectKey := "drama/video.mp4"
	path := filepath.Join(dataDir, "resources", filepath.FromSlash(objectKey))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, videoData, 0o644); err != nil {
		t.Fatal(err)
	}
	resource := &model.Resource{
		ID: "resource-video", UserID: userID, Kind: "video", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: objectKey, MimeType: "video/mp4",
		Size: int64(len(videoData)), Width: 1080, Height: 1920, DurationMs: 8000,
	}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	shots := []model.DramaShot{
		{ID: "shot-1", ProjectID: "project-jianying", EpisodeID: episodeID, Position: 0, SegmentIndex: 0, SegmentTitle: "初遇", Dialogue: "第一句", DurationMs: 2000},
		{ID: "shot-2", ProjectID: "project-jianying", EpisodeID: episodeID, Position: 1, SegmentIndex: 0, SegmentTitle: "初遇", Dialogue: "第二句", DurationMs: 4000},
		{ID: "shot-3", ProjectID: "project-jianying", EpisodeID: episodeID, Position: 2, SegmentIndex: 2, SegmentTitle: "未拍", Dialogue: "第三句", DurationMs: 3000},
	}
	if err := db.Create(&shots).Error; err != nil {
		t.Fatal(err)
	}
	segments := []model.DramaSegment{
		{ID: "segment-1", ProjectID: "project-jianying", EpisodeID: episodeID, SegmentIndex: 0, VideoStatus: model.DramaMediaReady, VideoResourceID: resource.ID},
		{ID: "segment-2", ProjectID: "project-jianying", EpisodeID: episodeID, SegmentIndex: 1, VideoStatus: model.DramaMediaReady, VideoResourceID: resource.ID},
		{ID: "segment-3", ProjectID: "project-jianying", EpisodeID: episodeID, SegmentIndex: 2},
	}
	if err := db.Create(&segments).Error; err != nil {
		t.Fatal(err)
	}
}

func dramaJianyingZipEntry(t *testing.T, data []byte, suffix string) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range reader.File {
		if !strings.HasSuffix(file.Name, suffix) {
			continue
		}
		body, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, readErr := io.ReadAll(body)
		closeErr := body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		return content
	}
	t.Fatalf("zip has no entry ending in %q", suffix)
	return nil
}

func TestDramaJianyingExportUsesDomainRulesAndSkipsMissingVideo(t *testing.T) {
	svc, db, dataDir := newDramaExportTestRuntime(t)
	projectID, episodeID := seedDramaJianyingProject(t, db)
	seedDramaJianyingVideo(t, db, dataDir, episodeID)

	archive, err := svc.PrepareDramaJianyingDraft("user-jianying", projectID, episodeID, drama.DramaJianyingDraftRequest{
		DraftRoot: t.TempDir(),
		Captions:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(archive.FileName, ".zip") {
		t.Fatalf("archive file name = %q", archive.FileName)
	}
	var bundled bytes.Buffer
	if err := svc.WriteDramaArchive(context.Background(), "user-jianying", archive, &bundled); err != nil {
		t.Fatal(err)
	}
	if video := dramaJianyingZipEntry(t, bundled.Bytes(), "/materials/01-初遇.mp4"); string(video) != "fake-mp4" {
		t.Fatalf("archived video = %q", video)
	}
	readme := string(dramaJianyingZipEntry(t, bundled.Bytes(), "/导入说明.txt"))
	if !strings.Contains(readme, "第 3 段：视频尚未生成") || strings.Contains(readme, "第 2 段：") {
		t.Fatalf("readme skip list changed:\n%s", readme)
	}
	srt := string(dramaJianyingZipEntry(t, bundled.Bytes(), "/台词字幕.srt"))
	for _, want := range []string{
		"00:00:00,000 --> 00:00:02,666",
		"00:00:02,666 --> 00:00:08,000",
	} {
		if !strings.Contains(srt, want) {
			t.Fatalf("caption boundary %q missing:\n%s", want, srt)
		}
	}
	content := dramaJianyingZipEntry(t, bundled.Bytes(), "/draft_content.json")
	var draft struct {
		Canvas struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"canvas_config"`
		Tracks []map[string]any `json:"tracks"`
	}
	if err := json.Unmarshal(content, &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Canvas.Width != 1080 || draft.Canvas.Height != 1920 || len(draft.Tracks) != 2 {
		t.Fatalf("draft format changed: %+v", draft)
	}
}

func TestDramaJianyingExportRejectsInvalidInputs(t *testing.T) {
	svc, db, _ := newDramaExportTestRuntime(t)
	projectID, episodeID := seedDramaJianyingProject(t, db)

	for _, test := range []struct {
		root string
		want string
	}{
		{"", "请填写剪映草稿目录"},
		{"relative/path", "剪映草稿目录必须是绝对路径"},
	} {
		_, err := svc.PrepareDramaJianyingDraft("user-jianying", projectID, episodeID, drama.DramaJianyingDraftRequest{DraftRoot: test.root})
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("root %q error = %v, want %q", test.root, err, test.want)
		}
	}

	resource := &model.Resource{
		ID: "resource-no-shots", UserID: "user-jianying", Kind: "video", Status: model.ResourceStatusReady,
		Provider: "local", MimeType: "video/mp4", Size: 1, DurationMs: 1000,
	}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaSegment{
		ID: "segment-no-shots", ProjectID: projectID, EpisodeID: episodeID, SegmentIndex: 0,
		VideoStatus: model.DramaMediaReady, VideoResourceID: resource.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	_, err := svc.PrepareDramaJianyingDraft("user-jianying", projectID, episodeID, drama.DramaJianyingDraftRequest{DraftRoot: t.TempDir()})
	if err == nil || err.Error() != "本集还没有可导出的剧情段视频，请先生成段视频" {
		t.Fatalf("segment without shots error = %v", err)
	}
}

func TestDramaJianyingExportRetainsOwnerChecks(t *testing.T) {
	runtime, db, dataDir := newDramaExportTestRuntime(t)
	projectID, episodeID := seedDramaJianyingProject(t, db)
	seedDramaJianyingVideo(t, db, dataDir, episodeID)
	request := drama.DramaJianyingDraftRequest{DraftRoot: t.TempDir()}
	if _, err := runtime.PrepareDramaJianyingDraft("other-owner", projectID, episodeID, request); err == nil {
		t.Fatal("another owner prepared the project archive")
	}
	archive, err := runtime.PrepareDramaJianyingDraft("user-jianying", projectID, episodeID, request)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := runtime.WriteDramaArchive(context.Background(), "other-owner", archive, &output); err == nil {
		t.Fatal("another owner read the archive media")
	}
	if bytes.Contains(output.Bytes(), []byte("fake-mp4")) {
		t.Fatal("foreign media leaked into the archive")
	}
}
