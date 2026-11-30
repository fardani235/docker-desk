package registry

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The requests that are not a repository's reads (docs/DECISIONS.md, round
// thirty-three, RD1–RD8): the catalogue, as bounded discovery; a manifest
// HEAD, which names a tag's digest without its body; and the one request in
// this package that changes a registry — DELETE of one manifest digest.
// Nothing here speaks to a registry's web API (hub.docker.com,
// api.github.com), and no credential goes to a host the reference did not
// name, except the token realm a read is challenged with.

// The sentences a view says for these requests. Each has one home.
const (
	// CatalogNotAllowed is what a 401 on _catalog means. It is never said
	// as an empty registry.
	CatalogNotAllowed = "this registry does not allow listing its repositories"
	// CatalogRefusedDockerHub and CatalogRefusedGHCR are why no _catalog
	// request is sent to the two vendor hosts.
	CatalogRefusedDockerHub = "this registry does not list its repositories (Docker Hub serves no catalogue); no request was sent"
	CatalogRefusedGHCR      = "ghcr.io's catalogue is not a list of the operator's repositories (it answers with all of GHCR); no request was sent"

	// DeleteUnsupported is what a 405 on a manifest DELETE means.
	DeleteUnsupported = "this registry does not allow manifest deletion"
	// DeleteCredentialLimit is what a 401 or 403 on the delete scope means.
	DeleteCredentialLimit = "this credential cannot delete from this repository"
	// DeleteRefusedDockerHub and DeleteRefusedGHCR are why no DELETE is
	// sent to the two vendor hosts.
	DeleteRefusedDockerHub = "Docker Hub accepts deletion only through its web API, which the desk does not call"
	DeleteRefusedGHCR      = "GHCR accepts deletion only through GitHub's package API, which the desk does not call"
)

// Vendor names the two registries whose protocol the desk does not use for
// discovery or deletion.
type Vendor int

const (
	VendorNone Vendor = iota
	VendorDockerHub
	VendorGHCR
)

// VendorOf reports whether r names Docker Hub or GHCR. It reads the
// reference's own domain, the host requests go to and the configuration
// key, because Docker Hub is docker.io in a reference, registry-1.docker.io
// on the wire and https://index.docker.io/v1/ in the configuration. A port
// or a trailing dot does not make a vendor's name another host.
func VendorOf(r Ref) Vendor {
	if r.Key == DockerHubKey {
		return VendorDockerHub
	}
	for _, h := range []string{r.Domain, r.Host, r.Key} {
		switch bareHost(h) {
		case "docker.io", "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "hub.docker.com":
			return VendorDockerHub
		case "ghcr.io":
			return VendorGHCR
		}
	}
	return VendorNone
}

// bareHost is a host name in lower case, without scheme, path, port or
// trailing dot.
func bareHost(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	return strings.TrimSuffix(s, ".")
}

// DeleteRefusal is why a manifest of r is not deleted through the registry
// protocol, or "" when the desk may try. It is decided from the name alone,
// before any request.
func DeleteRefusal(r Ref) string {
	switch VendorOf(r) {
	case VendorDockerHub:
		return DeleteRefusedDockerHub
	case VendorGHCR:
		return DeleteRefusedGHCR
	}
	return ""
}

// CatalogRefusal is why r's registry is not asked for its catalogue, or "".
func CatalogRefusal(r Ref) string {
	switch VendorOf(r) {
	case VendorDockerHub:
		return CatalogRefusedDockerHub
	case VendorGHCR:
		return CatalogRefusedGHCR
	}
	return ""
}

var (
	// digestRE is the only form a manifest is deleted or compared by.
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	// pathRE is a repository path by the reference grammar.
	pathRE = regexp.MustCompile(`^[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*)*$`)
)

// ValidDigest reports whether s is a sha256 digest in full.
func ValidDigest(s string) bool { return digestRE.MatchString(s) }

// ValidPath reports whether s is a repository path by the reference grammar.
func ValidPath(s string) bool { return len(s) <= 255 && pathRE.MatchString(s) }

