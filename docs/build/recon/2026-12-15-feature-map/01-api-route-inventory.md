
# 老项目 API 路由清单（只读测绘用）

来源：`backend/internal/handler/openapi.yaml`（已有契约，路径 239 条）+ `backend/internal/handler/openapi-route-baseline.txt`（未纳入契约的存量路由，404 行）。本文件只是索引，语义以 openapi.yaml 与 handler 实现为准。

## A. openapi.yaml 中的路径（按二级前缀分组）

### /api/(root)

- /admin/agent-memory-documents
- /admin/channel-models
- /admin/email-logs
- /admin/feedbacks
- /admin/login-logs
- /admin/skills
- /admin/user-groups
- /agent/analyze
- /agent/capabilities
- /agent/conversations
- /agent/generate
- /agent/help-write
- /agent/memory
- /agent/quote
- /agent/recommend
- /agent/runs
- /agent/skill-defaults
- /agent/ui-settings
- /ark-portraits
- /ark-portraits/groups
- /ark-portraits/sessions
- /assets
- /assets/{id}
- /assets/batch-delete
- /auth/login
- /auth/notification-settings
- /auth/profile
- /auth/session
- /canvas-projects/{id}
- /canvas/{projectId}
- /canvas/placeholder
- /canvas/save
- /ecommerce/agent-setting
- /ecommerce/creative-directions
- /ecommerce/download
- /ecommerce/projects
- /feedbacks
- /feedbacks/attachments
- /feedbacks/my
- /model-catalog
- /model-catalog/quote
- /openapi.yaml
- /payments/settings
- /pose-library/poses
- /pose-library/use
- /projects
- /public/welcome
- /referral
- /referral/commissions
- /referral/invitees
- /resources
- /resources/access
- /shortplays
- /shortplays/{id}
- /skills
- /skills/install
- /skills/library-categories
- /skills/presets
- /skills/recommendations
- /task-media/{outputId}
- /task/{taskId}
- /tasks
- /tools
- /tools/{id}
- /user-submap-presets
- /user-submap-presets/{id}
- /workbench/tasks
- /workbench/tools

### /api/{id}

- /canvas-projects/{id}/edit-lease
- /canvas-projects/{id}/events
- /canvas-projects/{id}/history
- /canvas-projects/{id}/history/{snapshotId}
- /canvas-projects/{id}/history/{snapshotId}/restore
- /canvas-projects/{id}/operations
- /canvas-projects/{id}/realtime
- /canvas-projects/{id}/storyboard/split
- /canvas-projects/{id}/sync-status
- /dramas/{id}/asset-package
- /dramas/{id}/canvas
- /dramas/{id}/canvas-assets
- /dramas/{id}/cast/{castId}/looks
- /dramas/{id}/cast/{castId}/voice
- /dramas/{id}/chapters
- /dramas/{id}/chapters/produce
- /dramas/{id}/draft
- /dramas/{id}/episodes/{episodeId}
- /dramas/{id}/episodes/{episodeId}/jianying-draft
- /dramas/{id}/episodes/{episodeId}/segments/{index}/video
- /dramas/{id}/looks/{lookId}
- /dramas/{id}/takes
- /models/{id}/quote
- /projects/{id}/assets/{assetId}/image
- /resources/{id}/file
- /shortplays/{id}/assets
- /shortplays/{id}/assets/audio
- /shortplays/{id}/assets/images
- /shortplays/{id}/episodes/{episodeId}/canvas
- /shortplays/{id}/extract
- /shortplays/{id}/settings
- /skills/{id}/agent-mode
- /skills/{id}/files
- /skills/{id}/library-category
- /tasks/{id}/media-sync
- /tasks/{id}/media-sync/{scope}/{scopeId}
- /tasks/{id}/media-sync/{scope}/{scopeId}/backfill
- /tasks/{id}/media/{outputId}/key
- /tasks/{id}/media/{outputId}/mirror
- /tasks/{id}/recover-media
- /tasks/{id}/text-events
- /tools/{id}/favorite

### /api/{taskId}

- /task/{taskId}/cancel

### /api/agent

