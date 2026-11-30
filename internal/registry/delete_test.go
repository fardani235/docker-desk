package registry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fardani235/docker-desk/internal/fakeregistry"
	"github.com/fardani235/docker-desk/internal/secret"
)

func registryRef(t *testing.T, reg *fakeregistry.Registry) Ref {
	t.Helper()
	r, err := ParseRegistry(reg.Host())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func methods(reg *fakeregistry.Registry, method string) int {
	n := 0
	for _, q := range reg.Requests() {
		if !q.Realm && q.Method == method {
			n++
		}
	}
	return n
}

func TestParseRegistry(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:5000", "localhost", "registry.example.com", "[::1]:5000"} {
		r, err := ParseRegistry(ok)
		if err != nil || r.Host != ok || r.Path != "" || r.Key != ok {
			t.Errorf("%s: %+v %v", ok, r, err)
		}
	}
	for _, bad := range []string{"", "alpine", "acme/api", "host:5000/acme", "a b", "x@y", "http://host"} {
		if r, err := ParseRegistry(bad); err == nil {
			t.Errorf("%q parsed as a registry: %+v", bad, r)
		}
	}
	// Docker Hub parses as a host; it is refused by name, later.
	if r, err := ParseRegistry("docker.io"); err != nil || VendorOf(r) != VendorDockerHub {
		t.Errorf("docker.io: %+v %v", r, err)
	}
}

func TestVendorOf(t *testing.T) {
	hub := []string{"alpine", "docker.io/library/alpine", "index.docker.io/library/alpine", "registry-1.docker.io/library/alpine"}
	for _, s := range hub {
		r, err := ParseRepository(s)
		if err != nil || VendorOf(r) != VendorDockerHub || DeleteRefusal(r) != DeleteRefusedDockerHub || CatalogRefusal(r) != CatalogRefusedDockerHub {
			t.Errorf("%s: %+v %v", s, r, err)
		}
	}
	for _, s := range []string{"ghcr.io/acme/api", "ghcr.io:443/acme/api", "GHCR.IO/acme/api"} {
		r, err := ParseRepository(strings.ToLower(s))
		if err != nil || VendorOf(r) != VendorGHCR || DeleteRefusal(r) != DeleteRefusedGHCR {
			t.Errorf("%s: %+v %v", s, r, err)
		}
	}
	// A hand-built reference cannot dress a vendor up as another host.
	for _, r := range []Ref{
		{Host: "registry-1.docker.io", Domain: "mirror.example", Path: "x"},
		{Host: "mirror.example", Domain: "mirror.example", Key: DockerHubKey, Path: "x"},
		{Host: "ghcr.io.", Domain: "x.example", Path: "x"},
		{Host: "GHCR.io:443", Path: "x"},
	} {
		if DeleteRefusal(r) == "" {
			t.Errorf("not refused: %+v", r)
		}
	}
	for _, s := range []string{"127.0.0.1:5000/acme/api", "registry.example.com/acme/api", "notghcr.io/a", "ghcr.io.example.com/a"} {
		r, _ := ParseRepository(s)
		if VendorOf(r) != VendorNone || DeleteRefusal(r) != "" {
			t.Errorf("%s taken for a vendor", s)
		}
	}
}

