package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"

	"github.com/fardani235/docker-desk/internal/fakeengine"
)

// updateFields are the request's keys that UpdateSpec may set. Every other
// key the client library writes must carry its zero value, which the
// daemon reads as "leave".
var updateFields = map[string]bool{
	"Memory": true, "MemorySwap": true, "MemoryReservation": true, "NanoCpus": true,
	"CpuShares": true, "CpuQuota": true, "CpuPeriod": true, "CpusetCpus": true,
	"PidsLimit": true, "RestartPolicy": true,
}

// zeroJSON reports whether a raw JSON value is a zero: 0, "", null, false,
// an empty array or object, or an object of zeros.
func zeroJSON(raw json.RawMessage) bool {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	return isZero(v)
}

func isZero(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case float64:
		return x == 0
	case string:
		return x == ""
	case bool:
		return !x
	case []any:
		return len(x) == 0
	case map[string]any:
		for _, e := range x {
			if !isZero(e) {
				return false
			}
		}
		return true
	}
	return false
}

func TestUpdateRequestBodyCarriesOnlyTheSpec(t *testing.T) {
	srv, eng := startFake(t, func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "web", Image: "app:1", Resources: container.Resources{Memory: 64 << 20}})
	})
	id := srv.ContainerID("web")
	pids := int64(-1)
	cases := []struct {
		name string
		spec UpdateSpec
		want map[string]string // key -> its raw JSON
	}{
		{"memory only", UpdateSpec{Memory: 100 << 20}, map[string]string{"Memory": "104857600"}},
		{"memory and swap", UpdateSpec{Memory: 100 << 20, MemorySwap: -1}, map[string]string{"Memory": "104857600", "MemorySwap": "-1"}},
		{"shares, cpuset, count", UpdateSpec{CPUShares: 512, CpusetCpus: "0-1", NanoCPUs: 15e8}, map[string]string{"CpuShares": "512", "CpusetCpus": `"0-1"`, "NanoCpus": "1500000000"}},
		{"process limit removed", UpdateSpec{PidsLimit: &pids}, map[string]string{"PidsLimit": "-1"}},
		{"restart policy", UpdateSpec{Restart: RestartPolicy{Name: "on-failure", MaximumRetryCount: 3}}, map[string]string{"RestartPolicy": `{"Name":"on-failure","MaximumRetryCount":3}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(srv.UpdateRequests())
			if _, err := eng.UpdateContainer(ctxT(t), id, tc.spec); err != nil {
				t.Fatal(err)
			}
			reqs := srv.UpdateRequests()
			if len(reqs) != before+1 {
				t.Fatalf("%d requests, want one", len(reqs)-before)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(reqs[len(reqs)-1].Raw, &body); err != nil {
				t.Fatal(err)
			}
			for k, raw := range body {
				want, named := tc.want[k]
				switch {
				case named:
					if mustCanon(t, string(raw)) != mustCanon(t, want) {
						t.Errorf("%s = %s, want %s", k, raw, want)
					}
				case !zeroJSON(raw):
					t.Errorf("%s = %s was sent although the spec does not name it", k, raw)
				}
				if !updateFields[k] && !zeroJSON(raw) {
					t.Errorf("%s is outside the update's fields and is not zero: %s", k, raw)
				}
			}
			for k := range tc.want {
				if _, ok := body[k]; !ok {
					t.Errorf("%s is missing from the body", k)
				}
			}
		})
	}
	for _, r := range srv.Mutations() {
		if strings.Contains(strings.ToLower(r.Query), "force") {
			t.Errorf("forced: %s", r)
		}
	}
}

func mustCanon(t *testing.T, s string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func TestUpdateRefusalIsTheDaemonsText(t *testing.T) {
	srv, eng := startFake(t, func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "web", Image: "app:1", Resources: container.Resources{Memory: 64 << 20}})
	})
	id := srv.ContainerID("web")
	_, err := eng.UpdateContainer(ctxT(t), id, UpdateSpec{Memory: 200 << 20})
	if err == nil {
		t.Fatal("the daemon's refusal was not returned")
	}
	var e *Error
	if !asError(err, &e) || e.Msg != "Cannot update container "+id+": Memory limit should be smaller than already set memoryswap limit, update the memoryswap at the same time" {
		t.Fatalf("got %#v", err)
	}
	if !IsConflict(err) {
		t.Errorf("a merge refusal is a conflict: %v", KindOf(err))
	}
	if r, _, _ := srv.ContainerResources(id); r.Memory != 64<<20 {
		t.Errorf("a refused update changed the limit: %d", r.Memory)
	}

	_, err = eng.UpdateContainer(ctxT(t), "no-such-container", UpdateSpec{Memory: 100 << 20})
	if !IsNotFound(err) || !strings.Contains(err.Error(), "No such container") {
		t.Errorf("a removed container: %v (%v)", err, KindOf(err))
	}
}

func TestUpdateRefusedBeforeSending(t *testing.T) {
	srv, eng := startFake(t, func(s *fakeengine.Server) {
		s.AddContainer(fakeengine.ContainerSpec{Name: "web", Image: "app:1"})
	})
	id := srv.ContainerID("web")
	neg := int64(-2)
	for name, tc := range map[string]struct {
		id   string
		spec UpdateSpec
	}{
		"no container":      {"", UpdateSpec{CPUShares: 2}},
		"empty spec":        {id, UpdateSpec{}},
		"negative memory":   {id, UpdateSpec{Memory: -5}},
		"swap below -1":     {id, UpdateSpec{MemorySwap: -2}},
		"pids below -1":     {id, UpdateSpec{PidsLimit: &neg}},
		"cpuset text":       {id, UpdateSpec{CpusetCpus: "0;rm -rf"}},
		"unknown policy":    {id, UpdateSpec{Restart: RestartPolicy{Name: "sometimes"}}},
		"retries on always": {id, UpdateSpec{Restart: RestartPolicy{Name: "always", MaximumRetryCount: 2}}},
	} {
		srv.ResetRequests()
		if _, err := eng.UpdateContainer(ctxT(t), tc.id, tc.spec); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if n := len(srv.Mutations()); n != 0 {
			t.Errorf("%s: %d request(s) sent", name, n)
		}
	}
}

func asError(err error, e **Error) bool {
	x, ok := err.(*Error)
	if ok {
		*e = x
	}
	return ok
}