// ParseRegistry normalises a registry host as the operator types it —
// 127.0.0.1:5000, registry.example.com — into a Ref with no path. A name
// that is a repository, or that the reference grammar reads as Docker Hub's
// (alpine), is not a host.
func ParseRegistry(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "/@ ") {
		return Ref{}, errors.New("a registry is a host, with a port if it has one: host:5000")
	}
	r, err := ParseRepository(s + "/x")
	if err != nil {
		return Ref{}, errors.New("not a registry host")
	}
	if !strings.EqualFold(r.Domain, s) {
		// The grammar took the word for a Docker Hub repository.
		return Ref{}, errors.New("not a registry host: a host has a dot, a port, or is localhost")
	}
	r.Name, r.Path = "", ""
	return r, nil
}

// CatalogPage is one _catalog answer.
type CatalogPage struct {
	// Repositories are the valid repository paths, in the registry's order,
	// at most PageSize.
	Repositories []string
	// Invalid counts names that are not repository paths; Over counts
	// names past PageSize in one answer. Neither is kept or drawn.
	Invalid, Over int
	// Next is the cursor of the next page, from the Link header.
	Next string
	// LinkRefused: the registry named a next page on another host or path.
	LinkRefused bool
	At          time.Time
}

const catalogBase = "/v2/_catalog"

// ListCatalog asks reg — a registry, not a repository — for one page of
// its catalogue: GET /v2/_catalog?n=100 with the scope registry:catalog:*.
// The next page is only the one the registry links to, on the same host and
// path. It is refused before sending for Docker Hub and GHCR, and a 401 is
// said as CatalogNotAllowed: never as a registry that holds nothing.
func (c *Client) ListCatalog(ctx context.Context, reg Ref, cred Credential, cursor string) (CatalogPage, error) {
	if c.disabled {
		return CatalogPage{}, &Error{Kind: KindRefused, Host: reg.Host, Reason: "registry access is switched off (--no-registry)"}
	}
	if why := CatalogRefusal(reg); why != "" {
		return CatalogPage{}, &Error{Kind: KindRefused, Host: reg.Host, Reason: why}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	path := catalogBase + "?n=" + strconv.Itoa(PageSize)
	if cursor != "" {
		if !strings.HasPrefix(cursor, catalogBase+"?") {
			return CatalogPage{}, &Error{Kind: KindRefused, Host: reg.Host, Reason: "the page cursor does not name the catalogue"}
		}
		path = cursor
	}
	body, hdr, err := c.get(ctx, reg, cred, "registry:catalog:*", path, "application/json", TagsLimit)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			switch e.Kind {
			case KindUnauthorized, KindTokenRefused, KindDenied:
				return CatalogPage{}, &Error{Kind: e.Kind, Host: reg.Host, Anonymous: e.Anonymous, Reason: CatalogNotAllowed + " (it refused the request; that says nothing about what it holds)", Err: e.Err}
			case KindNotFound:
				return CatalogPage{}, &Error{Kind: KindNotFound, Host: reg.Host, Reason: "the registry serves no catalogue (404); that says nothing about what it holds", Err: e.Err}
			}
		}
		return CatalogPage{}, err
	}
	var doc struct {
		Repositories []string `json:"repositories"`
	}
	if json.Unmarshal(body, &doc) != nil {
		return CatalogPage{}, &Error{Kind: KindUnreadable, Host: reg.Host, Reason: "the catalogue is not valid JSON"}
	}
	p := CatalogPage{At: time.Now()}
	for _, name := range doc.Repositories {
		switch {
		case !ValidPath(name):
			p.Invalid++
		case len(p.Repositories) >= PageSize:
			p.Over++
		default:
			p.Repositories = append(p.Repositories, name)
		}
	}
	if link := nextLink(hdr.Get("Link")); link != "" {
		if next, ok := sameListing(reg, catalogBase, path, link); ok {
			p.Next = next
		} else {
			p.LinkRefused = true
		}
	}
	return p, nil
}

