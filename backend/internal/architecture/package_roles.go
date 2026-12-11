package architecture

// Semantic package roles. handler/service/app/repository/model/database keep
// their transport and persistence meaning; the former shared "domain" bucket
// splits into capability, business_domain, agent and foundation so capability
// packages cannot drift back into product domains, the Agent root, or
// persistence. All four replacement roles keep the pre-split dependency
// treatment in layerViolation; O3 only adds the narrower cross-role rules.
const (
	roleHandler        = "handler"
	roleService        = "service"
	roleApp            = "app"
	roleRepository     = "repository"
	roleModel          = "model"
	roleDatabase       = "database"
	roleCapability     = "capability"
	roleBusinessDomain = "business_domain"
	roleAgent          = "agent"
	roleFoundation     = "foundation"
)

// legacyDomainRole is the treatment for top-level packages that are not
// classified yet. packageClassificationFindings reports them separately and
// they cannot be baselined, so the fallback only keeps the old conservative
// layer checks while the new package is being classified.
const legacyDomainRole = "domain"

// packageRoles classifies every internal top-level package. New packages
// require an explicit role before their imports are accepted. Subpackages
// inherit the top-level role.
var packageRoles = map[string]string{
	"handler": roleHandler, "service": roleService, "app": roleApp,
	"repository": roleRepository, "model": roleModel, "database": roleDatabase,

	// foundation: shared infrastructure, error, protocol and build contracts.
	"apierr": roleFoundation, "architecture": roleFoundation, "buildinfo": roleFoundation,
	"config": roleFoundation, "correlation": roleFoundation, "kernel": roleFoundation,
	"logging": roleFoundation, "observability": roleFoundation, "outbound": roleFoundation,
	"protocol": roleFoundation, "redact": roleFoundation, "retrypolicy": roleFoundation,
	"storage": roleFoundation,

	// capability: platform-wide abilities without a single product line.
	"announcement": roleCapability, "feedback": roleCapability, "referral": roleCapability,
	"access": roleCapability, "analytics": roleCapability, "appearance": roleCapability,
	"ark": roleCapability, "assets": roleCapability, "audit": roleCapability,
	"auth": roleCapability, "authz": roleCapability, "billing": roleCapability,
	"channeladmin": roleCapability, "durablejob": roleCapability, "emailidentity": roleCapability,
	"emailtpl": roleCapability, "eventbus": roleCapability, "eventsync": roleCapability, "generation": roleCapability, "hostupdate": roleCapability,
	"identity": roleCapability, "inspirations": roleCapability, "jianying": roleCapability,
	"logicalmodel": roleCapability, "payment": roleCapability, "policysettings": roleCapability,
	"poselibrary": roleCapability, "production": roleCapability, "prompts": roleCapability,
	"provider": roleCapability, "providercatalog": roleCapability, "skills": roleCapability,
	"sms": roleCapability, "systeminfo": roleCapability, "task": roleCapability,
	"taskadapters": roleCapability, "taskcenter": roleCapability, "timeline": roleCapability,
	"tools": roleCapability, "transcode": roleCapability, "updaterclient": roleCapability,
	"workbench": roleCapability, "plugincenter": roleCapability,

	// business_domain: vertical product domains. drama is pre-registered by the
	// Stage 1 coordinator before its package lands.
	"canvas": roleBusinessDomain, "canvascommand": roleBusinessDomain,
	"creationplatform": roleBusinessDomain, "drama": roleBusinessDomain,
	"project": roleBusinessDomain, "ecommerceagent": roleBusinessDomain,
	"ecommercecatalog": roleBusinessDomain, "ecommerceknowledge": roleBusinessDomain,
	"ecommerceskills": roleBusinessDomain, "platform": roleBusinessDomain,
	"shortplay": roleBusinessDomain,

	// agent: general Agent runtime, context, memory and protocol packages. The
	// internal/agent root is pre-registered by the Stage 2 coordinator.
	"agent":        roleAgent,
	"agentcontext": roleAgent, "agentmemory": roleAgent, "agentprofiles": roleAgent,
	"agentreceipt": roleAgent,
}

// packageRoleOf returns the registered semantic role of an internal top-level
// package, or "" when it is not classified yet.
func packageRoleOf(top string) string {
	return packageRoles[top]
}

// isCapabilityRole reports whether a top-level package carries the capability
// role. It keeps callers on packageRoleOf instead of copying the role map.
func isCapabilityRole(top string) bool {
	return packageRoleOf(top) == roleCapability
}

// packageClassificationFindings reports every internal top-level package that
// has no explicit role. Classification cannot be baselined, so a new package
// must be added to packageRoles before its imports are accepted.
func (s *scanner) packageClassificationFindings() []Finding {
	seen := map[string]bool{}
	var findings []Finding
	for _, src := range s.files {
		pkg := layerOf(src.path)
		if pkg == "" || seen[pkg] || packageRoleOf(pkg) != "" {
			continue
		}
		seen[pkg] = true
		findings = append(findings, Finding{
			ID: "internal/" + pkg + ":package_classification", Rule: "package_classification", Value: 1,
			Detail: "classify the new internal package in architecture/package_roles.go before accepting its dependency role",
		})
	}
	return findings
}
