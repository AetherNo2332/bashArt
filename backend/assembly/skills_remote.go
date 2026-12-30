package assembly

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	skillsapi "bashart/backend/capability/skills/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
)

const (
	remoteFetchTimeout        = 15 * time.Second
	maxRemoteRedirects        = 3
	maxRemoteArchiveEntries   = 2000
	maxRemoteNameRunes        = 120  // matches skills/skill/internal.MaxNameLength
	maxRemoteSummaryRunes     = 1000 // matches skills/skill/internal.MaxSummaryLength
	maxRemoteBodySummaryRunes = 240  // matches skills/skill/internal body summary extraction
	maxGitHubSegmentLen       = 100
	maxGitHubRefLen           = 128
	defaultRemoteVersionLabel = "1.0.0"
	githubWebHost             = "github.com"
	githubCodeloadOrigin      = "https://codeload.github.com"
	primarySkillEntryFile     = "SKILL.md"

	// maxRemoteArchiveUncompressedBytes is a structural zip-bomb ceiling for
	// reading one archive. Per-skill package limits come from skillsapi
	// (MaxFilesPerSkill / MaxFileBytes / MaxTotalPackageBytes); exceeding one
	// of those marks only that skill root invalid in a bundle.
	maxRemoteArchiveUncompressedBytes = 64 << 20
)

// skillsRemoteFetcher implements skillsapi.RemoteFetcher with strict HTTPS-only,
// SSRF-guarded outbound fetching (via foundation/outbound) and bounded,
// zip-slip-safe archive extraction.
type skillsRemoteFetcher struct {
	client         *outbound.Client
	redirectPolicy outbound.Policy
	codeloadBase   string
}

var (
	_ skillsapi.RemoteFetcher    = (*skillsRemoteFetcher)(nil)
	_ skillsapi.PackageExtractor = (*skillsRemoteFetcher)(nil)
)

func strictRemotePolicy() outbound.Policy {
	return outbound.Policy{
		AllowPrivate:  false,
		AllowInsecure: false,
		MaxBodyBytes:  skillsapi.MaxUploadedZipBytes,
		MaxRedirects:  0, // redirect hops are enforced explicitly in downloadZIP
		Timeout:       remoteFetchTimeout,
	}
}

func newSkillsRemoteFetcher() (*skillsRemoteFetcher, error) {
	policy := strictRemotePolicy()
	client, err := outbound.New(outbound.Deps{Policy: policy})
	if err != nil {
		return nil, err
	}
	return newSkillsRemoteFetcherWithClient(client, githubCodeloadOrigin), nil
}

// newSkillsRemoteFetcherWithClient is an unexported test seam allowing callers
// to inject an outbound.Client and optional codeload base origin without
// weakening production defaults. redirectPolicy stays strict unless overridden
// directly by same-package tests.
func newSkillsRemoteFetcherWithClient(client *outbound.Client, codeloadBase string) *skillsRemoteFetcher {
	base := strings.TrimRight(strings.TrimSpace(codeloadBase), "/")
	if base == "" {
		base = githubCodeloadOrigin
	}
	return &skillsRemoteFetcher{
		client:         client,
		redirectPolicy: strictRemotePolicy(),
		codeloadBase:   base,
	}
}

func (f *skillsRemoteFetcher) FetchSkill(ctx context.Context, req skillsapi.RemoteFetchRequest) (skillsapi.RemoteSkillPackage, error) {
	source := strings.TrimSpace(strings.ToLower(req.Source))
	rawURL := strings.TrimSpace(req.URL)
	reqRef := strings.TrimSpace(req.Ref)
	reqPath := strings.TrimSpace(req.Path)

	var (
		downloadURL  string
		subdir       string
		fallbackName string
		versionLabel = defaultRemoteVersionLabel
		isGitHub     bool
	)

	switch source {
	case skillsapi.InstallSourceGitHub:
		isGitHub = true
		parsed, err := parseGitHubSkillURL(rawURL, reqRef, reqPath)
		if err != nil {
			return skillsapi.RemoteSkillPackage{}, err
		}
		downloadURL = buildGitHubZipURL(f.codeloadBase, parsed.owner, parsed.repo, parsed.fetchRef)
		subdir = parsed.subdir
		if subdir != "" {
			fallbackName = path.Base(subdir)
		} else {
			fallbackName = parsed.repo
		}
		if parsed.explicitRef != "" {
			versionLabel = parsed.explicitRef
		}
	case skillsapi.InstallSourceZIP:
		if rawURL == "" {
			return skillsapi.RemoteSkillPackage{}, invalidRemote("zip url is required")
		}
		if containsControlChar(rawURL) {
			return skillsapi.RemoteSkillPackage{}, invalidRemote("zip url contains control characters")
		}
		cleanSubdir, err := sanitizeRemoteSubdir(reqPath)
		if err != nil {
			return skillsapi.RemoteSkillPackage{}, err
		}
		u, err := url.Parse(rawURL)
		if err != nil || u.Host == "" {
			return skillsapi.RemoteSkillPackage{}, invalidRemote("invalid zip url")
		}
		if reqRef != "" {
			if err := validateVersionLabel(reqRef); err != nil {
				return skillsapi.RemoteSkillPackage{}, err
			}
			versionLabel = reqRef
		}
		downloadURL = rawURL
		subdir = cleanSubdir
		fallbackName = zipBaseName(u.Path)
	default:
		return skillsapi.RemoteSkillPackage{}, fmt.Errorf("%w: unsupported remote source %q", skillsapi.ErrUnsupported, req.Source)
	}

	archiveBytes, err := f.downloadZIP(ctx, downloadURL)
	if err != nil {
		return skillsapi.RemoteSkillPackage{}, err
	}
	files, entryContent, err := extractSkillZIP(archiveBytes, subdir, isGitHub)
	if err != nil {
		return skillsapi.RemoteSkillPackage{}, err
	}

	return buildRemoteSkillPackage(files, entryContent, fallbackName, versionLabel), nil
}

