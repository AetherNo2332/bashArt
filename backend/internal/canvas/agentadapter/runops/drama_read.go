package runops

import (
	"encoding/json"
	"errors"
	"strconv"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentskill "yingce/backend/internal/agent/skill"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
)

var ErrUnavailable = errors.New("canvas agent operation dependency unavailable")

const DramaReadMaxRunes = agentskill.ReadMaxRunes

type Scope struct{ Type, ID string }

// DramaEpisodeReader reauthorizes the production on every call and returns the
// original episode+shots JSON projection. No chapter/job expansion is allowed.
type DramaEpisodeReader interface {
	ReadEpisode(userID, projectID, episodeID string) (EpisodeDocument, error)
}
type EpisodeDocument struct {
	EpisodeID string
	Body      json.RawMessage
}

type DramaReadArgs struct {
	EpisodeID string `json:"episodeId"`
	Offset    *int   `json:"offset"`
	Limit     *int   `json:"limit"`
}

// DramaReadResult 是短剧分集读取的回执合同：分页游标可续读，
// adopted 恒为 false，因为读取不会采用任何提议。
type DramaReadResult struct {
	ProjectID   string `json:"projectId"`
	EpisodeID   string `json:"episodeId"`
	Content     string `json:"content"`
	ContentType string `json:"contentType"`
	Visibility  string `json:"visibility"`
	Offset      int    `json:"offset"`
	NextOffset  int    `json:"nextOffset"`
	TotalRunes  int    `json:"totalRunes"`
	HasMore     bool   `json:"hasMore"`
	Adopted     bool   `json:"adopted"`
}

func DramaReadRange(offset, limit *int) (int, int, error) {
	start, size := 0, DramaReadMaxRunes
	if offset != nil {
		start = *offset
	}
	if limit != nil {
		size = *limit
	}
	if start < 0 || size < 1 || size > DramaReadMaxRunes {
		return 0, 0, canvasruntime.NewArgumentError(kernel.BadAuthRequest(
			"短剧分集读取分页无效：offset 必须是非负整数，limit 必须在 1 到 " + strconv.Itoa(DramaReadMaxRunes) + " 之间"))
	}
	return start, size, nil
}

func ReadDramaEpisode(reader DramaEpisodeReader, userID string, scope Scope, arguments string) (DramaReadResult, error) {
	var args DramaReadArgs
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return DramaReadResult{}, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	return ReadDramaEpisodePage(reader, userID, scope, args)
}
func ReadDramaEpisodePage(reader DramaEpisodeReader, userID string, scope Scope, args DramaReadArgs) (DramaReadResult, error) {
	var empty DramaReadResult
	if scope.Type != "drama" {
		return empty, kernel.Forbidden("短剧分集读取只适用于短剧项目运行")
	}
	if err := agentruntime.ValidateIdentifier(args.EpisodeID, "短剧集 ID", 36); err != nil {
		return empty, canvasruntime.NewArgumentError(err)
	}
	offset, limit, err := DramaReadRange(args.Offset, args.Limit)
	if err != nil {
		return empty, err
	}
	if missing(reader) {
		return empty, ErrUnavailable
	}
	doc, err := reader.ReadEpisode(userID, scope.ID, args.EpisodeID)
	if err != nil {
		return empty, err
	}
	if doc.EpisodeID == "" || !json.Valid(doc.Body) {
		return empty, ErrUnavailable
	}
	runes := []rune(string(doc.Body))
	offset = min(offset, len(runes))
	end := min(offset+limit, len(runes))
	return DramaReadResult{ProjectID: scope.ID, EpisodeID: doc.EpisodeID, Content: string(runes[offset:end]), ContentType: "text/plain", Visibility: "authorized", Offset: offset, NextOffset: end, TotalRunes: len(runes), HasMore: end < len(runes), Adopted: false}, nil
}
