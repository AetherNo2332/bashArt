package main

import (
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

func newCanvasAPIPorts(repo *repository.Repository, dataDir string) handler.CanvasAPIPorts {
	return handler.CanvasAPIPorts{
		SkillCuration:     skills.New(repo, dataDir, nil),
		UserSubmapPresets: canvas.New(repo, nil),
	}
}