- /admin/agent/skill-defaults
- /admin/agent/workers
- /admin/agent/workers/{id}

### /api/appearance

- /public/appearance/avatar/{id}/{file}
- /public/appearance/live2d/{id}/{file}

### /api/ark-portraits

- /admin/ark-portraits/assets/{id}
- /admin/ark-portraits/groups
- /admin/ark-portraits/groups/{id}
- /admin/ark-portraits/groups/{id}/assets
- /admin/ark-portraits/reviews
- /admin/ark-portraits/reviews/approve
- /admin/ark-portraits/reviews/reject
- /admin/ark-portraits/sessions

### /api/assets

- /ark-portraits/assets/{id}
- /ark-portraits/assets/{id}/file
- /ark-portraits/assets/{id}/library
- /ark-portraits/assets/{id}/refresh

### /api/by-canvas

- /shortplays/by-canvas/{canvasId}

### /api/callback

- /ark-portraits/callback/{state}

### /api/canvas-cli

- /agent/canvas-cli/execute

### /api/channel-models

- /admin/channel-models/batch-protocol
- /admin/channel-models/batch-reprice
- /admin/channel-models/health

### /api/channels

- /admin/channels/{id}/duplicate
- /admin/channels/{id}/models/{modelId}/enabled
- /admin/channels/{id}/models/batch-protocol
- /admin/channels/{id}/models/batch-reprice

### /api/conversations

- /agent/conversations/{id}
- /agent/conversations/{id}/messages
- /agent/conversations/{id}/queue
- /agent/conversations/{id}/queue/{messageId}
- /agent/conversations/{id}/runs

### /api/creative-directions

- /ecommerce/creative-directions/{id}/select

### /api/director-previews

- /agent/director-previews/pending

### /api/ecommerce

- /admin/ecommerce/categories
- /admin/ecommerce/skills
- /admin/ecommerce/skills/{id}
- /admin/ecommerce/skills/{id}/name
- /admin/ecommerce/skills/install
- /admin/ecommerce/skills/install/github

### /api/feedbacks

- /admin/feedbacks/{id}
- /admin/feedbacks/{id}/archive
- /admin/feedbacks/{id}/unarchive

### /api/generate

- /agent/generate/stream

### /api/groups

- /ark-portraits/groups/{id}
- /ark-portraits/groups/{id}/assets

### /api/inspirations

- /public/inspirations/feed

### /api/install

- /skills/install/preview

### /api/items

- /pose-library/items/{id}/image
- /pose-library/items/{id}/thumb

### /api/knowledge

- /ecommerce/knowledge/entries
- /ecommerce/knowledge/entries/{id}/review
- /ecommerce/knowledge/orchestration
- /ecommerce/knowledge/sources/{id}
- /ecommerce/knowledge/stats
- /ecommerce/knowledge/sync

### /api/library-categories

- /skills/library-categories/{id}

### /api/login-logs

- /admin/login-logs/{id}

### /api/memory

- /agent/memory/revisions
- /agent/memory/revisions/{revisionId}/decide
- /agent/memory/revisions/{revisionId}/undo
- /agent/memory/settings

### /api/oidc

- /auth/oidc/callback
- /auth/oidc/start

### /api/payments

- /admin/payments/settings

### /api/pose-library

- /admin/pose-library/bulk
- /admin/pose-library/import
- /admin/pose-library/items
- /admin/pose-library/items/{id}
- /admin/pose-library/sync

### /api/profile

- /auth/profile/avatar
- /auth/profile/avatar/{userId}
- /auth/profile/avatar/default
- /auth/profile/email
- /auth/profile/email-code
- /auth/profile/linuxdo/start
- /auth/profile/password

### /api/projects

- /agent/projects/{projectId}/task
- /ecommerce/projects/{id}
- /ecommerce/projects/{id}/rounds
- /ecommerce/projects/{id}/rounds-convert
- /ecommerce/projects/{id}/rounds/{roundId}/images/{imageId}
- /ecommerce/projects/{id}/tasks

### /api/recommendations

- /skills/recommendations/{industryId}/install

### /api/referral

- /admin/referral/commissions

### /api/runs

