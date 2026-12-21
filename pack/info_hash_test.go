package pack

import (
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
	apple := host.SupportedHosts["aarch64-apple-darwin"]
	pkgs := map[string]*Package{}
	for _, name := range []string{"native/apple-sdk", "native/osx-cross", "native/_", "zlib"} {
		pkg, err := FindPackage(name)
		if err != nil {
			t.Fatal(err)
		}
		pkgs[name] = pkg
	}

	before := map[string]string{}
	for name, pkg := range pkgs {
		before[name] = pkg.GeneratePackageInfoHash(apple)
	}
	if !strings.Contains(pkgs["zlib"].GeneratePackageInfo(apple), `"_dep_hashes"`) {
		t.Fatal("package info should embed dependency hashes")
	}

	path := filepath.Join(host.GetPackagesDir(), "native", "apple-sdk.yaml")
	orig, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(path, orig, 0644); err != nil {
			t.Errorf("restore apple-sdk.yaml: %v", err)
		}
		ResetPackageInfoHashCache()
	})

	mutated := strings.Replace(string(orig), "version: master", "version: master-hash-chain", 1)
	if mutated == string(orig) {
		t.Fatal("apple-sdk.yaml version field not found")
	}
	if err := os.WriteFile(path, []byte(mutated), 0644); err != nil {
		t.Fatal(err)
	}
	ResetPackageInfoHashCache()

	for _, name := range []string{"native/apple-sdk", "native/osx-cross", "native/_", "zlib"} {
		pkg, err := FindPackage(name)
		if err != nil {
			t.Fatal(err)
		}
		after := pkg.GeneratePackageInfoHash(apple)
		if after == before[name] {
			t.Fatalf("%s hash stayed %s after apple-sdk changed", name, after)
		}
	}
}