// One catalogue page with its scope; the next page only by the registry's
// Link, on the same host and path.
func TestListCatalogPagesAndScope(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	for i := 0; i < 150; i++ {
		reg.Push(fmt.Sprintf("team/app%03d", i), "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	}
	reg.SetAuth(fakeregistry.Bearer, "", "")
	c := New(Options{})
	r := registryRef(t, reg)

	p, err := c.ListCatalog(context.Background(), r, Credential{}, "")
	if err != nil || len(p.Repositories) != 100 || p.Next == "" || p.LinkRefused || p.Repositories[0] != "team/app000" {
		t.Fatalf("first page: %d names, next %q, %v", len(p.Repositories), p.Next, err)
	}
	var token, catalog int
	for _, q := range reg.Requests() {
		switch {
		case q.Realm:
			token++
			if !strings.Contains(q.Path, "scope=registry%3Acatalog%3A%2A") {
				t.Errorf("token scope: %s", q.Path)
			}
		case q.Path == "/v2/_catalog":
			catalog++
			if q.Method != "GET" || !(q.Query == "n=100") {
				t.Errorf("catalogue request: %s %s?%s", q.Method, q.Path, q.Query)
			}
		default:
			t.Errorf("another request: %s %s", q.Method, q.Path)
		}
	}
	if token != 1 || catalog != 2 { // anonymous, challenged, then with the token
		t.Fatalf("%d token and %d catalogue requests", token, catalog)
	}
	p2, err := c.ListCatalog(context.Background(), r, Credential{}, p.Next)
	if err != nil || len(p2.Repositories) != 50 || p2.Next != "" || p2.Repositories[0] != "team/app100" {
		t.Fatalf("second page: %d names, next %q, %v", len(p2.Repositories), p2.Next, err)
	}
	// A cursor that is not the catalogue's is not asked.
	reg.Reset()
	if _, err := c.ListCatalog(context.Background(), r, Credential{}, "/v2/team/app000/tags/list?n=1"); KindOf(err) != KindRefused || reg.Count() != 0 {
		t.Errorf("a foreign cursor: %v, %d requests", err, reg.Count())
	}
}

func TestListCatalogRefusesAForeignLink(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	for i := 0; i < 120; i++ {
		reg.Push(fmt.Sprintf("r%03d", i), "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	}
	reg.SetLinkBase("http://elsewhere.invalid")
	p, err := New(Options{}).ListCatalog(context.Background(), registryRef(t, reg), Credential{}, "")
	if err != nil || p.Next != "" || !p.LinkRefused || len(p.Repositories) != 100 {
		t.Fatalf("foreign link: next %q refused=%v %v", p.Next, p.LinkRefused, err)
	}
}

// A 401 on the catalogue is "does not allow listing", never "none".
func TestListCatalog401IsNotAbsence(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	reg.RefuseCatalog()
	_, err := New(Options{}).ListCatalog(context.Background(), registryRef(t, reg), Credential{}, "")
	if KindOf(err) != KindUnauthorized || !strings.Contains(err.Error(), CatalogNotAllowed) {
		t.Fatalf("401: %v", err)
	}
	low := strings.ToLower(err.Error())
	for _, never := range []string{"none", "no repositories", "empty", "holds no"} {
		if strings.Contains(low, never) {
			t.Errorf("a 401 said as absence (%q): %v", never, err)
		}
	}
}

// Docker Hub and GHCR are never asked for a catalogue; nor is anything
// under --no-registry.
func TestListCatalogVendorsSendNothing(t *testing.T) {
	c := New(Options{})
	for host, want := range map[string]string{"docker.io": CatalogRefusedDockerHub, "ghcr.io": CatalogRefusedGHCR, "registry-1.docker.io": CatalogRefusedDockerHub} {
		r, err := ParseRegistry(host)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.ListCatalog(context.Background(), r, Credential{}, "")
		if KindOf(err) != KindRefused || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", host, err)
		}
	}
	if c.Requests() != 0 {
		t.Fatalf("%d requests were sent to a vendor", c.Requests())
	}
	reg := fakeregistry.New()
	defer reg.Close()
	if _, err := New(Options{Disabled: true}).ListCatalog(context.Background(), registryRef(t, reg), Credential{}, ""); KindOf(err) != KindRefused || reg.Count() != 0 {
		t.Errorf("--no-registry: %v, %d requests", err, reg.Count())
	}
}

// A hostile catalogue: names outside the grammar are counted, never kept,
// and one answer is cut at the page size.
func TestListCatalogDropsInvalidAndExcessNames(t *testing.T) {
	names := []string{`"ok/one"`, `"../../etc"`, `"UPPER"`, `"a\u001b[31mb"`, `"x y"`, `"ok/two"`, `""`}
	for i := 0; i < 120; i++ {
		names = append(names, fmt.Sprintf(`"bulk/n%03d"`, i))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"repositories":[%s]}`, strings.Join(names, ","))
	}))
	defer srv.Close()
	r, _ := ParseRegistry(strings.TrimPrefix(srv.URL, "http://"))
	p, err := New(Options{}).ListCatalog(context.Background(), r, Credential{}, "")
	if err != nil || len(p.Repositories) != PageSize || p.Invalid != 5 || p.Over != 22 {
		t.Fatalf("%d kept, %d invalid, %d over: %v", len(p.Repositories), p.Invalid, p.Over, err)
	}
	for _, n := range p.Repositories {
		if !ValidPath(n) {
			t.Errorf("kept %q", n)
		}
	}
}

// HEAD names a tag's digest in one request, with no body read.
func TestHeadDigest(t *testing.T) {
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	c := New(Options{})
	r := repo(t, reg, "acme/api")
	dg, err := c.HeadDigest(context.Background(), r, Credential{}, "1")
	if err != nil || dg != p.Digest {
		t.Fatalf("digest %q, %v", dg, err)
	}
	reqs := reg.Requests()
	if len(reqs) != 1 || reqs[0].Method != "HEAD" || reqs[0].Path != "/v2/acme/api/manifests/1" || !strings.Contains(reqs[0].Accept, "manifest.list.v2") {
		t.Fatalf("requests: %+v", reqs)
	}
	if _, err := c.HeadDigest(context.Background(), r, Credential{}, "absent"); KindOf(err) != KindNotFound {
		t.Errorf("404: %v", err)
	}
	// A name that is not a tag is not asked.
	reg.Reset()
	for _, bad := range []string{"../x", "a/b", "", "a?b"} {
		if _, err := c.HeadDigest(context.Background(), r, Credential{}, bad); KindOf(err) != KindRefused {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if reg.Count() != 0 {
		t.Errorf("%d requests for invalid names", reg.Count())
	}
	// A registry that names no digest, or something that is not one.
	for _, hdr := range []string{"", "sha256:short", "md5:abc", "sha256:" + strings.Repeat("G", 64)} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if hdr != "" {
				w.Header().Set("Docker-Content-Digest", hdr)
			}
		}))
		rr, _ := ParseRepository(strings.TrimPrefix(srv.URL, "http://") + "/x")
		if dg, err := c.HeadDigest(context.Background(), rr, Credential{}, "1"); KindOf(err) != KindUnreadable || dg != "" {
			t.Errorf("header %q: %q %v", hdr, dg, err)
		}
		srv.Close()
	}
}

// Each status a DELETE can meet.
func TestDeleteManifestStatuses(t *testing.T) {
	ctx := context.Background()
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	reg.AliasTags("acme/api", "1", "stable")
	other := reg.Push("acme/web", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	if other.Digest != p.Digest {
		t.Fatal("the fixture wants one digest in two repositories")
	}
	c := New(Options{})
	r := repo(t, reg, "acme/api")

	// 405: the registry does not allow it; the tag is still there.
	err := c.DeleteManifest(ctx, r, Credential{}, p.Digest)
	if KindOf(err) != KindUnsupported || !strings.Contains(err.Error(), DeleteUnsupported) || Fallback(err) {
		t.Fatalf("405: %v", err)
	}
	if strings.Contains(err.Error(), "no such") || strings.Contains(err.Error(), "absent") {
		t.Errorf("a 405 described the tag as absent: %v", err)
	}
	if _, ok := reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("a refused delete removed the tag")
	}

	// 202: exactly DELETE /v2/<path>/manifests/<digest>.
	reg.SetDeleteAllowed(true)
	reg.Reset()
	if err := c.DeleteManifest(ctx, r, Credential{}, p.Digest); err != nil {
		t.Fatalf("202: %v", err)
	}
	reqs := reg.Requests()
	if len(reqs) != 1 || reqs[0].Method != "DELETE" || reqs[0].Path != "/v2/acme/api/manifests/"+p.Digest || reqs[0].Query != "" {
		t.Fatalf("requests: %+v", reqs)
	}
	if tags := reg.Tags("acme/api"); len(tags) != 0 {
		t.Errorf("tags left: %v", tags)
	}
	// The other repository holds the same digest and is untouched.
	if dg, ok := reg.TagDigest("acme/web", "1"); !ok || dg != p.Digest {
		t.Errorf("the other repository changed: %q %v", dg, ok)
	}

	// 404: already gone.
	if err := c.DeleteManifest(ctx, r, Credential{}, p.Digest); KindOf(err) != KindNotFound {
		t.Errorf("404: %v", err)
	}

	// 401 for the delete scope: the token carries pull only.
	reg.SetAuth(fakeregistry.Bearer, "op", "pw")
	reg.SetRealmOnRegistryHost(true)
	reg.SetDeleteGranted(false)
	reg.Reset()
	cred := Credential{Username: "op", Password: secret.New("pw"), Source: "auths"}
	err = c.DeleteManifest(ctx, repo(t, reg, "acme/web"), cred, p.Digest)
	if KindOf(err) != KindUnauthorized || !strings.Contains(err.Error(), DeleteCredentialLimit) || strings.Contains(err.Error(), "pw") {
		t.Fatalf("401: %v", err)
	}
	sawScope := false
	for _, q := range reg.Requests() {
		if q.Realm {
			sawScope = sawScope || strings.Contains(q.Path, "scope=repository%3Aacme%2Fweb%3Apull%2Cdelete")
		}
	}
	if !sawScope {
		t.Errorf("the token was not asked for pull,delete: %+v", reg.Requests())
	}
	if _, ok := reg.TagDigest("acme/web", "1"); !ok {
		t.Error("a 401 removed the tag")
	}
	// Granted: the same credential deletes.
	reg.SetDeleteGranted(true)
	if err := c.DeleteManifest(ctx, repo(t, reg, "acme/web"), cred, p.Digest); err != nil {
		t.Fatalf("granted: %v", err)
	}
}

// The delete scope and the pull scope are separate tokens: a pull token is
// never presented for a DELETE.
func TestDeleteScopeIsNotThePullToken(t *testing.T) {
	ctx := context.Background()
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	reg.SetAuth(fakeregistry.Bearer, "", "")
	reg.SetRealmOnRegistryHost(true)
	reg.SetDeleteAllowed(true)
	c := New(Options{})
	r := repo(t, reg, "acme/api")
	if _, err := c.Describe(ctx, r.WithTag("1"), Credential{}); err != nil {
		t.Fatal(err)
	}
	reg.Reset()
	if err := c.DeleteManifest(ctx, r, Credential{}, p.Digest); err != nil {
		t.Fatal(err)
	}
	var scopes []string
	for _, q := range reg.Requests() {
		if q.Realm {
			scopes = append(scopes, q.Path)
		}
	}
	if len(scopes) != 1 || !strings.Contains(scopes[0], "pull%2Cdelete") {
		t.Fatalf("token requests: %v", scopes)
	}
}

// What is never sent: a tag, a malformed digest, a vendor host, anything
// under --no-registry.
func TestDeleteManifestRefusesBeforeSending(t *testing.T) {
	ctx := context.Background()
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	reg.SetDeleteAllowed(true)
	c := New(Options{})
	r := repo(t, reg, "acme/api")
	for _, bad := range []string{"1", "latest", "", "sha256:abc", p.Digest + "/../../x", p.Digest + "?x=1", strings.ToUpper(p.Digest), "sha512:" + strings.Repeat("a", 128)} {
		if err := c.DeleteManifest(ctx, r, Credential{}, bad); KindOf(err) != KindRefused {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, path := range []string{"", "../x", "acme/../api", "Acme/api", "acme//api", "a b", "acme/api?x", "acme/api#x", "/acme"} {
		rr := r
		rr.Path = path
		if err := c.DeleteManifest(ctx, rr, Credential{}, p.Digest); KindOf(err) != KindRefused {
			t.Errorf("path %q: %v", path, err)
		}
	}
	if err := New(Options{Disabled: true}).DeleteManifest(ctx, r, Credential{}, p.Digest); KindOf(err) != KindRefused {
		t.Errorf("--no-registry: %v", err)
	}
	if reg.Count() != 0 || c.Requests() != 0 {
		t.Fatalf("%d requests reached the registry, %d left the client", reg.Count(), c.Requests())
	}
	hubC := New(Options{})
	for _, s := range []string{"alpine", "ghcr.io/acme/api"} {
		rr, _ := ParseRepository(s)
		err := hubC.DeleteManifest(ctx, rr, Credential{Username: "u", Password: secret.New("p"), Source: "auths"}, p.Digest)
		if KindOf(err) != KindRefused || !strings.Contains(err.Error(), "which the desk does not call") {
			t.Errorf("%s: %v", s, err)
		}
	}
	if hubC.Requests() != 0 {
		t.Fatalf("%d requests were sent to a vendor", hubC.Requests())
	}
	if _, ok := reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
}

// A registry cannot move the DELETE, or the credential, to another host:
// not by a redirect, and not by naming a token service elsewhere.
func TestDeleteNeverLeavesTheRegistryHost(t *testing.T) {
	ctx := context.Background()
	digest := "sha256:" + strings.Repeat("a", 64)
	cred := Credential{Username: "op", Password: secret.New("s3cret"), Source: "auths"}

	var elsewhere []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		elsewhere = append(elsewhere, q.Method+" "+q.URL.Path+" "+q.Header.Get("Authorization"))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer other.Close()

	for _, code := range []int{301, 302, 303, 307, 308} {
		redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			http.Redirect(w, q, other.URL+q.URL.Path, code)
		}))
		r, _ := ParseRepository(strings.TrimPrefix(redir.URL, "http://") + "/acme/api")
		err := New(Options{}).DeleteManifest(ctx, r, cred, digest)
		redir.Close()
		if KindOf(err) != KindRefused || !strings.Contains(err.Error(), "redirect") {
			t.Errorf("%d: %v", code, err)
		}
	}
	if len(elsewhere) != 0 {
		t.Fatalf("a redirected delete reached another host: %v", elsewhere)
	}

	// A token realm on another host: the credential stays here.
	reg := fakeregistry.New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, fakeregistry.Image{OS: "linux", Arch: "amd64"})
	reg.SetAuth(fakeregistry.Bearer, "op", "s3cret")
	reg.SetDeleteAllowed(true)
	err := New(Options{}).DeleteManifest(ctx, repo(t, reg, "acme/api"), cred, p.Digest)
	if KindOf(err) != KindRefused || !strings.Contains(err.Error(), "another host") || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("a realm elsewhere: %v", err)
	}
	for _, q := range reg.Requests() {
		if q.Realm || q.Authorization != "" {
			t.Errorf("the credential left for %s %s (realm=%v)", q.Method, q.Path, q.Realm)
		}
	}
	if _, ok := reg.TagDigest("acme/api", "1"); !ok {
		t.Fatal("the tag is gone")
	}
	// The same registry with its token service on its own host deletes.
	reg.SetRealmOnRegistryHost(true)
	if err := New(Options{}).DeleteManifest(ctx, repo(t, reg, "acme/api"), cred, p.Digest); err != nil {
		t.Fatalf("a realm on the registry's host: %v", err)
	}
}

// Statuses the protocol does not name are not taken for success.
func TestDeleteManifestOtherStatuses(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	for code, want := range map[int]Kind{200: KindUnreadable, 204: KindUnreadable, 403: KindDenied, 429: KindQuota, 500: KindUnreadable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		r, _ := ParseRepository(strings.TrimPrefix(srv.URL, "http://") + "/acme/api")
		err := New(Options{}).DeleteManifest(context.Background(), r, Credential{}, digest)
		srv.Close()
		if KindOf(err) != want {
			t.Errorf("%d: %v", code, err)
		}
	}
}
