package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
)

func RegisterUserAssetRoutes(r *gin.RouterGroup, identity CurrentUserReader, port UserAssetPort, library UserAssetLibraryPort, runtime RuntimePolicyReader) {
	registerUserAssetBatchRoutes(r, identity, port)
	registerUserAssetListRoute(r, identity, port, library)
	registerUserAssetFolderRoutes(r, identity, library)
	registerUserAssetDetailRoutes(r, identity, port, runtime)
}

func registerUserAssetBatchRoutes(r *gin.RouterGroup, identity CurrentUserReader, port UserAssetPort) {
	r.POST("/assets/batch-delete", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
		var ids []string
		if err := c.ShouldBindJSON(&ids); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := port.PurgeUserAssets(user.ID, ids); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ids": ids})
	})
	r.POST("/assets/batch", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		var req struct {
			IDs []string `json:"ids"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		assets, err := port.UserAssetsByIDs(user.ID, req.IDs)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"assets": assets})
	})
}

func registerUserAssetListRoute(r *gin.RouterGroup, identity CurrentUserReader, port UserAssetPort, library UserAssetLibraryPort) {
	r.GET("/assets", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if _, paged := c.GetQuery("page"); paged || hasUserAssetPageFilters(c) {
			page, pageSize, pageErr := parsePaginationQuery(c, 40)
			if pageErr != nil {
				fail(c, http.StatusBadRequest, pageErr)
				return
			}
			var folderID *string
			if value, present := c.GetQuery("folderId"); present {
				folderID = &value
			}
			assets, pageErr := library.UserAssetsPage(user.ID, page, pageSize, assets.UserAssetPageFilter{
				Kind: c.Query("kind"), Category: c.Query("category"), FolderID: folderID,
				Uncategorized: c.Query("uncategorized") == "1", Status: c.Query("status"), Query: c.Query("q"),
			})
			if pageErr != nil {
				failService(c, pageErr)
				return
			}
			ok(c, assets)
			return
		}
		assets, err := port.UserAssetSummaries(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"assets": assets})
	})
}

func registerUserAssetFolderRoutes(r *gin.RouterGroup, identity CurrentUserReader, library UserAssetLibraryPort) {
	r.GET("/asset-folders", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		folders, err := library.AssetFolders(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"folders": folders})
	})
	r.POST("/asset-folders", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req assets.CreateAssetFolderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		folder, err := library.CreateAssetFolder(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"folder": folder})
	})
	r.PATCH("/asset-folders/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req assets.UpdateAssetFolderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		folder, err := library.UpdateAssetFolder(user.ID, c.Param("id"), req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"folder": folder})
	})
	r.DELETE("/asset-folders/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := library.DeleteAssetFolder(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
	r.PATCH("/assets/folder", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		var req assets.MoveUserAssetsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := library.MoveUserAssetsToFolder(user.ID, req); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"assetIds": req.AssetIDs, "folderId": req.FolderID})
	})
}

func registerUserAssetDetailRoutes(r *gin.RouterGroup, identity CurrentUserReader, port UserAssetPort, runtime RuntimePolicyReader) {
	r.GET("/user-data/snapshot", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		snapshot, err := port.UserDataSnapshot(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, snapshot)
	})
	r.GET("/assets/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		asset, err := port.UserAsset(user.ID, c.Param("id"))
		if err != nil {
			fail(c, http.StatusNotFound, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
	r.PUT("/assets/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		policy, available := loadRuntimePolicy(c, runtime)
		if !available || !enforceRateLimit(c, "assets-write:"+user.ID, policy.Request.AssetWritePerMinute, time.Minute) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 5<<20)
		var req struct {
			Asset json.RawMessage `json:"asset"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		var assetIdentity struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(req.Asset, &assetIdentity) != nil || assetIdentity.ID != c.Param("id") {
			fail(c, http.StatusBadRequest, kernel.BadAuthRequest("素材 ID 与请求路径不一致"))
			return
		}
		asset, err := port.UpsertUserAsset(user.ID, req.Asset)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"asset": asset})
	})
	r.DELETE("/assets/:id", func(c *gin.Context) {
		user, err := currentUser(c, identity)
		if err != nil {
			failService(c, err)
			return
		}
		if err := port.PurgeUserAsset(user.ID, c.Param("id")); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"id": c.Param("id")})
	})
}
