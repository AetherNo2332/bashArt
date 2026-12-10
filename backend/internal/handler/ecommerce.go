package handler

import (
	"github.com/gin-gonic/gin"
)

func RegisterEcommerceRoutes(r *gin.RouterGroup, ports EcommercePorts, runtime RuntimePolicyReader) {
	registerEcommerceSkillInstallRoutes(r, ports.Skills)
	registerEcommerceSkillCatalogRoutes(r, ports.Catalog)
	registerEcommerceTaskSettingRoutes(r, ports.Planning, runtime)
	registerEcommerceOrchestrationRoutes(r, ports.Orchestration)
	registerEcommerceCreativeRoutes(r, ports.Creative)
	registerEcommerceKnowledgeRoutes(r, ports.Knowledge)
	registerEcommerceSkillPromptRoutes(r, ports.Review)
	registerEcommerceProjectRoutes(r, ports.Projects)
	registerEcommerceRoundRoutes(r, ports.Rounds)
}
