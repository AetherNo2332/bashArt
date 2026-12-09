package service

import "yingce/backend/internal/agentmemory/document"

// 长期记忆文件与技能推荐的 HTTP 入参/出参。
type AgentMemoryDocumentView = document.View
type AgentMemoryDocumentAdminView = document.AdminView
type AgentMemoryDocRevisionView = document.RevisionView
type AgentMemoryDocChange = document.Change
type AgentMemoryEntryInput = document.EntryInput
type AgentMemoryDocUpdateRequest = document.UpdateRequest
type AgentMemoryDocSettingsRequest = document.SettingsRequest
type AgentMemoryDocDecisionRequest = document.DecisionRequest
