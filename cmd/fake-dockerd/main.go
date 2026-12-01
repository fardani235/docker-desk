// Command fake-dockerd runs the in-memory fake Docker Engine on a unix
// socket. It is the sandbox for trying Docker Desk's destructive actions
// without a real daemon:
//
//	fake-dockerd -socket /tmp/docker-desk-sandbox.sock &
//	DOCKER_HOST=unix:///tmp/docker-desk-sandbox.sock docker-desk
//
// The real docker CLI works against it too, which is how the fake itself is
// validated.
//
// With -tcp it listens on a TCP address instead, to try the desk on a daemon
// that is not a local socket:
//
//	fake-dockerd -tcp 127.0.0.1:2375 &
//	docker-desk --host tcp://127.0.0.1:2375
//
// With -registry it also serves a registry, in plain HTTP on a loopback
// address ("127.0.0.1:0" picks a free port), holding a repository worth
// browsing with B and two more that share its tag latest, for the tag
// search (L) — with manifest deletion switched on, so its delete can be
// tried — and seeds the daemon with images of them:
//
//	fake-dockerd -registry 127.0.0.1:0
//
// With -compose-dir it writes the demo's compose files there and points the
// seeded projects' labels at them, so Compose › Declared has something to
// compare (shop) and something it cannot (blog, whose file is absent):
//
//	fake-dockerd -compose-dir /tmp/docker-desk-sandbox-compose
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/fardani235/docker-desk/internal/fakeengine"
	"github.com/fardani235/docker-desk/internal/fakeregistry"
)

func main() {
	socket := flag.String("socket", "/tmp/docker-desk-sandbox.sock", "unix socket to listen on")
	tcp := flag.String("tcp", "", "listen on this TCP address (host:port, without TLS) instead of the unix socket")
	empty := flag.Bool("empty", false, "start with no containers, images, volumes or custom networks")
	changes := flag.Bool("changes", false, "also seed a container for every case the Changes tab has nothing to compare")
	regAddr := flag.String("registry", "", "also serve a registry on this loopback address (127.0.0.1:0 picks a port), with a repository to browse")
	layers := flag.Bool("layers", false, "also seed two images for Images › Layers (config-only steps, and a layer shared at different depths), an image of zstd layers and one with a layer that does not decompress")
	buildScopes := flag.Bool("build-cache-scopes", false, "also seed an in-use, an internal and a frontend build-cache record")
	refusePush := flag.String("refuse-push", "", "comma-separated repositories whose pushes the fake registry refuses (denied)")
	composeDir := flag.String("compose-dir", "", "write the demo's compose files into this directory and point the seeded labels at them")
	updateLog := flag.String("update-log", "", "append one line per container update request to this file: the container's name and every field the request sets")
	flag.Parse()

	srv := fakeengine.New()
	srv.ComposeDir = *composeDir
	if *updateLog != "" {
		f, err := os.OpenFile(*updateLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fake-dockerd: update log: %v\n", err)
			os.Exit(1)
		}
		defer f.Close()
		srv.UpdateLog = f
	}
	if !*empty {
		srv.SeedDemo()
		// Images › Upstream: a moved, a current and a gone tag on a
		// registry that never resolves, so the daemon answers.
		srv.SeedUpstream()
	}
	if *changes {
		srv.SeedChanges()
	}
	if *layers {
		srv.SeedLayers()
		srv.SeedCompressed()
	}
	for _, repo := range strings.Split(*refusePush, ",") {
		if repo = strings.TrimSpace(repo); repo != "" {
			srv.RefusePush(repo, "denied: requested access to the resource is denied")
		}
	}
	if *buildScopes {
		srv.SeedBuildCacheScopes()
	}
	var reg *fakeregistry.Registry
	repo := ""
	if *regAddr != "" {
		r, err := fakeregistry.Listen(*regAddr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fake-dockerd: registry: %v\n", err)
			os.Exit(1)
		}
		reg = r
		// Three repositories that share the tag latest, and the deletion
		// of a manifest switched on — it is off by default, as in
		// Distribution — so that the tag search (L) and its delete can be
		// tried here, where nothing is real.
		reg.SetDeleteAllowed(true)
		repo, _, _ = srv.SeedSearch(reg)
	}
	var err error
	if *tcp != "" {
		err = srv.StartTCP(*tcp)
	} else {
		err = srv.Start(*socket)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake-dockerd: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("fake Docker engine listening on %s\n", srv.Host())
	fmt.Printf("  docker-desk --host %s\n", srv.Host())
	if *composeDir != "" && !*empty {
		fmt.Printf("compose files in %s (shop has one; blog's is absent on purpose)\n", *composeDir)
	}
	if reg != nil {
		fmt.Printf("fake registry listening on %s (plain HTTP, loopback)\n", reg.Host())
		fmt.Printf("  B in the desk on Images › %s:3.28.2 browses %s\n", repo, repo)
		fmt.Printf("  L searches a tag across its repositories; d there deletes one (this registry allows it)\n")
	}
	fmt.Println("Nothing here is real. Ctrl+C to stop.")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	srv.Close()
	if reg != nil {
		reg.Close()
	}
}