// HeadDigest asks which digest a tag (or a digest) of r names, with one
// HEAD /v2/<path>/manifests/<ref>: the registry's Docker-Content-Digest,
// and no body. It is what the registry says, unverified — there is no body
// to hash — so it is only ever compared, never pulled by.
func (c *Client) HeadDigest(ctx context.Context, r Ref, cred Credential, ref string) (string, error) {
	if !ValidTag(ref) && !ValidDigest(ref) {
		return "", &Error{Kind: KindRefused, Host: r.Host, Reason: "not a tag or a digest; no request was sent"}
	}
	if !ValidPath(r.Path) {
		return "", &Error{Kind: KindRefused, Host: r.Host, Reason: "not a repository path; no request was sent"}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.roundTrip(ctx, r, cred, call{method: http.MethodHead, path: "/v2/" + r.Path + "/manifests/" + ref, accept: manifestAccept, scope: pullScope(r)})
	if err != nil {
		return "", repositoryError(err, r)
	}
	defer drain(resp)
	if err := statusError(r.Host, resp, "the registry"); err != nil {
		return "", repositoryError(err, r)
	}
	dg := strings.TrimSpace(resp.Header.Get("Docker-Content-Digest"))
	if !ValidDigest(dg) {
		return "", &Error{Kind: KindUnreadable, Host: r.Host, Reason: "the registry named no sha256 digest for the manifest"}
	}
	return dg, nil
}

// DeleteManifest sends the one request of this package that changes a
// registry: DELETE /v2/<path>/manifests/<digest>, with the token scope
// repository:<path>:pull,delete. The target is always a full sha256 digest,
// never a tag. Nil means the registry answered 202 Accepted: it accepted
// the manifest's removal, which is not the same as having freed anything.
//
// It refuses before sending under --no-registry, for Docker Hub and GHCR,
// and for anything that is not a digest of a repository path. It follows no
// redirect, and sends a credential to no token realm but the registry's own
// host.
func (c *Client) DeleteManifest(ctx context.Context, r Ref, cred Credential, digest string) error {
	if c.disabled {
		return &Error{Kind: KindRefused, Host: r.Host, Reason: "registry access is switched off (--no-registry); nothing was deleted"}
	}
	if why := DeleteRefusal(r); why != "" {
		return &Error{Kind: KindRefused, Host: r.Host, Reason: why}
	}
	if !ValidDigest(digest) {
		return &Error{Kind: KindRefused, Host: r.Host, Reason: "a manifest is deleted by its sha256 digest only; no request was sent"}
	}
	if !ValidPath(r.Path) || r.Host == "" {
		return &Error{Kind: KindRefused, Host: r.Host, Reason: "not a repository path; no request was sent"}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	scope := "repository:" + r.Path + ":pull,delete"
	resp, err := c.roundTrip(ctx, r, cred, call{method: http.MethodDelete, path: "/v2/" + r.Path + "/manifests/" + digest, scope: scope, strict: true})
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			switch e.Kind {
			case KindUnauthorized:
				reason := DeleteCredentialLimit + ": the registry answered 401 for " + scope
				if e.Anonymous {
					reason += " (the request was anonymous: no credential is configured for this host)"
				}
				return &Error{Kind: KindUnauthorized, Host: r.Host, Anonymous: e.Anonymous, Reason: reason + "; nothing was deleted", Err: e.Err}
			case KindTokenRefused:
				return &Error{Kind: KindTokenRefused, Host: r.Host, Reason: DeleteCredentialLimit + ": the token service refused " + scope + "; nothing was deleted", Err: e.Err}
			}
		}
		return err
	}
	defer drain(resp)
	switch resp.StatusCode {
	case http.StatusAccepted:
		return nil
	case http.StatusNotFound:
		return &Error{Kind: KindNotFound, Host: r.Host, Reason: "the registry has no such manifest in " + r.Path + " (404); nothing was deleted"}
	case http.StatusMethodNotAllowed:
		return &Error{Kind: KindUnsupported, Host: r.Host, Reason: DeleteUnsupported + " (405 UNSUPPORTED); nothing was deleted, and that says nothing about the tag"}
	case http.StatusForbidden:
		return &Error{Kind: KindDenied, Host: r.Host, Reason: DeleteCredentialLimit + ": the registry answered 403; nothing was deleted"}
	case http.StatusTooManyRequests:
		return statusError(r.Host, resp, "the registry")
	}
	return &Error{Kind: KindUnreadable, Host: r.Host, Reason: "the registry answered " + strconv.Itoa(resp.StatusCode) + " to the delete, not 202 Accepted; whether the manifest was removed is not known"}
}