- /agent/runs/{id}
- /agent/runs/{id}/approvals/{approvalId}/decision
- /agent/runs/{id}/cancel
- /agent/runs/{id}/director-preview
- /agent/runs/{id}/events
- /agent/runs/{id}/interjections
- /agent/runs/{id}/messages
- /agent/runs/{id}/permission

### /api/sessions

- /ark-portraits/sessions/{id}
- /ark-portraits/sessions/{id}/cancel
- /ark-portraits/sessions/{id}/check

### /api/settings

- /admin/settings/agent-scheduler
- /admin/settings/agent-scheduler/status
- /admin/settings/agent-web-search
- /admin/settings/appearance/avatar-bundles
- /admin/settings/appearance/avatar/{id}/{file}
- /admin/settings/appearance/live2d
- /admin/settings/appearance/live2d/{id}/{file}
- /admin/settings/email/test
- /admin/settings/inspiration-feed
- /admin/settings/inspiration-feed/sync
- /admin/settings/referral
- /agent/settings/shared-preferences

### /api/skills

- /admin/skills/{id}
- /admin/skills/{id}/file
- /admin/skills/{id}/file/raw
- /admin/skills/{id}/files
- /admin/skills/{id}/status
- /agent/skills/usage
- /ecommerce/skills/prompt

### /api/user-groups

- /admin/user-groups/{id}

### /api/v1

- /platform/v1/billing/aggregate
- /platform/v1/billing/balance
- /platform/v1/events
- /platform/v1/generations
- /platform/v1/models
- /platform/v1/quotes
- /platform/v1/tasks/{id}
- /platform/v1/tasks/{id}/cancel
- /platform/v1/tasks/{id}/recover-media
- /platform/v1/tasks/{id}/retry

### /api/workbench

- /admin/workbench/tools

### /api/workspaces

- /agent/workspaces/{canvasId}

## B. baseline 存量路由（契约未覆盖，按 method 排列）