// ExtractZIP parses an uploaded local ZIP archive using the same bounded,
// zip-slip-safe extractor and frontmatter rules as remote ZIP installs.
func (f *skillsRemoteFetcher) ExtractZIP(archive []byte, opts skillsapi.ZIPExtractOptions) (skillsapi.RemoteSkillPackage, error) {
	cleanSubdir, err := sanitizeRemoteSubdir(strings.TrimSpace(opts.Subdir))
	if err != nil {
		return skillsapi.RemoteSkillPackage{}, err
	}
	files, entryContent, err := extractUploadedZIP(archive, cleanSubdir, false, opts.Collection)
	if err != nil {
		return skillsapi.RemoteSkillPackage{}, err
	}
	fallbackName := ""
	if cleanSubdir != "" {
		fallbackName = path.Base(cleanSubdir)
	} else {
		fallbackName = zipBaseName(strings.TrimSpace(opts.Filename))
	}
	return buildRemoteSkillPackage(files, entryContent, fallbackName, defaultRemoteVersionLabel), nil
}

// ExtractZIPBundle discovers every skill root of an uploaded local ZIP archive
// and parses each root into a normalized package. A root is any directory
// (including the archive root, reported as ".") that directly contains
// SKILL.md; a common top-level wrapper directory is stripped first while the
// canonical "skills/" bundle container itself is kept. Archive-level security
// and structural failures reject the whole archive; per-root file-count,
// per-file or total-package limit violations are reported on that root's
// ZipBundlePackage.Error while sibling roots remain valid and installable.
func (f *skillsRemoteFetcher) ExtractZIPBundle(archive []byte, filename, subdir string) ([]skillsapi.ZipBundlePackage, error) {
	cleanSubdir, err := sanitizeRemoteSubdir(strings.TrimSpace(subdir))
	if err != nil {
		return nil, err
	}
	candidates, err := readZipCandidates(archive)
	if err != nil {
		return nil, err
	}
	// A common top-level directory is normally an archive wrapper (for
	// example the "repo-main/" folder GitHub ZIPs add). Strip it so roots are
	// reported as "skills/<name>". The canonical "skills/" bundle container is
	// itself kept: a bundle that already starts at skills/ reports
	// "skills/<name>", never a bare "<name>". An explicit subdir that addresses
	// the wrapper-inclusive path keeps the archive-relative view instead.
	if shouldStripBundleWrapper(candidates) && (cleanSubdir == "" || !hasPathPrefix(candidates, cleanSubdir+"/")) {
		stripFirstPathSegment(candidates)
	}
	if cleanSubdir != "" {
		prefix := cleanSubdir + "/"
		filtered := make([]zipCandidate, 0, len(candidates))
		for _, c := range candidates {
			if strings.HasPrefix(c.path, prefix) {
				filtered = append(filtered, c)
			}
		}
		candidates = filtered
		if len(candidates) == 0 {
			return nil, invalidRemote("no files found under path %q", cleanSubdir)
		}
	}
	roots := skillRoots(candidates)
	if len(roots) == 0 {
		return nil, invalidRemote("zip archive contains no %s skill root", primarySkillEntryFile)
	}
	entries, err := readBundleEntries(candidates)
	if err != nil {
		return nil, err
	}
	packages := make([]skillsapi.ZipBundlePackage, 0, len(roots))
	for _, root := range roots {
		packages = append(packages, buildBundlePackage(root, entries, filename))
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Path < packages[j].Path })
	return packages, nil
}

