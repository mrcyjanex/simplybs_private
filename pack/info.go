package pack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/mrcyjanek/simplybs/builder"
	"github.com/mrcyjanek/simplybs/crash"
	"github.com/mrcyjanek/simplybs/host"
	"github.com/mrcyjanek/simplybs/utils"
	"github.com/mrcyjanek/simplybs/utils/ifstring"
)

var (
	infoHashMu       sync.Mutex
	infoHashCache    = map[string]string{}
	infoHashVisiting = map[string]bool{}
)

func (p *Package) prefixPath(h *host.Host) string {
	if p.Type == "native" {
		return h.GetNativeEnvPath()
	}
	return h.GetEnvPath()
}

func (p *Package) homePath(h *host.Host) string {
	return filepath.Join(p.prefixPath(h), "home", "user")
}

func (p *Package) FilterForHost(h *host.Host) *Package {
	filtered := &Package{
		Package:      p.Package,
		Version:      p.Version,
		Type:         p.Type,
		Download:     p.Download,
		Dependencies: []string{},
	}
	builderName := builder.GetName()
	filtered.Dependencies = ifstring.FilterContent(p.Dependencies, h.Triplet, builderName)
	filtered.ExportEnv = ifstring.FilterContent(p.ExportEnv, h.Triplet, builderName)
	filtered.Build.Env = ifstring.FilterContent(p.Build.Env, h.Triplet, builderName)
	filtered.Build.Steps = ifstring.FilterContent(p.Build.Steps, h.Triplet, builderName)

	return filtered
}

func (p *Package) GeneratePackageInfo(h *host.Host) string {
	pkgs := map[string]interface{}{}
	pkgs["_target"] = p.FilterForHost(h)
	depHashes := map[string]string{}
	builderName := builder.GetName()
	for _, dep := range p.Dependencies {
		is := ifstring.ParseIfString(dep)
		// Hash the same edges the build uses. An Apple-only dependency
		// must not change this package's ID on Linux, and AllDependents
		// already skips those inactive edges when queueing rebuilds.
		if !is.Matches(h.Triplet, builderName) {
			continue
		}
		dep := is.Content
		pkg, err := FindPackage(dep)
		if err != nil {
			log.Fatalf("Package %s not found in info", dep)
		}
		pkgs[dep] = pkg.FilterForHost(h)
		// Direct YAML is not enough: a grandchild change leaves this
		// package's YAML unchanged. Embedding each dependency's hash
		// makes any change further down the chain rebuild this package.
		depHashes[dep] = pkg.GeneratePackageInfoHash(h)
	}
	env := p.GetEnvForLogs(h)
	delete(env, "PATH")
	delete(env, "PREFIX")
	pkgs["_env"] = env
	pkgs["_prefix"] = p.prefixPath(h)
	pkgs["_dep_hashes"] = depHashes
	info, err := json.MarshalIndent(pkgs, "", "  ")
	crash.Handle(err)
	return string(info)
}

func (p *Package) GeneratePackageInfoHash(h *host.Host) string {
	key := p.Package + "\x00" + p.Version + "\x00" + h.Triplet
	infoHashMu.Lock()
	if s, ok := infoHashCache[key]; ok {
		infoHashMu.Unlock()
		return s
	}
	if infoHashVisiting[key] {
		infoHashMu.Unlock()
		log.Fatalf("cyclic package hash for %s on %s", p.Package, h.Triplet)
	}
	infoHashVisiting[key] = true
	infoHashMu.Unlock()

	info := p.GeneratePackageInfo(h)
	sum := sha256.Sum256([]byte(info))
	s := hex.EncodeToString(sum[:])

	infoHashMu.Lock()
	infoHashCache[key] = s
	delete(infoHashVisiting, key)
	infoHashMu.Unlock()
	return s
}

// ResetPackageInfoHashCache clears memoized package-info hashes. Tests that
// mutate in-memory package definitions should call this.
func ResetPackageInfoHashCache() {
	infoHashMu.Lock()
	infoHashCache = map[string]string{}
	infoHashVisiting = map[string]bool{}
	infoHashMu.Unlock()
}