- CONNECT /api/ai/custom
- CONNECT /api/ai/system/{channelId}/{path}
- DELETE /api/admin/announcement-images/{id}
- DELETE /api/admin/banner-announcements/{id}
- DELETE /api/admin/channels/{id}
- DELETE /api/admin/channels/{id}/models/{modelId}
- DELETE /api/admin/logical-models/{id}
- DELETE /api/admin/model-pricings/{id}
- DELETE /api/admin/prompt-templates/{id}
- DELETE /api/admin/settings/appearance
- DELETE /api/admin/settings/runtime-policy
- DELETE /api/admin/sms/channels/{id}
- DELETE /api/admin/users/{id}
- DELETE /api/ai/custom
- DELETE /api/ai/system/{channelId}/{path}
- DELETE /api/asset-folders/{id}
- DELETE /api/canvas-projects/{id}/share
- DELETE /api/characters/{assetId}/voice
- DELETE /api/dramas/{id}
- DELETE /api/dramas/{id}/shots/{shotId}
- DELETE /api/plugins/{id}
- DELETE /api/projects/{id}
- DELETE /api/projects/{id}/asset-folders/{folderId}
- DELETE /api/projects/{id}/assets/{assetId}
- DELETE /api/projects/{id}/canvas-links/{canvasId}/units/{unitId}
- DELETE /api/projects/{id}/canvases/{canvasId}
- DELETE /api/projects/{id}/characters/{assetId}/voice
- DELETE /api/projects/{id}/shots/{shotId}
- DELETE /api/projects/{id}/shots/{shotId}/assets/{referenceId}
- DELETE /api/projects/{id}/units/{unitId}
- DELETE /api/settings/prompt-templates/{operation}
- DELETE /api/skills/{id}
- DELETE /api/skills/{id}/add
- DELETE /api/skills/{id}/like
- DELETE /api/style-profiles/{id}
- GET /api/admin/analytics/export.csv
- GET /api/admin/analytics/models
- GET /api/admin/analytics/overview
- GET /api/admin/analytics/users
- GET /api/admin/announcements
- GET /api/admin/api-logs
- GET /api/admin/api-logs-export.csv
- GET /api/admin/api-logs/{id}
- GET /api/admin/api-logs/{id}/media
- GET /api/admin/banner-announcements
- GET /api/admin/billing-orders
- GET /api/admin/channels
- GET /api/admin/channels/order
- GET /api/admin/channels/{id}/models
- GET /api/admin/channels/{id}/models/order
- GET /api/admin/logical-models
- GET /api/admin/model-pricings
- GET /api/admin/payments/orders
- GET /api/admin/payments/orders/export.csv
- GET /api/admin/payments/products
- GET /api/admin/payments/providers
- GET /api/admin/payments/reconciliations
- GET /api/admin/payments/reconciliations/export.csv
- GET /api/admin/payments/reconciliations/{id}/items
- GET /api/admin/payments/reconciliations/{id}/items/export.csv
- GET /api/admin/plugins
- GET /api/admin/prompt-templates
- GET /api/admin/provider-catalog
- GET /api/admin/redeem-batches
- GET /api/admin/redeem-batches/{id}/codes
- GET /api/admin/references
- GET /api/admin/resources
- GET /api/admin/resources/{id}/file
- GET /api/admin/settings/appearance
- GET /api/admin/settings/appearance/updates/{id}
- GET /api/admin/settings/ark-private-assets
- GET /api/admin/settings/auth-policy
- GET /api/admin/settings/billing-auto-refund
- GET /api/admin/settings/credits
- GET /api/admin/settings/drawing-engine
- GET /api/admin/settings/email
- GET /api/admin/settings/features
- GET /api/admin/settings/libtv
- GET /api/admin/settings/linuxdo
- GET /api/admin/settings/oss
- GET /api/admin/settings/registration
- GET /api/admin/settings/response-interception
- GET /api/admin/settings/runtime-policy
- GET /api/admin/settings/runtime-policy/self-use
- GET /api/admin/skill-curation
- GET /api/admin/sms/channels
- GET /api/admin/sms/records
- GET /api/admin/storage/stats
- GET /api/admin/system-performance
- GET /api/admin/system-update
- GET /api/admin/text-replay-stats
- GET /api/admin/users
- GET /api/admin/users/{id}/audit-events
- GET /api/admin/users/{id}/detail
- GET /api/admin/users/{id}/ledger
- GET /api/admin/users/{id}/storage
- GET /api/admin/users/{id}/tasks
- GET /api/ai/custom
- GET /api/ai/system/{channelId}/{path}
- GET /api/announcements
- GET /api/announcements/{id}/image
- GET /api/asset-folders
- GET /api/assets/{id}
- GET /api/auth/linuxdo/callback
- GET /api/auth/linuxdo/start
- GET /api/auth/settings
- GET /api/banner-announcements
- GET /api/canvas-projects
- GET /api/canvas-projects/{id}/share
- GET /api/channels/system
- GET /api/characters
- GET /api/characters/{assetId}
- GET /api/creation-runs
- GET /api/creation-runs/{id}
- GET /api/creation-runs/{id}/canvas-snapshot
- GET /api/dramas
- GET /api/dramas/asset-schemes
- GET /api/dramas/models
- GET /api/dramas/{id}
- GET /api/dramas/{id}/cast
- GET /api/dramas/{id}/cast/{castId}/impact
- GET /api/dramas/{id}/chapters/{chapterId}
- GET /api/dramas/{id}/episodes/{episodeId}
- GET /api/dramas/{id}/jobs
- GET /api/dramas/{id}/jobs/{jobId}
- GET /api/features
- GET /api/models
- GET /api/payments/notify/{providerId}/{configId}
- GET /api/payments/orders/{id}
- GET /api/payments/orders/{id}/checkout
- GET /api/payments/products
- GET /api/payments/providers
- GET /api/payments/return/{providerId}
- GET /api/plugins
- GET /api/plugins/catalog
- GET /api/plugins/eagle/items
- GET /api/plugins/eagle/items/{itemId}/file
- GET /api/plugins/eagle/items/{itemId}/thumbnail
- GET /api/plugins/eagle/library
- GET /api/plugins/status
- GET /api/plugins/{id}/package
- GET /api/projects/{id}
- GET /api/projects/{id}/asset-candidates
- GET /api/projects/{id}/asset-folders
- GET /api/projects/{id}/assets
- GET /api/projects/{id}/canvases
- GET /api/projects/{id}/characters/{assetId}
- GET /api/projects/{id}/core
- GET /api/projects/{id}/overview
- GET /api/projects/{id}/units
- GET /api/projects/{id}/units/{unitId}
- GET /api/projects/{id}/units/{unitId}/workspace
- GET /api/public/appearance
- GET /api/public/appearance/assets/{slot}
- GET /api/public/appearance/updates/{id}
- GET /api/public/canvas-shares/{token}
- GET /api/public/canvas-shares/{token}/resources/{resourceId}/file
- GET /api/public/resources/{id}/file
- GET /api/public/resources/{id}/file/{filename}
- GET /api/resources/storage-grants
- GET /api/resources/storage-usage
- GET /api/resources/{id}
- GET /api/settings/oss
- GET /api/settings/prompt-templates
- GET /api/skills/added
- GET /api/skills/curation
- GET /api/skills/{id}
- GET /api/skills/{id}/bundle
- GET /api/skills/{id}/file
- GET /api/skills/{id}/file/raw
- GET /api/skills/{id}/files
- GET /api/skills/{id}/search
- GET /api/style-profiles
- GET /api/tasks
- GET /api/tasks/{id}
- GET /api/tasks/{id}/logs
- GET /api/tasks/{id}/text-deltas
- GET /api/user-data/snapshot
- GET /api/voice-profiles
- GET /api/wallet
- HEAD /api/ai/custom
- HEAD /api/ai/system/{channelId}/{path}
- HEAD /api/public/resources/{id}/file
- HEAD /api/public/resources/{id}/file/{filename}
- OPTIONS /api/ai/custom
- OPTIONS /api/ai/system/{channelId}/{path}
- PATCH /api/admin/announcements/{id}
- PATCH /api/admin/channels/{id}
- PATCH /api/admin/channels/{id}/models/{modelId}
- PATCH /api/admin/channels/{id}/models/{modelId}/sort
- PATCH /api/admin/logical-models/{id}
- PATCH /api/admin/model-pricings/{id}
- PATCH /api/admin/prompt-templates/{id}
- PATCH /api/admin/settings/appearance
- PATCH /api/admin/settings/ark-private-assets
- PATCH /api/admin/settings/billing-auto-refund
- PATCH /api/admin/settings/credits
- PATCH /api/admin/settings/drawing-engine
- PATCH /api/admin/settings/email
- PATCH /api/admin/settings/features
- PATCH /api/admin/settings/libtv
- PATCH /api/admin/settings/linuxdo
- PATCH /api/admin/settings/oss
- PATCH /api/admin/settings/registration
- PATCH /api/admin/settings/response-interception
- PATCH /api/admin/users/{id}
- PATCH /api/admin/workbench/tools/{id}
- PATCH /api/admin/workbench/tools/{id}/presets/{presetId}
- PATCH /api/ai/custom
- PATCH /api/ai/system/{channelId}/{path}
- PATCH /api/asset-folders/{id}
- PATCH /api/assets/folder
- PATCH /api/characters/{assetId}
- PATCH /api/creation-runs/{id}
- PATCH /api/dramas/{id}/cast/{castId}
- PATCH /api/dramas/{id}/chapters/{chapterId}
- PATCH /api/dramas/{id}/episodes/{episodeId}
- PATCH /api/dramas/{id}/episodes/{episodeId}/segments/{index}
- PATCH /api/dramas/{id}/settings
- PATCH /api/dramas/{id}/shots/{shotId}
- PATCH /api/projects/{id}
- PATCH /api/projects/{id}/asset-folders/{folderId}
- PATCH /api/projects/{id}/assets/{assetId}
- PATCH /api/projects/{id}/characters/{assetId}
- PATCH /api/projects/{id}/units/reorder
- PATCH /api/projects/{id}/units/{unitId}
- PATCH /api/projects/{id}/workflow-steps/{stepId}
- PATCH /api/settings/oss
- PATCH /api/settings/prompt-templates/{operation}
- PATCH /api/style-profiles/{id}
- PATCH /api/style-profiles/{id}/favorite
- POST /api/admin/announcement-images
- POST /api/admin/announcements
- POST /api/admin/announcements/{id}/close
- POST /api/admin/api-logs/recover-batch
- POST /api/admin/api-logs/{id}/query-task
- POST /api/admin/api-logs/{id}/recover-media
- POST /api/admin/api-logs/{id}/recover-url
- POST /api/admin/banner-announcements
- POST /api/admin/billing-orders/batch-resolve
- POST /api/admin/billing-orders/{id}/resolve
- POST /api/admin/channels
- POST /api/admin/channels/export
- POST /api/admin/channels/import
- POST /api/admin/channels/{id}/models
- POST /api/admin/channels/{id}/models/batch-delete
- POST /api/admin/channels/{id}/models/fetch
- POST /api/admin/channels/{id}/models/import
- POST /api/admin/channels/{id}/models/test
- POST /api/admin/logical-models
- POST /api/admin/logical-models/{id}/simulate
- POST /api/admin/model-pricings
- POST /api/admin/payments/orders/{id}/close
- POST /api/admin/payments/orders/{id}/query
- POST /api/admin/payments/products
- POST /api/admin/payments/reconciliations
- POST /api/admin/prompt-templates
- POST /api/admin/provider-catalog/refresh
- POST /api/admin/provider-catalog/{id}/install
- POST /api/admin/provider-catalog/{id}/verify
- POST /api/admin/redeem-batches
- POST /api/admin/redeem-batches/{id}/codes/{codeId}/disable
- POST /api/admin/redeem-batches/{id}/disable
- POST /api/admin/resources/delete
- POST /api/admin/settings/appearance/assets/{slot}
- POST /api/admin/settings/libtv/test
- POST /api/admin/settings/oss/test
- POST /api/admin/sms/channels
- POST /api/admin/sms/channels/{id}/test
- POST /api/admin/storage-grants/{id}/revoke
- POST /api/admin/system-performance/cache/clear
- POST /api/admin/system-update/check
- POST /api/admin/system-update/rollback
- POST /api/admin/system-update/start
- POST /api/admin/users
- POST /api/admin/users/bulk-disable
- POST /api/admin/users/{id}/credits/adjust
- POST /api/admin/users/{id}/storage-grants
- POST /api/admin/workbench/tools
- POST /api/admin/workbench/tools/{id}/presets
- POST /api/admin/workbench/tools/{id}/presets/{presetId}/publish
- POST /api/admin/workbench/tools/{id}/presets/{presetId}/unpublish
- POST /api/admin/workbench/tools/{id}/publish
- POST /api/admin/workbench/tools/{id}/unpublish
- POST /api/ai/custom
- POST /api/ai/models
- POST /api/ai/system/{channelId}/{path}
- POST /api/announcements/read
- POST /api/asset-folders
- POST /api/assets/batch
- POST /api/auth/email-code
- POST /api/auth/logout
- POST /api/auth/password-reset
- POST /api/auth/password-reset-code
- POST /api/auth/register
- POST /api/auth/verification
- POST /api/auth/verification/bind
- POST /api/auth/verification/login
- POST /api/canvas-projects/{id}/import/libtv
- POST /api/canvas-projects/{id}/import/tapnow
- POST /api/canvas-projects/{id}/share
- POST /api/characters
- POST /api/creation-runs
- POST /api/creation-runs/{id}/canvas
- POST /api/creation-runs/{id}/canvas-commit
- POST /api/creation-runs/{id}/claim
- POST /api/creation-runs/{id}/execute
- POST /api/creation-runs/{id}/heartbeat
- POST /api/creation-runs/{id}/proposal-approve
- POST /api/creation-runs/{id}/proposal-invalidate
- POST /api/creation-runs/{id}/release
- POST /api/creation-runs/{id}/submissions/approve
- POST /api/creation-runs/{id}/submissions/prepare
- POST /api/creation-runs/{id}/submissions/refresh
- POST /api/diagnostics/export
- POST /api/diagnostics/preview
- POST /api/dramas
- POST /api/dramas/estimate
- POST /api/dramas/{id}/cast/regenerate-all
- POST /api/dramas/{id}/cast/{castId}/regenerate
- POST /api/dramas/{id}/episodes
- POST /api/dramas/{id}/episodes/{episodeId}/approve
- POST /api/dramas/{id}/episodes/{episodeId}/rescript
- POST /api/dramas/{id}/episodes/{episodeId}/segments/generate
- POST /api/dramas/{id}/episodes/{episodeId}/segments/prompts
- POST /api/dramas/{id}/episodes/{episodeId}/segments/{index}/reprocess
- POST /api/dramas/{id}/media/release
- POST /api/dramas/{id}/pause
- POST /api/dramas/{id}/retry-failed
- POST /api/dramas/{id}/shots/{shotId}/insert
- POST /api/dramas/{id}/start
- POST /api/model-catalog/available
- POST /api/models/available
- POST /api/payments/notify/{providerId}/{configId}
- POST /api/payments/orders
- POST /api/payments/orders/{id}/checkout/refresh
- POST /api/payments/orders/{id}/close
- POST /api/payments/orders/{id}/query
- POST /api/plugins
- POST /api/plugins/eagle/folders
- POST /api/plugins/eagle/items
- POST /api/plugins/{id}/disable
- POST /api/plugins/{id}/enable
- POST /api/projects/{id}/asset-candidates
- POST /api/projects/{id}/asset-candidates/{candidateId}/confirm
- POST /api/projects/{id}/asset-folders
- POST /api/projects/{id}/assets
- POST /api/projects/{id}/assets/{assetId}/versions
- POST /api/projects/{id}/canvas-links
- POST /api/projects/{id}/characters
- POST /api/projects/{id}/shots
- POST /api/projects/{id}/shots/{shotId}/assets
- POST /api/projects/{id}/shots/{shotId}/revisions
- POST /api/projects/{id}/units
- POST /api/projects/{id}/units/import
- POST /api/projects/{id}/workflow-steps/{stepId}/task-output
- POST /api/projects/{id}/workflows
- POST /api/resources/import
- POST /api/resources/uploads
- POST /api/resources/uploads/{id}/complete
- POST /api/resources/{id}/ark-private-asset
- POST /api/runninghub/app-info
- POST /api/runninghub/workflow-info
- POST /api/settings/oss/test
- POST /api/skills
- POST /api/skills/install/github
- POST /api/skills/{id}/add
- POST /api/skills/{id}/like
- POST /api/skills/{id}/sync
- POST /api/style-profiles
- POST /api/style-profiles/{id}/use
- POST /api/tasks/{id}/cancel
- POST /api/tasks/{id}/query-provider
- POST /api/tasks/{id}/retry
- POST /api/tasks/{id}/text-deltas
- POST /api/tasks/{id}/text-replay-complete
- POST /api/timeline/renders
- POST /api/timeline/transcriptions
- POST /api/wallet/checkin
- POST /api/wallet/redeem
- PUT /api/admin/banner-announcements/{id}
- PUT /api/admin/channels/order
- PUT /api/admin/channels/{id}/models/order
- PUT /api/admin/payments/products/{id}
- PUT /api/admin/payments/providers/{id}/config
- PUT /api/admin/plugins/{id}/availability
- PUT /api/admin/settings/auth-policy
- PUT /api/admin/settings/runtime-policy
- PUT /api/admin/skill-curation
- PUT /api/admin/sms/channels/{id}
- PUT /api/ai/custom
- PUT /api/ai/system/{channelId}/{path}
- PUT /api/assets/{id}
- PUT /api/characters/{assetId}/representations
- PUT /api/characters/{assetId}/voice
- PUT /api/dramas/{id}/cast/{castId}/image
- PUT /api/plugins/{id}/activation
- PUT /api/projects/{id}/characters/{assetId}/representations
- PUT /api/projects/{id}/characters/{assetId}/voice
- PUT /api/projects/{id}/units/{unitId}/shots
- PUT /api/resources/uploads/{id}/chunks/{index}
- PUT /api/skills/{id}
- TRACE /api/ai/custom
- TRACE /api/ai/system/{channelId}/{path}