func buildRemoteSkillPackage(files []skillsapi.SkillFileInput, entryContent, fallbackName, versionLabel string) skillsapi.RemoteSkillPackage {
	meta := parseSkillMarkdownMeta(entryContent)
	name := strings.TrimSpace(meta.name)
	if name == "" {
		name = strings.TrimSpace(fallbackName)
	}
	if name == "" {
		name = "imported-skill"
	}
	resolvedVersion := strings.TrimSpace(versionLabel)
	metaVersion := strings.TrimSpace(meta.version)
	if (resolvedVersion == "" || resolvedVersion == defaultRemoteVersionLabel) && metaVersion != "" && validateVersionLabel(metaVersion) == nil {
		resolvedVersion = metaVersion
	}
	if resolvedVersion == "" {
		resolvedVersion = defaultRemoteVersionLabel
	}
	return skillsapi.RemoteSkillPackage{
		Name:         truncateRunes(name, maxRemoteNameRunes),
		Summary:      truncateRunes(strings.TrimSpace(meta.summary), maxRemoteSummaryRunes),
		Slug:         strings.TrimSpace(meta.slug),
		VersionLabel: resolvedVersion,
		Tags:         meta.tags,
		Files:        files,
	}
}

type githubSkillTarget struct {
	owner       string
	repo        string
	fetchRef    string
	explicitRef string
	subdir      string
}

func parseGitHubSkillURL(rawURL, reqRef, reqPath string) (githubSkillTarget, error) {
	if rawURL == "" {
		return githubSkillTarget{}, invalidRemote("github url is required")
	}
	if containsControlChar(rawURL) {
		return githubSkillTarget{}, invalidRemote("github url contains control characters")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return githubSkillTarget{}, invalidRemote("invalid github url")
	}
	if u.Scheme != "https" {
		return githubSkillTarget{}, invalidRemote("github url must use https scheme")
	}
	if u.User != nil {
		return githubSkillTarget{}, invalidRemote("github url must not embed credentials")
	}
	if !strings.EqualFold(u.Hostname(), githubWebHost) {
		return githubSkillTarget{}, invalidRemote("github url host must be %s", githubWebHost)
	}
	if port := u.Port(); port != "" && port != "443" {
		return githubSkillTarget{}, invalidRemote("github url port must be 443")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return githubSkillTarget{}, invalidRemote("github url must not include query or fragment")
	}
	if strings.ContainsRune(u.EscapedPath(), '%') || strings.ContainsRune(u.Path, '\\') {
		return githubSkillTarget{}, invalidRemote("github url path contains disallowed escapes or backslashes")
	}

	trimmedPath := strings.TrimPrefix(strings.TrimSuffix(u.Path, "/"), "/")
	if trimmedPath == "" {
		return githubSkillTarget{}, invalidRemote("github url must include owner and repo")
	}
	segments := strings.Split(trimmedPath, "/")
	if len(segments) < 2 {
		return githubSkillTarget{}, invalidRemote("github url must include owner and repo")
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return githubSkillTarget{}, invalidRemote("invalid segment in github url path")
		}
	}

	owner := segments[0]
	repo := strings.TrimSuffix(segments[1], ".git")
	if err := validateGitHubName(owner, "owner"); err != nil {
		return githubSkillTarget{}, err
	}
	if err := validateGitHubName(repo, "repo"); err != nil {
		return githubSkillTarget{}, err
	}

	var urlRef, urlSubdir string
	switch {
	case len(segments) == 2:
	case len(segments) >= 4 && segments[2] == "tree":
		urlRef = segments[3]
		if len(segments) > 4 {
			urlSubdir = strings.Join(segments[4:], "/")
		}
	default:
		return githubSkillTarget{}, invalidRemote("github url must be /<owner>/<repo> or /<owner>/<repo>/tree/<ref>[/<path>]")
	}

	if urlRef != "" {
		if err := validateGitHubRef(urlRef); err != nil {
			return githubSkillTarget{}, err
		}
	}
	if reqRef != "" {
		if err := validateGitHubRef(reqRef); err != nil {
			return githubSkillTarget{}, err
		}
	}
	if urlRef != "" && reqRef != "" && urlRef != reqRef {
		return githubSkillTarget{}, invalidRemote("github ref conflicts with url path ref")
	}

	cleanURLSubdir, err := sanitizeRemoteSubdir(urlSubdir)
	if err != nil {
		return githubSkillTarget{}, err
	}
	cleanReqSubdir, err := sanitizeRemoteSubdir(reqPath)
	if err != nil {
		return githubSkillTarget{}, err
	}
	if cleanURLSubdir != "" && cleanReqSubdir != "" && cleanURLSubdir != cleanReqSubdir {
		return githubSkillTarget{}, invalidRemote("path conflicts with url subpath")
	}

	explicitRef := reqRef
	if explicitRef == "" {
		explicitRef = urlRef
	}
	fetchRef := explicitRef
	if fetchRef == "" {
		fetchRef = "HEAD"
	}
	subdir := cleanReqSubdir
	if subdir == "" {
		subdir = cleanURLSubdir
	}

	return githubSkillTarget{
		owner:       owner,
		repo:        repo,
		fetchRef:    fetchRef,
		explicitRef: explicitRef,
		subdir:      subdir,
	}, nil
}