func (p *Package) GeneratePackageInfoShortHash(h *host.Host) string {
	hash := p.GeneratePackageInfoHash(h)
	return hash[:8]
}

func (p *Package) ShortName(h *host.Host) string {
	return p.Package + "-" + p.Version + "-" + p.GeneratePackageInfoShortHash(h)
}

func (p *Package) GenerateSourceBuildPath(download *Download) string {
	if download.Kind == "git" {
		return utils.SourcePathForGitURL(download.URL)
	}
	return utils.SourcePathForFileURL(download.URL)
}

func buildKindRoot(kind string) string {
	switch kind {
	case "built":
		return host.BuiltDir()
	case "work":
		return host.WorkDir()
	case "staging":
		return host.StagingDir()
	default:
		log.Fatalf("unknown build path kind %q", kind)
		return ""
	}
}

func (p *Package) baseBuildPath(h *host.Host, kind string) string {
	safeName := strings.ReplaceAll(p.Package+"-"+p.Version, "/", "_")
	root := buildKindRoot(kind)
	if p.Type == "native" {
		return filepath.Join(root, safeName)
	}
	return filepath.Join(root, h.Triplet, safeName)
}

func (p *Package) GenerateBuildPath(h *host.Host, kind string) string {
	if kind == "source" {
		log.Fatalf("Source build path is not supported")
	}
	safeName := strings.ReplaceAll(p.ShortName(h), "/", "_")
	root := buildKindRoot(kind)
	if p.Type == "native" {
		return filepath.Join(root, safeName)
	}
	return filepath.Join(root, h.Triplet, safeName)
}

func getNumCores() int {
	cores, err := strconv.Atoi(os.Getenv("NUM_CORES"))
	if err != nil {
		cores = runtime.NumCPU()
	}
	return cores
}

func (p *Package) minimalEnvWithStaging(h *host.Host, stagingPath string) map[string]string {
	getwd, err := os.Getwd()
	crash.Handle(err)
	hostTriplet := h.Triplet
	targetTriplet := h.Triplet
	if p.Type == "native" {
		hostTriplet = builder.NativeTriplet()
		targetTriplet = builder.NativeTriplet()
	}
	return map[string]string{
		"PATH":           utils.BuildStepPATH(h.GetNativeEnvPath(), h.GetEnvPath(), "", utils.GetHostPath()),
		"HOST":           hostTriplet,
		"TARGET":         targetTriplet,
		"PREFIX":         utils.ToShellPath(h.GetEnvPath()),
		"NATIVEPREFIX":   utils.ToShellPath(h.GetNativeEnvPath()),
		"HOME":           utils.ToShellPath(p.homePath(h)),
		"HOST_PREFIX":    utils.ToShellPath(h.GetEnvPath()),
		"NUM_CORES":      strconv.Itoa(getNumCores()),
		"PATCH_DIR":      utils.ToShellPath(filepath.Join(getwd, "patches")),
		"STAGING_DIR":    utils.ToShellPath(stagingPath),
		"BUILDER_GOOS":   runtime.GOOS,
		"BUILDER_GOARCH": runtime.GOARCH,
		// "PKG_CONFIG_ALLOW_CROSS": "1",
		// "PKG_CONFIG_SYSROOT_DIR": utils.ToShellPath(h.GetEnvPath()),
	}
}

func (p *Package) minimalEnv(h *host.Host) map[string]string {
	return p.minimalEnvWithStaging(h, p.GenerateBuildPath(h, "staging"))
}

func (p *Package) GetEnv(h *host.Host) map[string]string {
	env := p.minimalEnv(h)
	mergeResolvedExportEnv(env, sharedExportEnv, filteredDependencyPackages(p.Dependencies, h), h)
	env = utils.AppendEnv(env, p.Build.Env, h)
	return env
}

func (p *Package) GetEnvForLogs(h *host.Host) map[string]string {
	env := map[string]string{}
	mergeResolvedExportEnv(env, sharedExportEnv, filteredDependencyPackages(p.Dependencies, h), h)
	env = utils.AppendEnv(env, p.Build.Env, h)
	return env
}
