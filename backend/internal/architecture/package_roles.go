package architecture

// packageRoles classifies internal top-level packages. New packages require an
// explicit role; domain-to-domain imports retain the existing dependency rules.
var packageRoles = map[string]string{
	"handler": "handler", "service": "service", "app": "app",
	"repository": "repository", "model": "model", "database": "database",
	"agentcontext": "domain", "agentreceipt": "domain", "agentmemory": "domain", "agentprofiles": "domain", "analytics": "domain", "apierr": "domain", "architecture": "domain", "audit": "domain",
	"access": "domain", "appearance": "domain", "ark": "domain",
	"assets": "domain", "auth": "domain", "authz": "domain", "buildinfo": "domain", "config": "domain",
	"canvas": "domain", "canvascommand": "domain", "channeladmin": "domain", "correlation": "domain", "creationplatform": "domain", "durablejob": "domain", "ecommerceagent": "domain",
	"ecommercecatalog": "domain", "ecommerceknowledge": "domain", "ecommerceskills": "domain",
	"emailidentity": "domain", "emailtpl": "domain", "eventbus": "domain", "generation": "domain",
	"hostupdate": "domain", "identity": "domain", "inspirations": "domain",
	"jianying": "domain", "kernel": "domain", "logging": "domain",
	"logicalmodel":  "domain",
	"observability": "domain", "outbound": "domain", "payment": "domain",
	"platform": "domain", "policysettings": "domain", "poselibrary": "domain", "production": "domain",
	"prompts": "domain", "protocol": "domain", "provider": "domain", "redact": "domain",
	"providercatalog": "domain", "retrypolicy": "domain", "shortplay": "domain", "skills": "domain", "sms": "domain",
	"billing": "domain",
	"storage": "domain", "systeminfo": "domain", "task": "domain", "taskadapters": "domain", "taskcenter": "domain", "timeline": "domain", "tools": "domain",
	"transcode":     "domain",
	"updaterclient": "domain", "workbench": "domain",
}

func (s *scanner) packageClassificationFindings() []Finding {
	seen := map[string]bool{}
	var findings []Finding
	for _, src := range s.files {
		pkg := layerOf(src.path)
		if pkg == "" || seen[pkg] || packageRoles[pkg] != "" {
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