func validateGitHubName(s, label string) error {
	if s == "" || len(s) > maxGitHubSegmentLen {
		return invalidRemote("invalid github %s", label)
	}
	if s == "." || s == ".." || strings.Contains(s, "..") {
		return invalidRemote("invalid github %s", label)
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return invalidRemote("invalid github %s", label)
	}
	for i := 0; i < len(s); i++ {
		if !isSafeGitHubChar(s[i]) {
			return invalidRemote("invalid character in github %s", label)
		}
	}
	return nil
}

func validateGitHubRef(ref string) error {
	if ref == "" || len(ref) > maxGitHubRefLen {
		return invalidRemote("invalid github ref")
	}
	if strings.Contains(ref, "..") || strings.ContainsRune(ref, '\\') || strings.HasSuffix(ref, ".lock") {
		return invalidRemote("invalid github ref")
	}
	parts := strings.Split(ref, "/")
	for _, p := range parts {
		if p == "" || p[0] == '.' || p[0] == '-' || p[len(p)-1] == '.' {
			return invalidRemote("invalid github ref segment")
		}
		for i := 0; i < len(p); i++ {
			if !isSafeGitHubChar(p[i]) {
				return invalidRemote("invalid character in github ref")
			}
		}
	}
	return nil
}

func validateVersionLabel(ref string) error {
	if containsControlChar(ref) || len([]rune(ref)) > maxGitHubRefLen {
		return invalidRemote("invalid ref")
	}
	return nil
}

