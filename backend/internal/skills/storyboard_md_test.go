package skills

import (
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// 用户明确要求的 Markdown 分镜技能随内置技能目录发现并可冻结读取。
func TestStoryboardMdFrozenPackageReads(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "sb-md.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Skill{}, &model.SkillVersion{}, &model.SkillFile{}, &model.BuiltinSkillTombstone{}); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir(), nil)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	const id = "yingce-storyboard-md"
	var skill model.Skill
	if err := db.First(&skill, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	var version model.SkillVersion
	if err := db.First(&version, "id = ?", skill.CurrentVersionID).Error; err != nil {
		t.Fatal(err)
	}
	files := []string{"SKILL.md"}
	if skill.FileCount != len(files) {
		t.Fatalf("guide file count = %d, want %d", skill.FileCount, len(files))
	}
	for _, name := range files {
		page, err := svc.GlobalSkillPackageFileAtVersion(id, version.ID, version.ContentHash, name)
		if err != nil {
			t.Fatalf("frozen read %s: %v", name, err)
		}
		embedded, err := builtinSkillFiles.ReadFile("storyboard-md/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if page.Binary || page.Content != string(embedded) {
			t.Fatalf("frozen read changed skill file %s", name)
		}
	}
	for _, name := range files {
		raw, err := builtinSkillFiles.ReadFile("storyboard-md/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, keyword := range []string{"仅在用户明确要求", "Markdown 分镜文档", "不编造 rowId", "storyboard 工具", "continuityOut"} {
			if !strings.Contains(string(raw), keyword) {
				t.Fatalf("skill body missing keyword %s", keyword)
			}
		}
	}
}
