package fakeengine

import (
	"reflect"
	"testing"

	"github.com/fardani235/docker-desk/internal/fakeregistry"
)

// The search fixtures expose exactly the relationships the multi-repository
// mistakes need: latest in three repositories, two tags on one digest in
// one of them, and one digest in two repositories.
func TestSeedSearchRelationships(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	s := New()
	s.SeedSearch(reg)

	if got, want := reg.Repositories(), []string{SandboxRepository, SandboxBase, SandboxWeb}; !reflect.DeepEqual(got, want) {
		t.Fatalf("repositories %v, want %v", got, want)
	}
	digests := map[string]string{}
	for _, repo := range reg.Repositories() {
		dg, ok := reg.TagDigest(repo, "latest")
		if !ok {
			t.Fatalf("%s has no latest", repo)
		}
		digests[repo] = dg
	}
	if digests[SandboxWeb] != digests[SandboxBase] || digests[SandboxWeb] == digests[SandboxRepository] {
		t.Fatalf("latest: %v — web and base must share a digest, api must not", digests)
	}
	// acme/web: exactly latest and stable on that digest.
	var shared []string
	for _, tag := range reg.Tags(SandboxWeb) {
		if dg, _ := reg.TagDigest(SandboxWeb, tag); dg == digests[SandboxWeb] {
			shared = append(shared, tag)
		}
	}
	if !reflect.DeepEqual(shared, []string{"latest", "stable"}) || !reflect.DeepEqual(reg.Tags(SandboxWeb), []string{"1.9.0", "latest", "stable"}) {
		t.Fatalf("acme/web: on the digest %v, tags %v", shared, reg.Tags(SandboxWeb))
	}
	if !reflect.DeepEqual(reg.Tags(SandboxBase), []string{"3", "latest"}) {
		t.Fatalf("acme/base: %v", reg.Tags(SandboxBase))
	}
	if dg, _ := reg.TagDigest(SandboxBase, "3"); dg == digests[SandboxBase] {
		t.Fatal("acme/base:3 shares latest's digest")
	}
}