func isSafeGitHubChar(c byte) bool {
	return (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') ||
		c == '.' || c == '_' || c == '-'
}

func buildGitHubZipURL(baseOrigin, owner, repo, ref string) string {
	refParts := strings.Split(ref, "/")
	escapedRef := make([]string, len(refParts))
	for i, part := range refParts {
		escapedRef[i] = url.PathEscape(part)
	}
	return fmt.Sprintf("%s/%s/%s/zip/%s",
		strings.TrimRight(baseOrigin, "/"),
		url.PathEscape(owner),
		url.PathEscape(repo),
		strings.Join(escapedRef, "/"),
	)
}

func (f *skillsRemoteFetcher) downloadZIP(ctx context.Context, rawURL string) ([]byte, error) {
	if f.client == nil {
		return nil, fmt.Errorf("%w: remote fetcher client is not configured", skillsapi.ErrStoreUnavailable)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, remoteFetchTimeout)
	defer cancel()

	current := rawURL
	for hops := 0; ; hops++ {
		resp, err := f.client.Get(fetchCtx, current)
		if err != nil {
			return nil, mapOutboundError(err)
		}
		if isRedirectStatus(resp.Status) {
			if hops >= maxRemoteRedirects {
				return nil, invalidRemote("too many redirects (max %d)", maxRemoteRedirects)
			}
			loc := strings.TrimSpace(resp.Header.Get("Location"))
			if loc == "" {
				return nil, fmt.Errorf("%w: redirect response missing Location header", skillsapi.ErrStoreUnavailable)
			}
			base, err := url.Parse(current)
			if err != nil {
				return nil, invalidRemote("invalid redirect base url")
			}
			next, err := base.Parse(loc)
			if err != nil {
				return nil, invalidRemote("invalid redirect location")
			}
			if _, err := outbound.CheckURL(next.String(), f.redirectPolicy); err != nil {
				return nil, invalidRemote("redirect target refused: %v", err)
			}
			current = next.String()
			continue
		}
		if resp.Status != http.StatusOK {
			return nil, fmt.Errorf("%w: upstream returned HTTP %d", skillsapi.ErrStoreUnavailable, resp.Status)
		}
		return resp.Body, nil
	}
}

func isRedirectStatus(status int) bool {
	switch status {
	case http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func mapOutboundError(err error) error {
	switch errclass.ClassOf(err) {
	case errclass.ClassInvalid, errclass.ClassDenied:
		return invalidRemote("%v", err)
	default:
		return fmt.Errorf("%w: upstream fetch failed: %v", skillsapi.ErrStoreUnavailable, err)
	}
}

type zipCandidate struct {
	zf   *zip.File
	path string
}

// readZipCandidates enforces every archive-level gate shared by the
// single-skill and bundle extraction paths: compressed size, valid ZIP
// container, entry ceiling, and the structural entry checks in inspectZipEntry
// (zip-slip, symlink, backslash, NUL/control characters, drive letters,
// non-regular entries). Dot-prefixed and __MACOSX entries are skipped; usable
// regular files keep their cleaned archive-relative path.
func readZipCandidates(data []byte) ([]zipCandidate, error) {
	if len(data) == 0 {
		return nil, invalidRemote("zip archive is empty")
	}
	if int64(len(data)) > skillsapi.MaxUploadedZipBytes {
		return nil, invalidRemote("zip archive exceeds %d bytes", skillsapi.MaxUploadedZipBytes)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, invalidRemote("invalid zip archive: %v", err)
	}
	if len(zr.File) > maxRemoteArchiveEntries {
		return nil, invalidRemote("zip archive contains too many entries (max %d)", maxRemoteArchiveEntries)
	}

	candidates := make([]zipCandidate, 0, len(zr.File))
	for _, zf := range zr.File {
		cleanPath, isDir, skip, err := inspectZipEntry(zf)
		if err != nil {
			return nil, err
		}
		if isDir || skip {
			continue
		}
		candidates = append(candidates, zipCandidate{zf: zf, path: cleanPath})
	}
	if len(candidates) == 0 {
		return nil, invalidRemote("zip archive contains no usable files")
	}
	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		if seen[c.path] {
			return nil, invalidRemote("duplicate file path %q in zip archive", c.path)
		}
		seen[c.path] = true
	}
	return candidates, nil
}

func stripFirstPathSegment(candidates []zipCandidate) {
	for i := range candidates {
		if idx := strings.IndexByte(candidates[i].path, '/'); idx >= 0 {
			candidates[i].path = candidates[i].path[idx+1:]
		}
	}
}

// skillRoots returns the sorted unique directories that directly contain a
// SKILL.md entry. The archive root is reported as ".".
func skillRoots(candidates []zipCandidate) []string {
	seen := make(map[string]bool)
	roots := make([]string, 0)
	for _, c := range candidates {
		if !strings.EqualFold(path.Base(c.path), primarySkillEntryFile) {
			continue
		}
		dir := path.Dir(c.path)
		if dir == "" || dir == "." {
			dir = "."
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		roots = append(roots, dir)
	}
	sort.Strings(roots)
	return roots
}

func hasRootEntry(candidates []zipCandidate) bool {
	for _, c := range candidates {
		if strings.EqualFold(c.path, primarySkillEntryFile) {
			return true
		}
	}
	return false
}

// narrowToRoot strips one root directory prefix from every candidate under it.
func narrowToRoot(candidates []zipCandidate, root string) []zipCandidate {
	prefix := root + "/"
	out := make([]zipCandidate, 0, len(candidates))
	for _, c := range candidates {
		if !strings.HasPrefix(c.path, prefix) {
			continue
		}
		c.path = strings.TrimPrefix(c.path, prefix)
		if c.path == "" {
			continue
		}
		out = append(out, c)
	}
	return out
}

func extractSkillZIP(data []byte, subdir string, alwaysStripRoot bool) ([]skillsapi.SkillFileInput, string, error) {
	return extractUploadedZIP(data, subdir, alwaysStripRoot, false)
}

func extractUploadedZIP(data []byte, subdir string, alwaysStripRoot, collection bool) ([]skillsapi.SkillFileInput, string, error) {
	candidates, err := readZipCandidates(data)
	if err != nil {
		return nil, "", err
	}

	if shouldStripCommonRoot(candidates, subdir, alwaysStripRoot) && (!collection || shouldStripBundleWrapper(candidates)) {
		stripFirstPathSegment(candidates)
	}

	if subdir != "" {
		prefix := subdir + "/"
		filtered := make([]zipCandidate, 0, len(candidates))
		for _, c := range candidates {
			if !strings.HasPrefix(c.path, prefix) {
				continue
			}
			rel := strings.TrimPrefix(c.path, prefix)
			if rel == "" {
				continue
			}
			c.path = rel
			filtered = append(filtered, c)
		}
		candidates = filtered
		if len(candidates) == 0 {
			return nil, "", invalidRemote("no files found under path %q", subdir)
		}
	}

	// A single-skill archive may keep its SKILL.md in one nested directory
	// (for example "skills/director/SKILL.md"). When no root-level entry exists
	// but exactly one SKILL.md root does, narrow to that root; multiple roots
	// are a bundle and must be installed through the per-root bundle endpoint.
	if !collection && !hasRootEntry(candidates) {
		roots := skillRoots(candidates)
		if len(roots) == 0 {
			return nil, "", invalidRemote("zip archive is missing %s", primarySkillEntryFile)
		}
		if len(roots) > 1 {
			return nil, "", invalidRemote("zip archive contains %d %s skill roots; select a root path or use the bundle endpoint", len(roots), primarySkillEntryFile)
		}
		if roots[0] != "." {
			candidates = narrowToRoot(candidates, roots[0])
		}
		if len(candidates) == 0 {
			return nil, "", invalidRemote("zip archive is missing %s", primarySkillEntryFile)
		}
	}

	files := make([]skillsapi.SkillFileInput, 0, min(len(candidates), skillsapi.MaxFilesPerSkill))
	var (
		totalBytes   int64
		scannedBytes int64
		entryContent string
		foundEntry   bool
	)

	for _, c := range candidates {
		if c.zf.UncompressedSize64 > skillsapi.MaxFileBytes {
			return nil, "", invalidRemote("file %q exceeds %d bytes", c.path, skillsapi.MaxFileBytes)
		}
		content, err := readZipEntryBounded(c.zf, skillsapi.MaxFileBytes)
		if err != nil {
			return nil, "", err
		}
		scannedBytes += int64(len(content))
		if scannedBytes > skillsapi.MaxTotalPackageBytes {
			return nil, "", invalidRemote("zip archive uncompressed size exceeds %d bytes", skillsapi.MaxTotalPackageBytes)
		}

		// Never silently lose an entry point from a collection.
		if collection && strings.EqualFold(path.Base(c.path), primarySkillEntryFile) &&
			(!utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 || len(bytes.TrimSpace(content)) == 0) {
			return nil, "", invalidRemote("invalid skill entry %q", c.path)
		}
		// Skip binary or invalid UTF-8 files cleanly.
		if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
			continue
		}
		if len(files) >= skillsapi.MaxFilesPerSkill {
			return nil, "", invalidRemote("zip archive exceeds maximum of %d files", skillsapi.MaxFilesPerSkill)
		}
		totalBytes += int64(len(content))
		if totalBytes > skillsapi.MaxTotalPackageBytes {
			return nil, "", invalidRemote("skill package exceeds %d bytes", skillsapi.MaxTotalPackageBytes)
		}

		text := string(content)
		if !foundEntry && strings.EqualFold(c.path, primarySkillEntryFile) {
			entryContent = text
			foundEntry = true
		}
		files = append(files, skillsapi.SkillFileInput{
			Path:    c.path,
			Content: text,
		})
	}

	if len(files) == 0 {
		return nil, "", invalidRemote("zip archive contains no valid UTF-8 text files")
	}
	if collection && !foundEntry {
		var index strings.Builder
		index.WriteString("Read the relevant SKILL.md below before using a skill. Resolve its references relative to its own directory.\n")
		var entries []string
		for _, file := range files {
			if strings.EqualFold(path.Base(file.Path), primarySkillEntryFile) {
				entries = append(entries, file.Path)
			}
		}
		if len(entries) == 0 {
			return nil, "", invalidRemote("collection has no skill entries")
		}
		sort.Strings(entries)
		for _, entry := range entries {
			fmt.Fprintf(&index, "\n- %q", entry)
		}
		entryContent = index.String()
		if len(files) >= skillsapi.MaxFilesPerSkill || index.Len() > skillsapi.MaxFileBytes || totalBytes+int64(index.Len()) > skillsapi.MaxTotalPackageBytes {
			return nil, "", invalidRemote("collection including SKILL.md exceeds package limits")
		}
		files = append(files, skillsapi.SkillFileInput{Path: primarySkillEntryFile, Content: entryContent})
		foundEntry = true
	}
	if !foundEntry {
		return nil, "", invalidRemote("zip archive is missing %s", primarySkillEntryFile)
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	return files, entryContent, nil
}

// bundleEntry is one usable archive entry read once for bundle extraction.
// Oversized entries keep only their metadata; their content is never retained.
type bundleEntry struct {
	path      string
	content   []byte
	size      int64
	text      bool
	oversized bool
}

// readZipEntryPrefix reads at most maxBytes+1 bytes of one entry so callers
// can distinguish an over-limit entry without trusting the ZIP header. The
// exceeded flag reports that the entry is larger than maxBytes.
func readZipEntryPrefix(zf *zip.File, maxBytes int64) (data []byte, exceeded bool, err error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, false, invalidRemote("failed to open zip entry %q: %v", zf.Name, err)
	}
	defer rc.Close()
	data, err = io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, false, invalidRemote("failed to read zip entry %q: %v", zf.Name, err)
	}
	if int64(len(data)) > maxBytes {
		return data, true, nil
	}
	return data, false, nil
}

// readBundleEntries reads each candidate once, bounded per entry and in total
// by the structural archive ceiling, then classifies it as text or binary.
// Corrupt or unreadable entries and zip-bomb expansion reject the whole
// archive; per-file and per-root limits are left to buildBundlePackage.
func readBundleEntries(candidates []zipCandidate) ([]bundleEntry, error) {
	entries := make([]bundleEntry, 0, len(candidates))
	var scanned int64
	for _, c := range candidates {
		data, exceeded, err := readZipEntryPrefix(c.zf, skillsapi.MaxFileBytes)
		if err != nil {
			return nil, err
		}
		scanned += int64(len(data))
		if scanned > maxRemoteArchiveUncompressedBytes {
			return nil, invalidRemote("zip archive uncompressed size exceeds %d bytes", maxRemoteArchiveUncompressedBytes)
		}
		e := bundleEntry{path: c.path, size: int64(len(data))}
		if c.zf.UncompressedSize64 > uint64(skillsapi.MaxFileBytes) {
			exceeded = true
		}
		if exceeded {
			e.oversized = true
			if declared := c.zf.UncompressedSize64; declared > uint64(e.size) && declared <= uint64(maxRemoteArchiveUncompressedBytes) {
				e.size = int64(declared)
			}
		}
		if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
			e.text = true
			if !exceeded {
				e.content = data
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// buildBundlePackage assembles one skill root from the scanned entries. Files
// keep paths relative to the root (SKILL.md at the top). Per-skill limit
// violations are recorded in Error instead of failing the archive; FileCount
// and TotalBytes in the preview describe every text file the root contains.
func buildBundlePackage(root string, entries []bundleEntry, filename string) skillsapi.ZipBundlePackage {
	out := skillsapi.ZipBundlePackage{Path: root}
	prefix := ""
	if root != "." {
		prefix = root + "/"
	}
	files := make([]skillsapi.SkillFileInput, 0)
	var (
		totalBytes    int64
		fileCount     int
		entryContent  string
		exactEntry    bool
		firstOversize string
	)
	for _, e := range entries {
		rel := e.path
		if prefix != "" {
			if !strings.HasPrefix(e.path, prefix) {
				continue
			}
			rel = strings.TrimPrefix(e.path, prefix)
			if rel == "" {
				continue
			}
		}
		if !e.text {
			if e.oversized && firstOversize == "" {
				firstOversize = rel
			}
			continue
		}
		fileCount++
		totalBytes += e.size
		if e.oversized {
			if firstOversize == "" {
				firstOversize = rel
			}
			continue
		}
		text := string(e.content)
		if strings.EqualFold(rel, primarySkillEntryFile) {
			if !exactEntry || rel == primarySkillEntryFile {
				entryContent = text
				exactEntry = rel == primarySkillEntryFile
			}
		}
		files = append(files, skillsapi.SkillFileInput{Path: rel, Content: text})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	fallbackName := ""
	if root == "." {
		fallbackName = zipBaseName(strings.TrimSpace(filename))
	} else {
		fallbackName = path.Base(root)
	}
	out.Package = buildRemoteSkillPackage(files, entryContent, fallbackName, defaultRemoteVersionLabel)
	switch {
	case fileCount > skillsapi.MaxFilesPerSkill:
		out.Error = fmt.Sprintf("zip archive exceeds maximum of %d files", skillsapi.MaxFilesPerSkill)
	case firstOversize != "":
		out.Error = fmt.Sprintf("file %q exceeds %d bytes", firstOversize, skillsapi.MaxFileBytes)
	case totalBytes > skillsapi.MaxTotalPackageBytes:
		out.Error = fmt.Sprintf("skill package exceeds %d bytes", skillsapi.MaxTotalPackageBytes)
	}
	return out
}

func inspectZipEntry(zf *zip.File) (cleanPath string, isDir bool, skip bool, err error) {
	raw := zf.Name
	if raw == "" {
		return "", false, false, invalidRemote("zip entry has empty path")
	}
	if containsControlChar(raw) {
		return "", false, false, invalidRemote("zip entry path contains control character")
	}
	if strings.ContainsRune(raw, '\\') {
		return "", false, false, invalidRemote("zip entry path must use forward slashes")
	}
	if strings.HasPrefix(raw, "/") {
		return "", false, false, invalidRemote("zip entry path must be relative")
	}
	if hasDriveLetter(raw) {
		return "", false, false, invalidRemote("zip entry path must not include drive letter")
	}

	mode := zf.Mode()
	if mode&os.ModeSymlink != 0 {
		return "", false, false, invalidRemote("zip entry %q is a symlink", raw)
	}
	isDir = zf.FileInfo().IsDir() || strings.HasSuffix(raw, "/")
	if !isDir && !mode.IsRegular() {
		return "", false, false, invalidRemote("zip entry %q is not a regular file", raw)
	}

	trimmed := raw
	if isDir {
		trimmed = strings.TrimSuffix(trimmed, "/")
		if trimmed == "" {
			return "", true, true, nil
		}
	}
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || hasDriveLetter(seg) {
			return "", false, false, invalidRemote("invalid segment in zip entry path %q", raw)
		}
		if seg == "__MACOSX" || strings.HasPrefix(seg, ".") {
			skip = true
		}
	}
	if isDir {
		return "", true, true, nil
	}
	if skip {
		return "", false, true, nil
	}
	cleaned := path.Clean(strings.Join(segments, "/"))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") {
		return "", false, false, invalidRemote("invalid zip entry path %q", raw)
	}
	return cleaned, false, false, nil
}

func shouldStripCommonRoot(candidates []zipCandidate, subdir string, alwaysStripRoot bool) bool {
	if _, ok := commonTopSegment(candidates); !ok {
		return false
	}
	if alwaysStripRoot || subdir == "" {
		return true
	}
	prefix := subdir + "/"
	return !hasPathPrefix(candidates, prefix)
}

// commonTopSegment reports the single top-level directory shared by every
// candidate path, or ok=false when candidates differ or one sits at the root.
func commonTopSegment(candidates []zipCandidate) (string, bool) {
	if len(candidates) == 0 {
		return "", false
	}
	common := ""
	for _, c := range candidates {
		idx := strings.IndexByte(c.path, '/')
		if idx <= 0 {
			return "", false
		}
		root := c.path[:idx]
		if common == "" {
			common = root
		} else if common != root {
			return "", false
		}
	}
	if common == "" {
		return "", false
	}
	return common, true
}

// shouldStripBundleWrapper reports whether one common top-level directory is a
// wrapper around the bundle rather than the canonical "skills" container.
func shouldStripBundleWrapper(candidates []zipCandidate) bool {
	common, ok := commonTopSegment(candidates)
	return ok && common != "skills"
}

func hasPathPrefix(candidates []zipCandidate, prefix string) bool {
	for _, c := range candidates {
		if strings.HasPrefix(c.path, prefix) {
			return true
		}
	}
	return false
}

func readZipEntryBounded(zf *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, invalidRemote("failed to open zip entry %q: %v", zf.Name, err)
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, invalidRemote("failed to read zip entry %q: %v", zf.Name, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, invalidRemote("file %q exceeds %d bytes", zf.Name, maxBytes)
	}
	return data, nil
}

func sanitizeRemoteSubdir(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if containsControlChar(raw) {
		return "", invalidRemote("path contains control character")
	}
	if strings.ContainsRune(raw, '\\') {
		return "", invalidRemote("path must use forward slashes")
	}
	if strings.HasPrefix(raw, "/") {
		return "", invalidRemote("path must be relative")
	}
	if hasDriveLetter(raw) {
		return "", invalidRemote("path must not include drive letter")
	}
	trimmed := strings.TrimSuffix(raw, "/")
	if trimmed == "" {
		return "", invalidRemote("invalid path")
	}
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || hasDriveLetter(seg) {
			return "", invalidRemote("invalid segment in path %q", raw)
		}
	}
	return strings.Join(segments, "/"), nil
}

func hasDriveLetter(s string) bool {
	if len(s) < 2 || s[1] != ':' {
		return false
	}
	c := s[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func containsControlChar(s string) bool {
	for _, r := range s {
		if r == 0 || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func zipBaseName(urlPath string) string {
	base := path.Base(urlPath)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	ext := path.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return strings.TrimSpace(base)
}

type parsedSkillMeta struct {
	name    string
	summary string
	slug    string
	version string
	tags    []string
}

func parseSkillMarkdownMeta(raw string) parsedSkillMeta {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	var meta parsedSkillMeta
	body := normalized

	if strings.HasPrefix(normalized, "---\n") {
		rest := normalized[4:]
		if idx := strings.Index(rest, "\n---\n"); idx >= 0 {
			parseSkillFrontmatter(rest[:idx], &meta)
			body = rest[idx+5:]
		} else if strings.HasSuffix(rest, "\n---") {
			parseSkillFrontmatter(rest[:len(rest)-4], &meta)
			body = ""
		}
	}

	if meta.name == "" || meta.summary == "" {
		for _, line := range strings.Split(body, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "#") {
				if meta.name == "" {
					if heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#")); heading != "" {
						meta.name = heading
					}
				}
				continue
			}
			if meta.summary == "" {
				meta.summary = truncateRunes(trimmed, maxRemoteBodySummaryRunes)
				if meta.name != "" {
					break
				}
			}
		}
	}
	return meta
}

func parseSkillFrontmatter(front string, out *parsedSkillMeta) {
	inTagsList := false
	for _, rawLine := range strings.Split(front, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if inTagsList && strings.HasPrefix(trimmed, "- ") {
			if item := unquoteMetaValue(strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))); item != "" {
				out.tags = append(out.tags, item)
			}
			continue
		}
		inTagsList = false
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
		val := strings.TrimSpace(trimmed[colon+1:])
		switch key {
		case "name", "title":
			out.name = unquoteMetaValue(val)
		case "summary", "description":
			out.summary = unquoteMetaValue(val)
		case "slug":
			out.slug = unquoteMetaValue(val)
		case "version", "version_label":
			out.version = unquoteMetaValue(val)
		case "tags":
			if val == "" {
				inTagsList = true
				continue
			}
			for _, item := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(val, "["), "]"), ",") {
				if cleaned := unquoteMetaValue(strings.TrimSpace(item)); cleaned != "" {
					out.tags = append(out.tags, cleaned)
				}
			}
		}
	}
}

func unquoteMetaValue(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func invalidRemote(format string, args ...any) error {
	return fmt.Errorf("%w: %s", skillsapi.ErrInvalidRequest, fmt.Sprintf(format, args...))
}
