package fakeregistry

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func getJSON(t *testing.T, url string, into any) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if into != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatalf("%s: %v in %s", url, err, b)
		}
	}
	return resp
}

// _catalog pages with n and last, and names the next page in a Link; with
// a link base the Link names another host.
func TestCatalogPaging(t *testing.T) {
	reg := New()
	defer reg.Close()
	for i := 0; i < 5; i++ {
		reg.Push(fmt.Sprintf("team/app%d", i), "1", false, Image{OS: "linux", Arch: "amd64"})
	}
	var doc struct{ Repositories []string }
	resp := getJSON(t, reg.URL+"/v2/_catalog?n=3", &doc)
	link := resp.Header.Get("Link")
	if len(doc.Repositories) != 3 || doc.Repositories[0] != "team/app0" || !strings.HasPrefix(link, "</v2/_catalog?last=team/app2&n=3>") {
		t.Fatalf("first page %v, Link %q", doc.Repositories, link)
	}
	next := strings.TrimSuffix(strings.TrimPrefix(strings.SplitN(link, ";", 2)[0], "<"), ">")
	doc.Repositories = nil
	resp = getJSON(t, reg.URL+next, &doc)
	if len(doc.Repositories) != 2 || doc.Repositories[1] != "team/app4" || resp.Header.Get("Link") != "" {
		t.Fatalf("second page %v, Link %q", doc.Repositories, resp.Header.Get("Link"))
	}
	reg.SetLinkBase("http://elsewhere.invalid")
	resp = getJSON(t, reg.URL+"/v2/_catalog?n=3", nil)
	if !strings.HasPrefix(resp.Header.Get("Link"), "<http://elsewhere.invalid/v2/_catalog?") {
		t.Fatalf("foreign Link %q", resp.Header.Get("Link"))
	}
	reg.RefuseCatalog()
	if resp = getJSON(t, reg.URL+"/v2/_catalog", nil); resp.StatusCode != 401 {
		t.Fatalf("refused catalogue answered %d", resp.StatusCode)
	}
}

func del(t *testing.T, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// Off, a DELETE answers 405 UNSUPPORTED and removes nothing; on, the
// manifest and its tags go, in that repository only.
func TestDeleteSwitch(t *testing.T) {
	reg := New()
	defer reg.Close()
	p := reg.Push("acme/api", "1", false, Image{OS: "linux", Arch: "amd64"})
	reg.AliasTags("acme/api", "1", "stable")
	reg.Push("acme/api", "2", false, Image{OS: "linux", Arch: "arm64"})
	reg.Push("acme/web", "1", false, Image{OS: "linux", Arch: "amd64"})
	url := reg.URL + "/v2/acme/api/manifests/" + p.Digest

	code, body := del(t, url)
	if code != 405 || !strings.Contains(body, `"UNSUPPORTED"`) || len(reg.Tags("acme/api")) != 3 {
		t.Fatalf("off: %d %s, tags %v", code, body, reg.Tags("acme/api"))
	}
	reg.SetDeleteAllowed(true)
	if code, _ = del(t, reg.URL+"/v2/acme/api/manifests/1"); code != 400 {
		t.Fatalf("a delete by tag answered %d", code)
	}
	if code, _ = del(t, url); code != 202 {
		t.Fatalf("on: %d", code)
	}
	if tags := reg.Tags("acme/api"); len(tags) != 1 || tags[0] != "2" {
		t.Fatalf("tags left: %v", tags)
	}
	if dg, ok := reg.TagDigest("acme/web", "1"); !ok || dg != p.Digest {
		t.Fatalf("the other repository: %q %v", dg, ok)
	}
	if code, _ = del(t, url); code != 404 {
		t.Fatalf("a second delete answered %d", code)
	}
	// Nothing but a manifest DELETE is ever accepted.
	for _, u := range []string{"/v2/acme/api/tags/list", "/v2/acme/api/blobs/" + p.Configs[0], "/v2/_catalog"} {
		if code, _ = del(t, reg.URL+u); code != 405 {
			t.Errorf("DELETE %s answered %d", u, code)
		}
	}
	if resp, err := http.Post(reg.URL+"/v2/acme/api/manifests/"+p.Digest, "", nil); err != nil || resp.StatusCode != 405 {
		t.Errorf("POST: %v", err)
	}
}
