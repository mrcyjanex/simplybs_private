package pack

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mrcyjanek/simplybs/host"
)

func TestAllDependentsWalksTheFullReverseChain(t *testing.T) {
	all := GetAllPackages()
	apple := host.SupportedHosts["aarch64-apple-darwin"]
	got := packageNameSet(AllDependents(all, map[string]bool{"native/apple-sdk": true}, apple))
	for _, want := range []string{"native/osx-cross", "native/_", "zlib"} {
		if !got[want] {
			t.Fatalf("apple-sdk dependents missing %s", want)
		}
	}
	if got["native/apple-sdk"] {
		t.Fatal("changed package itself should not be listed as a dependent")
	}

	linux := host.SupportedHosts["x86_64-linux-gnu"]
	linuxDeps := packageNameSet(AllDependents(all, map[string]bool{"native/apple-sdk": true}, linux))
	if linuxDeps["native/osx-cross"] || linuxDeps["zlib"] {
		t.Fatalf("linux-gnu should not treat apple-sdk as a dependent root: %v", linuxDeps)
	}
}

func TestTransitivePackageChangeRebuildsAncestors(t *testing.T) {
	// Copy the package tree so this mutation cannot race other packages'
	// tests, which read the shared checkout while `go test ./...` runs.
	t.Cleanup(ResetPackageInfoHashCache)
	root := copyPackagesTree(t)
	t.Chdir(root)

	apple := host.SupportedHosts["aarch64-apple-darwin"]
	linux := host.SupportedHosts["x86_64-linux-gnu"]
	names := []string{"native/apple-sdk", "native/osx-cross", "native/_", "zlib"}
	pkgs := map[string]*Package{}
	for _, name := range names {
		pkg, err := FindPackage(name)
		if err != nil {
			t.Fatal(err)
		}
		pkgs[name] = pkg
	}

	beforeApple := map[string]string{}
	beforeLinux := map[string]string{}
	for name, pkg := range pkgs {
		beforeApple[name] = pkg.GeneratePackageInfoHash(apple)
		beforeLinux[name] = pkg.GeneratePackageInfoHash(linux)
	}
	if !strings.Contains(pkgs["zlib"].GeneratePackageInfo(apple), `"_dep_hashes"`) {
		t.Fatal("package info should embed dependency hashes")
	}

	path := filepath.Join(host.GetPackagesDir(), "native", "apple-sdk.yaml")
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(string(orig), "version: master", "version: master-hash-chain", 1)
	if mutated == string(orig) {
		t.Fatal("apple-sdk.yaml version field not found")
	}
	if err := os.WriteFile(path, []byte(mutated), 0644); err != nil {
		t.Fatal(err)
	}
	ResetPackageInfoHashCache()

	for _, name := range names {
		pkg, err := FindPackage(name)
		if err != nil {
			t.Fatal(err)
		}
		after := pkg.GeneratePackageInfoHash(apple)
		if after == beforeApple[name] {
			t.Fatalf("%s hash stayed %s after apple-sdk changed", name, after)
		}
	}

	// Apple-only edges are inactive on linux-gnu, so those package IDs stay put
	// and the CI queue does not need to rebuild them for an apple-sdk change.
	for _, name := range []string{"native/osx-cross", "native/_", "zlib"} {
		pkg, err := FindPackage(name)
		if err != nil {
			t.Fatal(err)
		}
		after := pkg.GeneratePackageInfoHash(linux)
		if after != beforeLinux[name] {
			t.Fatalf("%s linux-gnu hash changed after apple-sdk change: %s -> %s", name, beforeLinux[name], after)
		}
	}
}

func copyPackagesTree(t *testing.T) string {
	t.Helper()
	src := host.GetPackagesDir()
	root := t.TempDir()
	dst := filepath.Join(root, "packages")
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return root
}
