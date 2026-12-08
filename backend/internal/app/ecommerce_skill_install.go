package app

import (
	"yingce/backend/internal/skills"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

// Ecommerce skill storage keys, limits and records are owned by
// ecommerceskills. The app keeps admin checks, GitHub discovery and the sync
// worker; package parsing and record persistence stay behind the installer.
const (
	ecommerceInstalledPrefix       = ecommerceskills.InstalledPrefix
	EcommerceSkillMaxBytes   int64 = ecommerceskills.MaxPackageBytes
)

type ecommerceInstalledSkill = ecommerceskills.InstalledSkill

func (s *Service) ecommerceSkillInstaller() (*ecommerceskills.Installer, error) {
	if s.repo == nil {
		return nil, errors.New("ecommerce skills: repository is unavailable")
	}
	return ecommerceskills.NewInstaller(s.repo, s.dataDir)
}

// ecommerceSkillInputError maps package validation errors to the app's 400
// contract without leaking the domain type to handlers.
func ecommerceSkillInputError(err error) error {
	var invalid *ecommerceskills.InvalidError
	if errors.As(err, &invalid) {
		return BadAuthRequest(invalid.Message)
	}
	return err
}

func (s *Service) ecommerceInstalledSkills() ([]ecommerceInstalledSkill, error) {
	installer, err := s.ecommerceSkillInstaller()
	if err != nil {
		return nil, err
	}
	return installer.Installed()
}

func (s *Service) saveEcommerceInstalledSkill(item ecommerceInstalledSkill) error {
	installer, err := s.ecommerceSkillInstaller()
	if err != nil {
		return err
	}
	return installer.Save(item)
}

func (s *Service) updateEcommerceInstalledSkill(id string, change func(*ecommerceInstalledSkill)) error {
	installer, err := s.ecommerceSkillInstaller()
	if err != nil {
		return err
	}
	return ecommerceSkillInputError(installer.Update(id, change))
}

func (s *Service) commitEcommerceInstallation(item ecommerceInstalledSkill) error {
	installer, err := s.ecommerceSkillInstaller()
	if err != nil {
		return err
	}
	return ecommerceSkillInputError(installer.Commit(item))
}

func (s *Service) installEcommerceReader(reader io.Reader, filename, subdir string) (ecommerceInstalledSkill, error) {
	item, err := ecommerceskills.ExtractReader(s.dataDir, reader, filename, subdir)
	return item, ecommerceSkillInputError(err)
}

func (s *Service) InstallEcommerceSkillUpload(actor *model.User, header *multipart.FileHeader) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if header.Size > EcommerceSkillMaxBytes {
		return BadAuthRequest("文件太大，电商 Skills 不能超过 1GB")
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext != ".zip" && ext != ".md" && ext != ".markdown" {
		return BadAuthRequest("请选择 ZIP 或 Markdown 技能文件")
	}
	f, err := header.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	item, err := s.installEcommerceReader(f, header.Filename, "")
	if err != nil {
		return err
	}
	item.InstalledBy = actor.ID
	item.SourcePath = header.Filename
	if err := s.commitEcommerceInstallation(item); err != nil {
		os.Remove(filepath.Join(s.dataDir, "ecommerce-skill-packages", item.PackageKey))
		return err
	}
	return nil
}

func (s *Service) fetchEcommerceGitHub(ctx context.Context, userID, url, ref, subdir string) (ecommerceInstalledSkill, error) {
	var empty ecommerceInstalledSkill
	discovery, err := skills.New(s.repo, s.dataDir, s.runWorkerLoop).DiscoverGitHubSkills(ctx, userID, skills.SkillGitHubDiscoverRequest{URL: url, Ref: ref, Subdir: subdir})
	if err != nil {
		return empty, err
	}
	if len(discovery.Skills) != 1 {
		return empty, BadAuthRequest("仓库包含多个 Skills，请指定技能子目录")
	}
	subdir = discovery.Skills[0].Subdir
	repo := strings.TrimPrefix(discovery.SourceURL, "https://github.com/")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://codeload.github.com/"+repo+"/zip/"+discovery.SourceCommit, nil)
	if err != nil {
		return empty, err
	}
	client := &http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return fmt.Errorf("不允许技能下载重定向")
	}}
	response, err := client.Do(request)
	if err != nil {
		return empty, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return empty, BadAuthRequest("GitHub 技能下载失败，请稍后重试")
	}
	if response.ContentLength > EcommerceSkillMaxBytes {
		return empty, BadAuthRequest("文件太大，GitHub 技能仓库 ZIP 不能超过 1GB")
	}
	item, err := s.installEcommerceReader(response.Body, "github.zip", subdir)
	if err != nil {
		return empty, err
	}
	item.SourceURL, item.SourceRef, item.SourceCommit, item.Subdir = discovery.SourceURL, discovery.SourceRef, discovery.SourceCommit, subdir
	item.InstalledBy, item.AutoUpdate = userID, true
	return item, nil
}

func (s *Service) InstallEcommerceSkillGitHub(ctx context.Context, actor *model.User, url, subdir string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	item, err := s.fetchEcommerceGitHub(ctx, actor.ID, url, "", subdir)
	if err != nil {
		return err
	}
	if err := s.commitEcommerceInstallation(item); err != nil {
		os.Remove(filepath.Join(s.dataDir, "ecommerce-skill-packages", item.PackageKey))
		return err
	}
	return nil
}

func (s *Service) RenameEcommerceSkill(actor *model.User, id, name string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	installer, err := s.ecommerceSkillInstaller()
	if err != nil {
		return err
	}
	return ecommerceSkillInputError(installer.Rename(id, name))
}

func (s *Service) startEcommerceSkillSyncWorker(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			items, err := s.ecommerceInstalledSkills()
			if err == nil {
				for _, item := range items {
					if ctx.Err() != nil {
						return
					}
					if !item.AutoUpdate || time.Since(item.LastCheckedAt) < 6*time.Hour {
						continue
					}
					discovery, err := skills.New(s.repo, s.dataDir, s.runWorkerLoop).DiscoverGitHubSkills(ctx, item.InstalledBy, skills.SkillGitHubDiscoverRequest{URL: item.SourceURL, Ref: item.SourceRef, Subdir: item.Subdir})
					var updated ecommerceInstalledSkill
					changed := err == nil && discovery.SourceCommit != item.SourceCommit
					if changed {
						updated, err = s.fetchEcommerceGitHub(ctx, item.InstalledBy, item.SourceURL, item.SourceRef, item.Subdir)
					}
					oldKey := ""
					saveErr := s.updateEcommerceInstalledSkill(item.ID, func(current *ecommerceInstalledSkill) {
						current.LastCheckedAt = time.Now().UTC()
						if err != nil {
							current.SyncError = err.Error()
							return
						}
						current.SyncError = ""
						if changed {
							oldKey = current.PackageKey
							updated.ID, updated.CustomName = current.ID, current.CustomName
							*current = updated
						}
					})
					if updated.PackageKey != "" {
						if saveErr != nil {
							os.Remove(filepath.Join(s.dataDir, "ecommerce-skill-packages", updated.PackageKey))
						} else if oldKey != "" {
							os.Remove(filepath.Join(s.dataDir, "ecommerce-skill-packages", oldKey))
						}
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}
